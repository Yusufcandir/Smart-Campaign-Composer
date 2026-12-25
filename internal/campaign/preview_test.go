package campaign

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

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
		Current: true, Approvable: true, Audience: "Şehri İstanbul olan kullanıcılar", Recipients: 3, Messages: 4,
		SMS:   &smsPreview{Recipients: 2, Fallback: 1, length: length{MaxLength: 38}, MaxParts: 1, TotalParts: 2},
		Email: &emailPreview{Recipients: 2, Subject: length{MaxLength: 11}, Body: length{MaxLength: 34}},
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

func TestPreviewWarnsAboutEveryone(t *testing.T) {
	v := version{rule: &segment.Rule{}, smsEnabled: true, sms: "a"}
	p := at(t, v, []segment.Recipient{person(1, "Ali", "+901", "")})
	if !p.Everyone || len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], "bütün kullanıcılar") || !p.Approvable {
		t.Errorf("önizleme = %+v", p)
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
