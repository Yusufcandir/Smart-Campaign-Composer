package generate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/seed"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

const (
	brief        = "Herkese %30 indirim duyur."
	validSegment = `{"segment": {"cities": null, "cart": null, "purchase": null, "total_spend": null}, "unsupported": []}`
	wrongRate    = `{"sms": "%50 indirim", "email_subject": "a", "email_body": "b"}`
)

// reply sahte LLM'in tek bir denemedeki davranışıdır.
type reply func(ctx context.Context, onChunk func(string)) (string, error)

func says(output string) reply {
	return func(_ context.Context, onChunk func(string)) (string, error) {
		if onChunk != nil {
			onChunk(output)
		}
		return output, nil
	}
}

func fails(err error) reply {
	return func(context.Context, func(string)) (string, error) { return "", err }
}

// breaks yarım metin gönderip kesilir.
func breaks(err error) reply {
	return func(_ context.Context, onChunk func(string)) (string, error) {
		onChunk(`{"sms": "Yarım`)
		return "", err
	}
}

func hangs(ctx context.Context, _ func(string)) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

// script yanıtları sırayla verir ve gelen istekleri saklar.
type script struct {
	segment, content      []reply
	segmentReqs, contReqs []llm.Request
}

func (s *script) Segment(ctx context.Context, req llm.Request) (string, error) {
	s.segmentReqs = append(s.segmentReqs, req)
	return s.segment[len(s.segmentReqs)-1](ctx, nil)
}

func (s *script) Content(ctx context.Context, req llm.Request, onChunk func(string)) (string, error) {
	s.contReqs = append(s.contReqs, req)
	return s.content[len(s.contReqs)-1](ctx, onChunk)
}

func contentScript(replies ...reply) *script {
	return &script{segment: []reply{says(validSegment)}, content: replies}
}

type event struct {
	name string
	data any
}

func person(name string, sms, email bool) segment.Recipient {
	r := segment.Recipient{FirstName: name}
	if sms {
		r.Phone = new("+900001234567")
	}
	if email {
		r.Email = new("a@example.com")
	}
	return r
}

var people = []segment.Recipient{person("Ali", true, true), person("", true, false), person("Muhammed Selahaddin Can", false, true)}

func run(ctx context.Context, client llm.Client, audience []segment.Recipient) []event {
	g := &Generator{Client: client, Model: "test",
		Audience: func(context.Context, *segment.Rule) ([]segment.Recipient, error) { return audience, nil }}
	var events []event
	g.Run(ctx, brief, func(name string, data any) { events = append(events, event{name, data}) })
	return events
}

func names(events []event) string {
	var all []string
	for _, e := range events {
		all = append(all, e.name)
	}
	return strings.Join(all, " ")
}

func last[T any](t *testing.T, events []event) T {
	t.Helper()
	data := events[len(events)-1].data
	if p, ok := data.(*T); ok {
		return *p
	}
	v, ok := data.(T)
	if !ok {
		t.Fatalf("son olay = %+v, olaylar: %s", data, names(events))
	}
	return v
}

func wantNames(t *testing.T, events []event, want string) {
	t.Helper()
	if got := names(events); got != want {
		t.Fatalf("olaylar = %s\nbeklenen  %s\nson veri: %+v", got, want, events[len(events)-1].data)
	}
}

func TestHappyPath(t *testing.T) {
	client := contentScript(says(validContent))
	events := run(t.Context(), client, people)
	wantNames(t, events, "start segment text text text content")
	if got := events[1].data; !reflect.DeepEqual(got, segmentEvent{"Bütün kullanıcılar", true, 3, 2, 2, []string{}}) {
		t.Errorf("segment = %+v", got)
	}
	if c := last[contentEvent](t, events); c.SMS != "Merhaba {{first_name}}, %30 indirim!" || c.Warnings == nil || len(c.Warnings) > 0 {
		t.Errorf("content = %+v", c)
	}
}

// Sınır ilk denemede bildirilir ve her kanal yalnızca kendi alıcılarına göre hesaplanır.
func TestFirstAttemptCarriesLimits(t *testing.T) {
	client := contentScript(says(validContent))
	run(t.Context(), client, people)
	want := llm.Request{Brief: brief,
		SMS:          message.Limit{Max: 160, Name: 18}, // yedek hitap
		EmailSubject: message.Limit{Max: 80, Name: 23}}
	if client.contReqs[0] != want {
		t.Errorf("istek = %+v\nbeklenen %+v", client.contReqs[0], want)
	}
}

func TestInvalidContentIsRetriedOnceWithReason(t *testing.T) {
	client := contentScript(says(wrongRate), says(validContent))
	events := run(t.Context(), client, people)
	wantNames(t, events, "start segment text text text reset text text text content")
	second := client.contReqs[1]
	if second.Previous != wrongRate || !strings.Contains(second.Problem, "%50") || second.SMS.Max != 160 {
		t.Errorf("ikinci istek = %+v", second)
	}
}

func TestInvalidContentTwiceShowsError(t *testing.T) {
	client := contentScript(says(wrongRate), says(wrongRate))
	events := run(t.Context(), client, people)
	wantNames(t, events, "start segment text text text reset text text text error")
	if msg := last[errorEvent](t, events).Message; !strings.Contains(msg, "%50") {
		t.Errorf("mesaj = %q", msg)
	}
	if len(client.contReqs) != 2 {
		t.Errorf("%d çağrı yapıldı", len(client.contReqs))
	}
}

func TestSegmentRetry(t *testing.T) {
	bad := `{"segment": null, "unsupported": []}`
	client := &script{segment: []reply{says(bad), says(validSegment)}, content: []reply{says(validContent)}}
	wantNames(t, run(t.Context(), client, people), "start reset segment text text text content")
	if r := client.segmentReqs[1]; r.Previous != bad || r.Problem == "" {
		t.Errorf("ikinci istek = %+v", r)
	}

	client = &script{segment: []reply{says(bad), says(bad)}}
	wantNames(t, run(t.Context(), client, people), "start reset error")
}

func TestUnsupportedConditionStopsBeforeContent(t *testing.T) {
	client := &script{segment: []reply{says(strings.Replace(validSegment, "[]", `[{"kind": "audience", "text": "Ege bölgesi"}]`, 1))}}
	events := run(t.Context(), client, people)
	wantNames(t, events, "start error")
	if msg := last[errorEvent](t, events).Message; !strings.Contains(msg, "Ege bölgesi") {
		t.Errorf("mesaj = %q", msg)
	}
}

// Model bir kitle koşulunu yanlışlıkla content sayarsa pazarlamacı bunu görebilmeli.
func TestContentRequestIsShownAsWarning(t *testing.T) {
	client := contentScript(says(validContent))
	client.segment = []reply{says(strings.Replace(validSegment, "[]", `[{"kind": "content", "text": "kadın müşteriler"}]`, 1))}
	events := run(t.Context(), client, people)
	wantNames(t, events, "start segment text text text content")
	if w := events[1].data.(segmentEvent).Warnings; len(w) != 1 || !strings.Contains(w[0], `"kadın müşteriler"`) {
		t.Errorf("uyarılar = %q", w)
	}
}

func TestEmptyAudienceStopsBeforeContent(t *testing.T) {
	client := contentScript()
	events := run(t.Context(), client, nil)
	wantNames(t, events, "start segment error")
	if last[errorEvent](t, events).Message != errNobody.Error() || len(client.contReqs) != 0 {
		t.Errorf("mesaj = %+v, içerik çağrısı = %d", events[2].data, len(client.contReqs))
	}
}

func TestAudienceErrorIsHidden(t *testing.T) {
	g := &Generator{Client: contentScript(), Audience: func(context.Context, *segment.Rule) ([]segment.Recipient, error) {
		return nil, errors.New("password=gizli")
	}}
	var events []event
	g.Run(t.Context(), brief, func(name string, data any) { events = append(events, event{name, data}) })
	if last[errorEvent](t, events).Message != errAudience.Error() {
		t.Errorf("olaylar = %+v", events)
	}
}

// long isim dışında n karakterlik SMS'i olan, başka sorunu olmayan içeriktir.
func long(n int) string {
	sms := "{{first_name}} %30 " + strings.Repeat("a", n-5)
	data, _ := json.Marshal(map[string]string{"sms": sms, "email_subject": "%30", "email_body": "%30"})
	return string(data)
}

func TestTooLongText(t *testing.T) {
	const kept = "ilk metin gösteriliyor"
	hard := errors.New("kesildi")
	tests := []struct {
		name          string
		first, second reply
		wantLength    int  // gösterilen SMS'in isim dışındaki uzunluğu
		wantKept      bool // ikinci denemenin başarısız olduğu uyarısı
	}{
		{"ikincisi düzelir", says(long(150)), says(long(142)), 142, false},
		{"ikincisi daha az aşar", says(long(170)), says(long(150)), 150, false},
		{"ikincisi daha çok aşar", says(long(150)), says(long(170)), 150, false},
		{"ikincisi kurala uymaz", says(long(150)), says(wrongRate), 150, true},
		{"ikincisi yarıda kesilir", says(long(150)), breaks(hard), 150, true},
		{"ikincisi kalıcı hata alır", says(long(150)), fails(llm.ErrPermanent), 150, true},
		{"ikincisi reddedilir", says(long(150)), fails(llm.ErrRefused), 150, true},
		{"ikincisi 429 alır", says(long(150)), fails(&llm.BusyError{RetryAfter: time.Hour}), 150, true},
		{"ilki kurala uymaz, ikincisi uzun", says(wrongRate), says(long(150)), 150, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := contentScript(tt.first, tt.second)
			c := last[contentEvent](t, run(t.Context(), client, people))
			if len(client.contReqs) != 2 {
				t.Errorf("%d çağrı yapıldı", len(client.contReqs))
			}
			if got := message.Length(strings.TrimPrefix(c.SMS, "{{first_name}}")); got != tt.wantLength {
				t.Errorf("SMS uzunluğu = %d, beklenen %d", got, tt.wantLength)
			}
			warnings := strings.Join(c.Warnings, "\n")
			if tooLong := strings.Contains(warnings, "sınırını aşıyor"); tooLong != (tt.wantLength > 142) {
				t.Errorf("uzunluk uyarısı = %v: %q", tooLong, warnings)
			}
			if strings.Contains(warnings, kept) != tt.wantKept {
				t.Errorf("uyarılar = %q", warnings)
			}
		})
	}
}

// Alıcısı olmayan kanalın metni kimseye gitmez, uzunluğu sorun değildir.
func TestLengthIgnoredWithoutRecipients(t *testing.T) {
	longSubject := `{"sms": "%30", "email_subject": "%30 ` + strings.Repeat("a", 100) + `", "email_body": "%30"}`
	tests := []struct {
		name, output string
		person       segment.Recipient
		calls        int
	}{
		{"SMS alıcısı yok", long(200), person("Ali", false, true), 1},
		{"SMS alıcısı var", long(200), person("Ali", true, false), 2},
		{"email alıcısı yok", longSubject, person("Ali", true, false), 1},
		{"email alıcısı var", longSubject, person("Ali", false, true), 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := contentScript(says(tt.output), says(tt.output))
			c := last[contentEvent](t, run(t.Context(), client, []segment.Recipient{tt.person}))
			if len(client.contReqs) != tt.calls || len(c.Warnings) != tt.calls-1 {
				t.Errorf("%d çağrı, uyarılar = %q", len(client.contReqs), c.Warnings)
			}
		})
	}
}

// Modele verilen nedende sayılar doğru olmalı ve alıcı ismi geçmemeli.
func TestTooLongProblemCountsNameTwice(t *testing.T) {
	secret := person(strings.Repeat("Gizli", 8)+"x", true, true) // 41 karakter
	output := `{"sms": "{{first_name}} {{first_name}} %30` + strings.Repeat("a", 80) + `", "email_subject": "%30", "email_body": "%30"}`
	client := contentScript(says(output), says(output))
	run(t.Context(), client, []segment.Recipient{secret})
	problem := client.contReqs[1].Problem
	for _, want := range []string{"7 karakter uzun", "2 kez", "41 karakter", "en fazla 78 karakter"} {
		if !strings.Contains(problem, want) {
			t.Errorf("neden %q içermeli: %s", want, problem)
		}
	}
	if strings.Contains(problem, "Gizli") {
		t.Errorf("isim modele sızdı: %s", problem)
	}
}

func TestErrorsAndWaits(t *testing.T) {
	busy := func(d time.Duration) error { return fmt.Errorf("api: %w", &llm.BusyError{RetryAfter: d}) }
	tests := []struct {
		name  string
		err   error
		calls int
		wait  time.Duration
		want  string // hata mesajı; boşsa ikinci deneme başarılı
	}{
		{"kalıcı hata", fmt.Errorf("401: %w", llm.ErrPermanent), 1, 0, "harcama sınırını"},
		{"model reddi", llm.ErrRefused, 1, 0, "reddetti"},
		{"bağlantı hatası", errors.New("connection reset"), 2, 0, ""},
		{"yoğun, süre yok", busy(0), 2, 2 * time.Second, ""},
		{"yoğun, kısa süre", busy(7 * time.Second), 2, 7 * time.Second, ""},
		{"yoğun, sınırdaki süre", busy(10 * time.Second), 2, 10 * time.Second, ""},
		{"yoğun, uzun süre", busy(10*time.Second + 1), 1, 0, "11 saniye sonra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client := contentScript(breaks(tt.err), says(validContent))
				start := time.Now()
				events := run(t.Context(), client, people)
				if waited := time.Since(start); waited != tt.wait || len(client.contReqs) != tt.calls {
					t.Errorf("bekleme = %s, çağrı = %d", waited, len(client.contReqs))
				}
				if tt.want == "" {
					wantNames(t, events, "start segment text reset text text text content")
					if client.contReqs[1].Problem != "" {
						t.Errorf("kesilen yanıt modele geri verildi: %+v", client.contReqs[1])
					}
				} else if msg := last[errorEvent](t, events).Message; !strings.Contains(msg, tt.want) {
					t.Errorf("mesaj = %q", msg)
				}
			})
		})
	}
}

func TestTimeouts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		events := run(t.Context(), contentScript(hangs, hangs), people)
		wantNames(t, events, "start segment reset error")
		if waited := time.Since(start); waited != 2*contentTimeout {
			t.Errorf("içerik süresi = %s", waited)
		}
		start = time.Now()
		wantNames(t, run(t.Context(), &script{segment: []reply{hangs, hangs}}, people), "start reset error")
		if waited := time.Since(start); waited != 2*segmentTimeout {
			t.Errorf("segment süresi = %s", waited)
		}
	})
}

func TestPageClosedDuringWaitStopsRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		client := contentScript(fails(&llm.BusyError{RetryAfter: 8 * time.Second}))
		start := time.Now()
		run(ctx, client, people)
		if waited := time.Since(start); waited != time.Second || len(client.contReqs) != 1 {
			t.Errorf("bekleme = %s, çağrı = %d", waited, len(client.contReqs))
		}
	})
}

// İptalden sonra yeniden deneme duyurulmaz ve hata, iptalin nedenidir.
func TestCancelIsNotReportedAsRetry(t *testing.T) {
	for _, first := range [][]reply{nil, {says(wrongRate)}} { // ilk ve ikinci denemede
		ctx, cancel := context.WithCancelCause(t.Context())
		stops := func(context.Context, func(string)) (string, error) {
			cancel(errShutdown)
			return "", context.Canceled
		}
		events := run(ctx, contentScript(append(first, stops)...), people)
		if resets := strings.Count(names(events), "reset"); resets != len(first) {
			t.Errorf("%d reset: %s", resets, names(events))
		}
		if msg := last[errorEvent](t, events).Message; msg != errShutdown.Error() {
			t.Errorf("mesaj = %q", msg)
		}
	}
}

// Kapanma ikinci denemeye denk gelse bile eldeki uzun metin kaybolmaz.
func TestShutdownKeepsTooLongText(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	stops := func(context.Context, func(string)) (string, error) {
		cancel(errShutdown)
		return "", context.Canceled
	}
	c := last[contentEvent](t, run(ctx, contentScript(says(long(150)), stops), people))
	if len(c.Warnings) != 2 {
		t.Errorf("uyarılar = %q", c.Warnings)
	}
}

// Mock'un bütün örnekleri gerçek seed kitlesiyle, uçtan uca.
func TestMockExamplesWithSeed(t *testing.T) {
	asOf := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	pool := dbtest.New(t)
	if err := seed.Run(t.Context(), pool, asOf); err != nil {
		t.Fatal(err)
	}
	g := &Generator{Client: llm.Mock{}, Model: llm.MockName,
		Audience: func(ctx context.Context, rule *segment.Rule) ([]segment.Recipient, error) {
			return segment.Audience(ctx, pool, rule, asOf)
		}}
	everyone, err := segment.Audience(t.Context(), pool, &segment.Rule{}, asOf)
	if err != nil {
		t.Fatal(err)
	}
	var allNames []string
	for _, r := range everyone {
		allNames = append(allNames, r.FirstName)
	}

	wantLast := []string{"content", "content", "content", "error", "content"}
	for i, example := range llm.Examples() {
		var events []event
		g.Run(t.Context(), example, func(name string, data any) { events = append(events, event{name, data}) })
		if got := events[len(events)-1].name; got != wantLast[i] {
			t.Errorf("%s: son olay %s: %+v", example, got, events[len(events)-1].data)
			continue
		}
		if resets := slices.IndexFunc(events, func(e event) bool { return e.name == "reset" }); (resets >= 0) != (i == 4) {
			t.Errorf("%s: olaylar %s", example, names(events))
		}
		if wantLast[i] != "content" {
			continue
		}
		c := last[contentEvent](t, events)
		if len(c.Warnings) > 0 {
			t.Errorf("%s: uyarılar %q", example, c.Warnings)
		}
		// En uzun isim dahil bütün kullanıcılarda 160'a sığmalı.
		p, err := message.SMS.Preview(c.SMS, allNames)
		if err != nil || p.OverLimit != 0 {
			t.Errorf("%s: önizleme %+v, hata %v", example, p, err)
		}
		s := events[1].data.(segmentEvent)
		if len(s.Warnings) > 0 {
			t.Errorf("%s: kitle uyarıları %q", example, s.Warnings)
		}
		t.Logf("kitle %d (SMS %d, email %d), en uzun SMS %d", s.Recipients, s.SMSRecipients, s.EmailRecipients, message.Length(p.Longest))
		if i == 0 && s.Recipients != 456 {
			t.Errorf("örnek brief %d kişi seçti", s.Recipients)
		}
		if s.SMSRecipients == 0 || s.SMSRecipients >= s.Recipients || s.EmailRecipients == 0 || s.EmailRecipients >= s.Recipients {
			t.Errorf("kanal sayıları = %+v", s)
		}
	}
}
