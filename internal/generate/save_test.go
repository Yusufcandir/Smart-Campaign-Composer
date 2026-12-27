package generate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/campaign"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/seed"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// recorder kayıtları saklar ve sorgulanan anı bildirir.
type recorder struct {
	saved   []campaign.Draft
	asOf    []time.Time
	saveErr error
}

func (r *recorder) run(ctx context.Context, client llm.Client, audience []segment.Recipient) []event {
	return r.runBrief(ctx, brief, client, audience)
}

func (r *recorder) runBrief(ctx context.Context, brief string, client llm.Client, audience []segment.Recipient) []event {
	g := &Generator{Client: client, Model: "test",
		Audience: func(_ context.Context, _ *segment.Rule, asOf time.Time) ([]segment.Recipient, error) {
			r.asOf = append(r.asOf, asOf)
			return audience, nil
		},
		Save: func(ctx context.Context, d campaign.Draft) (int64, int64, error) {
			if ctx.Err() != nil {
				return 0, 0, ctx.Err()
			}
			r.saved = append(r.saved, d)
			return 7, 42, r.saveErr
		}}
	var events []event
	g.Run(ctx, brief, func(name string, data any) { events = append(events, event{name, data}) })
	return events
}

// Kayıt, segment olayında gösterilen listeyi ve sorgunun anını kullanır; kitle bir kez sorgulanır.
func TestSaveUsesShownAudience(t *testing.T) {
	client := contentScript(says(wrongRate), says(validContent))
	client.segment = []reply{says(strings.Replace(validSegment, "[]", `[{"kind": "content", "text": "kadın müşteriler"}]`, 1))}
	var r recorder
	events := r.run(t.Context(), client, people)
	if len(r.saved) != 1 || len(r.asOf) != 1 {
		t.Fatalf("%d kayıt, %d sorgu", len(r.saved), len(r.asOf))
	}
	c := last[contentEvent](t, events)
	want := campaign.Draft{Brief: brief, Rule: &segment.Rule{}, SegmentWarnings: events[1].data.(segmentEvent).Warnings,
		AsOf: r.asOf[0], Recipients: people, SMS: c.SMS, EmailSubject: c.EmailSubject, EmailBody: c.EmailBody}
	if !reflect.DeepEqual(r.saved[0], want) || len(want.SegmentWarnings) != 1 {
		t.Errorf("kayıt = %+v\nbeklenen %+v", r.saved[0], want)
	}
	if c.CampaignID != 7 || c.VersionID != 42 {
		t.Errorf("kimlikler = %d, %d", c.CampaignID, c.VersionID)
	}
	if !r.asOf[0].Equal(r.asOf[0].Truncate(time.Microsecond)) {
		t.Errorf("as_of mikrosaniyeden hassas: %s", r.asOf[0])
	}
}

func TestFailedGenerationIsNotSaved(t *testing.T) {
	for name, client := range map[string]*script{
		"geçersiz metin":       contentScript(says(wrongRate), says(wrongRate)),
		"model reddi":          contentScript(fails(llm.ErrRefused)),
		"desteklenmeyen istek": {segment: []reply{says(strings.Replace(validSegment, "[]", `[{"kind": "audience", "text": "Ege"}]`, 1))}},
	} {
		var r recorder
		if events := r.run(t.Context(), client, people); len(r.saved) != 0 || events[len(events)-1].name != "error" {
			t.Errorf("%s: %d kayıt, olaylar %s", name, len(r.saved), names(events))
		}
	}
	var r recorder
	if r.run(t.Context(), contentScript(), nil); len(r.saved) != 0 {
		t.Error("boş kitle kaydedildi")
	}
}

// Sayfa son parçada veya eldeki uzun metin denenirken kapansa da sahipsiz taslak kalmaz;
// sunucu kapanıyorsa bitmiş metin kaydedilir.
func TestCancelBeforeSave(t *testing.T) {
	for _, tt := range []struct {
		name  string
		cause error
		saved int
	}{{"sayfa kapandı", context.Canceled, 0}, {"sunucu kapanıyor", errShutdown, 1}} {
		for _, late := range []bool{false, true} {
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			client := contentScript(func(context.Context, func(string)) (string, error) {
				cancel(tt.cause)
				return validContent, nil
			})
			if late {
				client = contentScript(says(long(150)), func(context.Context, func(string)) (string, error) {
					cancel(tt.cause)
					return "", context.Canceled
				})
			}
			var r recorder
			r.run(ctx, client, people)
			if len(r.saved) != tt.saved {
				t.Errorf("%s, ikinci denemede %t: %d kayıt, beklenen %d", tt.name, late, len(r.saved), tt.saved)
			}
		}
	}
}

func TestSaveErrorIsHidden(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	r := recorder{saveErr: errors.New("gizli metin")}
	events := r.run(t.Context(), contentScript(says(validContent)), people)
	wantNames(t, events, "start segment text text text error")
	if msg := last[errorEvent](t, events).Message; msg != errSave.Error() {
		t.Errorf("mesaj = %q", msg)
	}
	if got := logs.String(); strings.Contains(got, "gizli") || !strings.Contains(got, "error=save") {
		t.Errorf("log = %s", got)
	}
}

// Sınır 10.000 karakterdir; aşan metin yeniden denenir, yine uzunsa uyarıyla kaydedilir.
func TestEmailBodyLimit(t *testing.T) {
	// people içinde email alan en uzun isim 23 karakter.
	bodyOf := func(n int) string {
		data, _ := json.Marshal(map[string]string{"sms": "%30", "email_subject": "%30",
			"email_body": "{{first_name}} %30 " + strings.Repeat("😀", (n-23-5)/2) + strings.Repeat("a", (n-23-5)%2)})
		return string(data)
	}
	for _, tt := range []struct{ length, calls int }{{10_000, 1}, {10_001, 2}} {
		client := contentScript(says(bodyOf(tt.length)), says(bodyOf(tt.length)))
		var r recorder
		c := last[contentEvent](t, r.run(t.Context(), client, people))
		if len(client.contReqs) != tt.calls || len(c.Warnings) != tt.calls-1 || len(r.saved) != 1 {
			t.Errorf("%d karakter: %d çağrı, uyarılar %q", tt.length, len(client.contReqs), c.Warnings)
		}
		if tt.calls == 2 && !strings.Contains(client.contReqs[1].Problem, "Email gövdesi 1 karakter uzun. Sınır 10000") {
			t.Errorf("neden = %q", client.contReqs[1].Problem)
		}
	}
}

type previewResponse struct {
	Version struct{ Recipients int }
	Preview struct {
		Current, Approvable bool
		Recipients          int
		SMS, Email          struct{ Recipients int }
		Blockers            []string
	}
}

func saved(t *testing.T, pool *pgxpool.Pool) (p previewResponse) {
	t.Helper()
	req := httptest.NewRequest("GET", "/", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	http.HandlerFunc(campaign.Get(pool))(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != 200 {
		t.Fatalf("durum = %d: %s", rec.Code, rec.Body)
	}
	return p
}

// Metin üretilirken izin değişirse kayıt gösterilen sayıyı taşır, önizleme
// değişikliği bildirir ve onay reddedilir.
func TestConsentChangeDuringGeneration(t *testing.T) {
	for _, change := range []bool{false, true} {
		pool := dbtest.New(t)
		if err := seed.Run(t.Context(), pool, time.Now()); err != nil {
			t.Fatal(err)
		}
		g := &Generator{Client: llm.Mock{}, Model: llm.MockName,
			Audience: func(ctx context.Context, rule *segment.Rule, asOf time.Time) ([]segment.Recipient, error) {
				return segment.Audience(ctx, pool, rule, asOf)
			},
			Save: func(ctx context.Context, d campaign.Draft) (int64, int64, error) {
				return campaign.Create(ctx, pool, d)
			},
		}
		var shown segmentEvent
		var end string
		g.Run(t.Context(), llm.Examples()[0].Brief, func(name string, data any) {
			end = name
			if name != "segment" {
				return
			}
			shown = data.(segmentEvent)
			if change { // 9: yalnızca email izni olan Ece
				if _, err := pool.Exec(t.Context(), `UPDATE users SET email_consent = false WHERE id = 9`); err != nil {
					t.Error(err)
				}
			}
		})
		if end != "content" {
			t.Fatalf("son olay %s", end)
		}
		got := saved(t, pool)
		if got.Version.Recipients != shown.Recipients || got.Preview.Current == change || got.Preview.Approvable == change {
			t.Errorf("gösterilen %d kişi, kayıt = %+v", shown.Recipients, got)
		}
		today := shown.Recipients
		if change {
			today--
		}
		if got.Preview.Recipients != today || got.Preview.SMS.Recipients != shown.SMSRecipients {
			t.Errorf("bugün %d kişi olmalı: %+v", today, got.Preview)
		}

		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"version_id": 1}`))
		req.SetPathValue("id", "1")
		rec := httptest.NewRecorder()
		campaign.Approve(pool)(rec, req)
		var messages int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM messages`).Scan(&messages); err != nil {
			t.Fatal(err)
		}
		if !change && (rec.Code != 200 || messages != shown.SMSRecipients+shown.EmailRecipients) {
			t.Errorf("onay = %d, %d mesaj", rec.Code, messages)
		}
		if change && (rec.Code != 409 || messages != 0 || !strings.Contains(rec.Body.String(), fmt.Sprintf(`"recipients":%d`, today))) {
			t.Errorf("onay = %d %s, %d mesaj", rec.Code, rec.Body, messages)
		}
	}
}
