package campaign

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func getStatus(pool *pgxpool.Pool, id any) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/campaigns/{id}/status", Status(pool))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", fmt.Sprintf("/api/campaigns/%v/status", id), nil))
	return rec
}

// status cevabı okur; sayıların toplamını ve finished'ı her cevapta denetler.
func status(t *testing.T, pool *pgxpool.Pool, id int64) statusResponse {
	t.Helper()
	s := decode[statusResponse](t, getStatus(pool, id), 200)
	open := 0
	for _, c := range s.Channels {
		if sum := c.Waiting + c.Sending + c.Retrying + c.Sent + c.Failed + c.Uncertain + c.Skipped; sum != c.Total {
			t.Errorf("%s: toplam %d, sayıların toplamı %d", c.Channel, c.Total, sum)
		}
		open += c.Waiting + c.Sending + c.Retrying
	}
	if s.Finished != (open == 0) {
		t.Errorf("finished = %t, bitmemiş mesaj = %d", s.Finished, open)
	}
	return s
}

// setupSeven iki kanaldan da ulaşılan 7 İstanbullu yazar: 1, 2, 3, 5, 6, 7 ve 8.
func setupSeven(t *testing.T) (*pgxpool.Pool, Draft) {
	t.Helper()
	pool, d := setup(t)
	exec(t, pool, `UPDATE users SET email_consent = true;
		INSERT INTO users SELECT i, 'Ali', i || '@example.com', '+90000000' || (1000 + i), 'İstanbul', true, true FROM generate_series(5, 8) i`)
	d.Rule = istanbul
	return pool, d
}

// approved verilen kanallarla onaylanmış bir kampanya yazar.
func approved(t *testing.T, pool *pgxpool.Pool, d Draft, sms, email string) int64 {
	t.Helper()
	id, version := create(t, pool, d)
	version = decode[campaignResponse](t, post(pool, id, request(version, sms, email)), 201).Version.ID
	decode[approvalResponse](t, approveVersion(pool, id, version), 200)
	return id
}

const reset = `UPDATE messages SET status = 'pending', claim_no = 0, attempts = 0, maybe_accepted = false,
	lease_until = NULL, finished_at = NULL, last_error = NULL, next_attempt_at = now()`

// Her durum tek başına denenir: iki sayı birbirinin yerine yazılsa da görülür.
func TestStatusCountsEveryState(t *testing.T) {
	pool, d := setupSeven(t)
	id := approved(t, pool, d, newSMS, newEmail)
	untouched := channelStatus{Channel: "email", Total: 7, Waiting: 7}
	for _, tt := range []struct {
		name, set string
		want      channelStatus
	}{
		{"bekliyor", `status = 'pending'`, channelStatus{Waiting: 7}},
		{"yolda", `status = 'sending', claim_no = 1, attempts = 1, lease_until = now() + interval '1 minute'`, channelStatus{Waiting: 6, Sending: 1}},
		{"tekrar denenecek", `claim_no = 1, attempts = 1, maybe_accepted = true, last_error = 'timeout'`, channelStatus{Waiting: 6, Retrying: 1, NextRetrySeconds: new(0)}},
		{"429, deneme hakkı geri verildi", `claim_no = 1, attempts = 0, last_error = 'http_429'`, channelStatus{Waiting: 6, Retrying: 1, NextRetrySeconds: new(0)}},
		{"gönderildi", `status = 'sent', claim_no = 1, attempts = 1, finished_at = now()`, channelStatus{Waiting: 6, Sent: 1}},
		{"başarısız", `status = 'failed', claim_no = 1, attempts = 1, finished_at = now()`, channelStatus{Waiting: 6, Failed: 1}},
		{"belirsiz", `status = 'uncertain', maybe_accepted = true, claim_no = 5, attempts = 5, finished_at = now()`, channelStatus{Waiting: 6, Uncertain: 1}},
		{"izni geri çekildi", `status = 'skipped', finished_at = now()`, channelStatus{Waiting: 6, Skipped: 1}},
	} {
		exec(t, pool, reset)
		exec(t, pool, `UPDATE messages SET `+tt.set+` WHERE channel = 'sms' AND user_id = 2`)
		tt.want.Channel, tt.want.Total = "sms", 7
		if got := status(t, pool, id).Channels; !reflect.DeepEqual(got, []channelStatus{tt.want, untouched}) {
			t.Errorf("%s: %+v", tt.name, got)
		}
	}
}

// Hangi kanalda olursa olsun tek bir bitmemiş mesaj bile kampanyayı bitmemiş gösterir.
func TestStatusIsNotFinishedWhileAnyMessageIsOpen(t *testing.T) {
	pool, d := setupSeven(t)
	id := approved(t, pool, d, newSMS, newEmail)
	for _, channel := range []string{"sms", "email"} {
		for name, set := range map[string]string{
			"bekliyor":         `claim_no = 0`,
			"yolda":            `status = 'sending', claim_no = 1, lease_until = now() + interval '1 minute'`,
			"tekrar denenecek": `claim_no = 1`,
		} {
			exec(t, pool, reset)
			exec(t, pool, `UPDATE messages SET `+set+` WHERE channel = '`+channel+`' AND user_id = 8`)
			exec(t, pool, `UPDATE messages SET status = 'sent', finished_at = now() WHERE NOT (channel = '`+channel+`' AND user_id = 8)`)
			if status(t, pool, id).Finished {
				t.Errorf("%s %s: finished true", channel, name)
			}
		}
	}
	exec(t, pool, reset)
	exec(t, pool, `UPDATE messages SET status = 'sent', finished_at = now()`)
	if !status(t, pool, id).Finished {
		t.Error("bütün mesajlar gitti, finished false")
	}
}

// Duraklama kanalındır: o kanaldan gönderen her kampanyada görünür, süresi geçince kaybolur.
func TestStatusShowsPauseOnEveryCampaign(t *testing.T) {
	pool, d := setupSeven(t)
	first, second := approved(t, pool, d, newSMS, newEmail), approved(t, pool, d, newSMS, newEmail)
	paused := func(id int64) (sms, email *int) {
		s := status(t, pool, id)
		return s.Channels[0].PausedSeconds, s.Channels[1].PausedSeconds
	}
	for _, id := range []int64{first, second} {
		if sms, email := paused(id); sms != nil || email != nil {
			t.Errorf("kampanya %d: kanal durmadan %v, %v", id, sms, email)
		}
	}
	exec(t, pool, `UPDATE channels SET paused_until = now() + interval '1 hour' WHERE channel = 'sms'`)
	for _, id := range []int64{first, second} {
		if sms, email := paused(id); sms == nil || *sms < 3000 || *sms > 3600 || email != nil {
			t.Errorf("kampanya %d: SMS durdu, %v, %v", id, sms, email)
		}
	}
	exec(t, pool, `UPDATE channels SET paused_until = now() - interval '1 minute' WHERE channel = 'sms'`)
	for _, id := range []int64{first, second} {
		if sms, _ := paused(id); sms != nil {
			t.Errorf("kampanya %d: süresi geçmiş duraklama %d", id, *sms)
		}
	}
}

func TestStatusNextRetryIsTheEarliest(t *testing.T) {
	pool, d := setupSeven(t)
	id := approved(t, pool, d, newSMS, newEmail)
	// Hiç denenmemiş mesajın sırası çoktan gelmiştir, sıradaki tekrar sayılmaz.
	exec(t, pool, `UPDATE messages SET claim_no = 1, attempts = 1, next_attempt_at = now() + user_id * interval '1 hour'
		WHERE channel = 'sms' AND user_id IN (2, 3)`)
	sms := status(t, pool, id).Channels[0]
	if sms.Retrying != 2 || sms.NextRetrySeconds == nil || *sms.NextRetrySeconds < 6600 || *sms.NextRetrySeconds > 7200 {
		t.Errorf("sms = %+v", sms)
	}
}

// Kapalı kanalın mesajı yoktur, cevapta da yer almaz.
func TestStatusOfOneChannel(t *testing.T) {
	pool, d := setupSeven(t)
	both := approved(t, pool, d, newSMS, newEmail)
	for channel, id := range map[string]int64{
		"sms": approved(t, pool, d, newSMS, "null"), "email": approved(t, pool, d, "null", newEmail),
	} {
		got := status(t, pool, id)
		if !reflect.DeepEqual(got.Channels, []channelStatus{{Channel: channel, Total: 7, Waiting: 7}}) {
			t.Errorf("yalnızca %s: %+v", channel, got)
		}
	}
	if got := status(t, pool, both); len(got.Channels) != 2 || got.Channels[0].Total != 7 || got.Channels[1].Total != 7 {
		t.Errorf("iki kanallı kampanya: %+v", got)
	}
}

func TestStatusErrors(t *testing.T) {
	pool, d := setup(t)
	id, _ := create(t, pool, d)
	wantError(t, getStatus(pool, id), 409, "not_approved")
	for _, missing := range []any{id + 1, "abc"} {
		wantError(t, getStatus(pool, missing), 404, "not_found")
	}
}

// Sayfanın testleri gönderim durumunu bu dosyadan okur. Sırayla: sırada, gönderiliyor, SMS durdu,
// yalnızca tekrar bekleyen var, gönderildi, sorunlu bitti.
func TestPageReadsRealStatus(t *testing.T) {
	pool, d := setupSeven(t)
	id := approved(t, pool, d, newSMS, newEmail)
	var answers strings.Builder
	answer := func(changes ...string) {
		t.Helper()
		for _, sql := range changes {
			exec(t, pool, sql)
		}
		status(t, pool, id)
		body := getStatus(pool, id).Body.String()
		// Test sürerken azalan süreler sabitlenir.
		body = regexp.MustCompile(`"paused_seconds":\d+`).ReplaceAllString(body, `"paused_seconds":4`)
		answers.WriteString(regexp.MustCompile(`"next_retry_seconds":[1-9]\d*`).ReplaceAllString(body, `"next_retry_seconds":40`))
	}
	answer()
	answer(`UPDATE messages SET status = 'sent', claim_no = 1, attempts = 1, finished_at = now() WHERE user_id <= 3`,
		`UPDATE messages SET status = 'sending', claim_no = 1, attempts = 1, lease_until = now() + interval '1 hour' WHERE user_id = 5`,
		`UPDATE messages SET claim_no = 1, last_error = 'http_429', next_attempt_at = now() + interval '1 hour' WHERE user_id = 6`)
	answer(`UPDATE channels SET paused_until = now() + interval '1 hour' WHERE channel = 'sms'`)
	const finish = `lease_until = NULL, claim_no = 1, attempts = 1, finished_at = now()`
	answer(`UPDATE channels SET paused_until = NULL`,
		`UPDATE messages SET status = 'sent', `+finish+` WHERE status <> 'sent' AND NOT (channel = 'email' AND user_id = 6)`)
	answer(`UPDATE messages SET status = 'sent', ` + finish)
	answer(`UPDATE messages SET status = 'failed' WHERE channel = 'sms' AND user_id = 2`,
		`UPDATE messages SET status = 'uncertain', maybe_accepted = true WHERE user_id = 3`,
		`UPDATE messages SET status = 'skipped' WHERE channel = 'email' AND user_id = 5`)
	matches(t, "status.jsonl", answers.String())
}
