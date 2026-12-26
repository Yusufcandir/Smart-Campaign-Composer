package campaign

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

const fallbackName = "Değerli Müşterimiz"

var istanbul = &segment.Rule{Cities: &segment.Cities{Mode: "include", Names: []string{"İstanbul"}}}

// at versiyonu bu alıcılarla kaydedilmiş gibi önizler.
func at(t *testing.T, v version, recipients []segment.Recipient) *preview {
	t.Helper()
	if v.rule == nil {
		v.rule = istanbul
	}
	v.hash = digest(v.outgoing(recipients))
	p, err := v.preview(recipients)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPreview(t *testing.T) {
	v := version{brief: "%30 indirim, stokların %80'i bitti", segmentWarnings: []string{"kaydedilen uyarı"},
		smsEnabled: true, sms: "Merhaba {{first_name}}, %30 ve %80",
		emailEnabled: true, emailSubject: "%30 indirim", emailBody: "Sayın {{first_name}}, %30"}
	got := at(t, v, []segment.Recipient{
		person(1, "Ali", "+901", "a@x"), person(2, "", "+902", ""), person(3, "Muhammed Selahaddin Can", "", "c@x"),
	})
	want := &preview{
		Current: true, Approvable: true, Recipients: 3, Messages: 4,
		SMS:    &smsPreview{Recipients: 2, Fallback: 1, length: length{MaxLength: 38}, MaxParts: 1, TotalParts: 2},
		Email:  &emailPreview{Recipients: 2, Subject: length{MaxLength: 11}, Body: length{MaxLength: 34}},
		Limits: limits{SMS: message.Limit{Max: 160, Name: 18}, EmailSubject: message.Limit{Max: 80, Name: 23}, EmailBody: message.Limit{Max: 10_000, Name: 23}},
		Examples: []example{
			{"sms", "first", "", "Merhaba Ali, %30 ve %80"},
			{"sms", "longest", "", "Merhaba " + fallbackName + ", %30 ve %80"},
			{"sms", "fallback", "", "Merhaba " + fallbackName + ", %30 ve %80"},
			{"email", "first", "%30 indirim", "Sayın Ali, %30"},
			{"email", "longest", "%30 indirim", "Sayın Muhammed Selahaddin Can, %30"},
		},
		Warnings: []string{"kaydedilen uyarı", "Brief'teki %80 oranı email'de yok."},
		Blockers: []string{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("önizleme:\n%+v %+v %+v\nbeklenen:\n%+v %+v %+v", got, got.SMS, got.Email, want, want.SMS, want.Email)
	}
}

// counted arayüzdeki sayacın yapacağı hesaptır.
func counted(template string, limit message.Limit) int {
	return message.Length(strings.ReplaceAll(template, "{{first_name}}", "")) +
		strings.Count(template, "{{first_name}}")*limit.Name
}

// Sayaç, önizlemenin gerçek metinlerden bulduğu en uzun hâlle aynı sayıyı vermeli.
func TestLimitsMatchLongestText(t *testing.T) {
	long := strings.Repeat("ş", 41)
	audiences := map[string]struct {
		recipients []segment.Recipient
		sms, email int // beklenen longest_name
	}{
		"herkesin ismi var":             {[]segment.Recipient{person(1, "Ali", "+901", "a@x"), person(2, "Ayşe", "+902", "b@x")}, 4, 4},
		"yedek hitap yalnızca SMS'te":   {[]segment.Recipient{person(1, "", "+901", ""), person(2, "Ali", "", "b@x")}, 18, 3},
		"yedek hitap isimden kısa":      {[]segment.Recipient{person(1, " ", "+901", "a@x"), person(2, long, "+902", "")}, 41, 18},
		"50 karakterden uzun isim":      {[]segment.Recipient{person(1, strings.Repeat("a", 51), "+901", "a@x")}, 18, 18},
		"boşluklar yerleşirken silinir": {[]segment.Recipient{person(1, "  Ali   Can ", "+901", "a@x")}, 7, 7},
		"emoji iki sayılır":             {[]segment.Recipient{person(1, "Ali😀", "+901", "a@x")}, 5, 5},
	}
	texts := map[string]string{
		"isim geçmiyor": "Yeni sezon ₺ 😀",
		"bir kez":       "Merhaba {{first_name}}, hoş geldin",
		"iki kez":       "{{first_name}}, bu senin için {{first_name}}!",
		"yalnızca isim": "{{first_name}}",
	}
	for audience, a := range audiences {
		for name, text := range texts {
			t.Run(audience+"/"+name, func(t *testing.T) {
				p := at(t, version{smsEnabled: true, sms: text, emailEnabled: true, emailSubject: text, emailBody: text}, a.recipients)
				if p.Limits.SMS.Name != a.sms || p.Limits.EmailSubject.Name != a.email || p.Limits.EmailBody.Name != a.email {
					t.Errorf("limits = %+v, beklenen SMS %d, email %d", p.Limits, a.sms, a.email)
				}
				for _, c := range []struct {
					field     string
					got, want int
				}{
					{"SMS", counted(text, p.Limits.SMS), p.SMS.MaxLength},
					{"konu", counted(text, p.Limits.EmailSubject), p.Email.Subject.MaxLength},
					{"gövde", counted(text, p.Limits.EmailBody), p.Email.Body.MaxLength},
				} {
					if c.got != c.want {
						t.Errorf("%s: sayaç %d, en uzun metin %d", c.field, c.got, c.want)
					}
				}
			})
		}
	}
}

// Kapalı kanalın sayacı, kanal açılınca görülecek sayının aynısıdır.
func TestClosedChannelHasSameLimits(t *testing.T) {
	recipients := []segment.Recipient{person(1, "", "+901", ""), person(2, "Abdurrahman Muhammed Selahaddin", "", "b@x"), person(3, "Ali", "+903", "c@x")}
	v := version{sms: "Merhaba {{first_name}}", emailSubject: "{{first_name}}", emailBody: "Merhaba {{first_name}}"}
	v.smsEnabled, v.emailEnabled = true, true
	open := at(t, v, recipients)
	if open.Limits.SMS.Name != 18 || open.Limits.EmailBody.Name != 31 {
		t.Fatalf("limits = %+v", open.Limits)
	}
	for name, sms := range map[string]bool{"yalnızca SMS açık": true, "yalnızca email açık": false} {
		v.smsEnabled, v.emailEnabled = sms, !sms
		if closed := at(t, v, recipients); closed.Limits != open.Limits {
			t.Errorf("%s: %+v, ikisi açıkken %+v", name, closed.Limits, open.Limits)
		}
	}
}

// Yeni alanlardan isim sızmamalı. İsim yalnızca örnek metinlerde geçer.
func TestLimitsContainOnlyNumbers(t *testing.T) {
	v := version{smsEnabled: true, sms: "a", emailEnabled: true, emailSubject: "{{first_name}}", emailBody: "b"}
	data, err := json.Marshal(at(t, v, []segment.Recipient{person(1, "Selahaddin", "+901", "a@x")}).Limits)
	want := `{"sms":{"limit":160,"longest_name":10},"email_subject":{"limit":80,"longest_name":10},"email_body":{"limit":10000,"longest_name":10}}`
	if err != nil || string(data) != want {
		t.Errorf("limits = %s, hata %v", data, err)
	}
}

// Arayüz liste bekler, boş liste null olmamalı.
func TestEmptyListsAreNotNull(t *testing.T) {
	v := version{smsEnabled: true, sms: "a", segmentWarnings: []string{}}
	for _, recipients := range [][]segment.Recipient{nil, {person(1, "Ali", "+901", "")}} {
		data, err := json.Marshal(at(t, v, recipients))
		if err != nil {
			t.Fatal(err)
		}
		for _, list := range []string{"examples", "warnings", "blockers"} {
			if !strings.Contains(string(data), `"`+list+`":[`) {
				t.Errorf("%s liste değil: %s", list, data)
			}
		}
	}
}

func TestPreviewReportsEveryone(t *testing.T) {
	v := version{rule: &segment.Rule{}, smsEnabled: true, sms: "a"}
	p := at(t, v, []segment.Recipient{person(1, "Ali", "+901", "")})
	if !p.Everyone || len(p.Warnings) != 0 || !p.Approvable { // sayfa bunu everyone'dan yazar, uyarı da olsaydı iki kez yazardı
		t.Errorf("önizleme = %+v", p)
	}
}

// İlk örnek isim yerleştirmeyi göstermeli; ismi olmayan veya kullanılamayan alıcı atlanır.
func TestFirstExampleHasName(t *testing.T) {
	v := version{smsEnabled: true, sms: "Merhaba {{first_name}}"}
	nameless := []segment.Recipient{person(1, "", "+901", ""), person(2, " \u200b", "+902", ""), person(3, strings.Repeat("a", 51), "+903", "")}
	fallback := "Merhaba " + fallbackName
	for _, tt := range []struct {
		name, sms  string
		recipients []segment.Recipient
		want       []example
	}{
		{"ilk üçünün ismi yok", v.sms, append(nameless[:3:3], person(4, "Ali", "+904", ""), person(5, "Ece", "+905", "")),
			[]example{{"sms", "first", "", "Merhaba Ali"}, {"sms", "longest", "", fallback}, {"sms", "fallback", "", fallback}}},
		{"kimsenin ismi yok", v.sms, nameless, []example{{"sms", "longest", "", fallback}, {"sms", "fallback", "", fallback}}},
		{"kimsenin ismi yok, metinde de geçmiyor", "Merhaba", nameless, []example{{"sms", "longest", "", "Merhaba"}}},
	} {
		v.sms = tt.sms
		if got := at(t, v, tt.recipients).Examples; !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %+v, beklenen %+v", tt.name, got, tt.want)
		}
	}
}

// Tek alıcının sınırı aşması yeter.
func TestOneRecipientOverLimitBlocks(t *testing.T) {
	tests := []struct {
		name     string
		sms      int // isim dışındaki metin
		subject  int
		body     int
		blockers []string
	}{
		{"hepsi tam sınırda", 157, 77, 9997, nil},
		{"SMS", 158, 77, 9997, []string{"SMS metni 1 kişide 160"}},
		{"email konusu", 157, 78, 9997, []string{"Email konusu 1 kişide 80"}},
		{"email gövdesi", 157, 77, 9998, []string{"Email gövdesi 1 kişide 10000"}},
		{"üçü birden", 158, 78, 9998, []string{"SMS metni 1", "Email konusu 1", "Email gövdesi 1"}},
	}
	text := func(n int) string { return "{{first_name}} " + strings.Repeat("ş", n-1) }
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := at(t, version{smsEnabled: true, sms: text(tt.sms), emailEnabled: true, emailSubject: text(tt.subject),
				emailBody: text(tt.body)}, []segment.Recipient{person(1, "Al", "+901", "a@x"), person(2, "Ali", "+902", "b@x")})
			if p.Approvable != (tt.blockers == nil) || len(p.Blockers) != len(tt.blockers) {
				t.Fatalf("onaylanabilir = %t, engeller = %q", p.Approvable, p.Blockers)
			}
			for i, want := range tt.blockers {
				if !strings.HasPrefix(p.Blockers[i], want) {
					t.Errorf("engel = %q, beklenen %q", p.Blockers[i], want)
				}
			}
		})
	}
}

func TestChannelsWithoutRecipients(t *testing.T) {
	smsPerson, emailPerson := person(1, "Ali", "+901", ""), person(1, "Ali", "", "a@x")
	long := strings.Repeat("a", 161)
	tests := []struct {
		name       string
		sms, email bool
		smsText    string
		recipients []segment.Recipient
		warning    string // boşsa uyarı yok
		blocked    bool
		people     int
	}{
		{"ikisi açık, SMS'te kimse yok", true, true, "a", []segment.Recipient{emailPerson}, "SMS ile ulaşılabilen kimse yok", false, 1},
		{"ikisi açık, email'de kimse yok", true, true, "a", []segment.Recipient{smsPerson}, "email ile ulaşılabilen kimse yok", false, 1},
		{"kimseye gitmeyen uzun SMS engellemez", true, true, long, []segment.Recipient{emailPerson}, "SMS ile", false, 1},
		{"ikisi açık, hiç kimse yok", true, true, "a", nil, "", true, 0},
		{"yalnızca SMS açık, herkes email'de", true, false, "a", []segment.Recipient{emailPerson}, "", true, 0},
		{"yalnızca email açık, herkes SMS'te", false, true, "a", []segment.Recipient{smsPerson}, "", true, 0},
		{"kapalı kanalın uzun metni engellemez", false, true, long, []segment.Recipient{person(1, "Ali", "+901", "a@x")}, "", false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := at(t, version{smsEnabled: tt.sms, sms: tt.smsText, emailEnabled: tt.email, emailSubject: "k", emailBody: "g"}, tt.recipients)
			if p.Approvable == tt.blocked || (len(p.Blockers) == 1 && p.Blockers[0] == nobody) != tt.blocked {
				t.Errorf("onaylanabilir = %t, engeller = %q", p.Approvable, p.Blockers)
			}
			if (len(p.Warnings) == 0) != (tt.warning == "") || !strings.Contains(strings.Join(p.Warnings, ""), tt.warning) {
				t.Errorf("uyarılar = %q", p.Warnings)
			}
			if p.Recipients != tt.people || (p.SMS != nil) != tt.sms || (p.Email != nil) != tt.email {
				t.Errorf("kişi = %d, SMS %v, email %v", p.Recipients, p.SMS, p.Email)
			}
		})
	}
}
