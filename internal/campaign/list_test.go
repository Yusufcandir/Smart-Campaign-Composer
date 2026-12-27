package campaign

import (
	"fmt"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func list(t *testing.T, pool *pgxpool.Pool) []listedCampaign {
	t.Helper()
	rec := httptest.NewRecorder()
	List(pool)(rec, httptest.NewRequest("GET", "/api/campaigns", nil))
	return decode[map[string][]listedCampaign](t, rec, 200)["campaigns"]
}

func TestListShowsLastFiveNewestFirst(t *testing.T) {
	pool, d := setup(t)
	if got := list(t, pool); got == nil || len(got) != 0 { // null değil, boş liste
		t.Fatalf("kampanya yokken %#v", got)
	}
	for i := range 6 {
		d.Brief = fmt.Sprint("brief ", i+1)
		create(t, pool, d)
	}
	var got []string
	for _, c := range list(t, pool) {
		if c.CreatedAt.IsZero() || c.Status != "draft" || c.Problems != 0 {
			t.Errorf("%+v", c)
		}
		got = append(got, fmt.Sprint(c.ID, " ", c.Brief))
	}
	if want := []string{"6 brief 6", "5 brief 5", "4 brief 4", "3 brief 3", "2 brief 2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("liste = %q", got)
	}
}

// Liste ile kampanya sayfası aynı şeyi söylemelidir. Beklenen değer /status cevabından, sayfanın
// (SendingPanel.vue) kuralıyla da hesaplanır.
func TestListAgreesWithStatus(t *testing.T) {
	pool, d := setupSeven(t)
	id := approved(t, pool, d, newSMS, newEmail)
	other := approved(t, pool, d, newSMS, "null") // başka kampanyanın mesajları karışmaz
	const one, done = ` WHERE campaign_id = 1 AND channel = 'email' AND user_id = 2`, `, claim_no = 1, attempts = 1, finished_at = now()`
	const finish = `UPDATE messages SET status = 'sent'` + done + ` WHERE campaign_id = 1`
	for _, tt := range []struct {
		name, first, then string
		status            string
		problems          int
	}{
		{"alınmadı", "", "", "queued", 0},
		{"biri yolda", "", `status = 'sending', claim_no = 1, attempts = 1, lease_until = now() + interval '1 minute'`, "sending", 0},
		{"429, deneme hakkı geri verildi", "", `claim_no = 1, last_error = 'http_429'`, "sending", 0},
		{"biri gitti", "", `status = 'sent'` + done, "sending", 0},
		{"alınmadan izni geri çekildi", "", `status = 'skipped', finished_at = now()`, "sending", 1},
		{"yalnızca hiç alınmamış bir mesaj kaldı", finish, `status = 'pending', claim_no = 0, attempts = 0, finished_at = NULL`, "sending", 0},
		{"yalnızca tekrar kaldı", finish, `status = 'pending', finished_at = NULL`, "sending", 0},
		{"yalnızca yoldaki kaldı", finish, `status = 'sending', finished_at = NULL, lease_until = now() + interval '1 minute'`, "sending", 0},
		{"hepsi gitti", finish, "", "finished", 0},
		{"biri başarısız", finish, `status = 'failed'`, "finished", 1},
		{"biri belirsiz", finish, `status = 'uncertain', maybe_accepted = true`, "finished", 1},
		{"birinin izni geri çekildi", finish, `status = 'skipped'`, "finished", 1},
	} {
		exec(t, pool, reset)
		if tt.first != "" {
			exec(t, pool, tt.first)
		}
		if tt.then != "" {
			exec(t, pool, `UPDATE messages SET `+tt.then+one)
		}
		s, untouched, problems := status(t, pool, id), true, 0
		for _, c := range s.Channels {
			untouched = untouched && c.Waiting == c.Total
			problems += c.Failed + c.Uncertain + c.Skipped
		}
		page := "sending"
		if s.Finished {
			page = "finished"
		} else if untouched {
			page = "queued"
		}
		got := list(t, pool)
		if len(got) != 2 || got[1].ID != id || got[1].Status != tt.status || got[1].Problems != tt.problems {
			t.Errorf("%s: %+v", tt.name, got)
		}
		if page != tt.status || problems != tt.problems {
			t.Errorf("%s: kampanya sayfası %s, %d sorunlu", tt.name, page, problems)
		}
		if got[0].ID != other || got[0].Status != "queued" || got[0].Problems != 0 {
			t.Errorf("%s: öbür kampanya %+v", tt.name, got[0])
		}
	}
}

// Sayfanın testleri listeyi bu dosyadan okur. Yeniden eskiye: taslak, sırada, gönderiliyor, gönderildi, sorunlu bitti.
func TestPageReadsRealList(t *testing.T) {
	pool, d := setupSeven(t)
	for i := range 4 {
		d.Brief = []string{"Sepetini bırakanlara %30 indirim", "Bütün kullanıcılara\nyeni sezonu duyur", "Geri çağır", "Hafta sonu kargo bedava"}[i]
		approved(t, pool, d, newSMS, newEmail)
	}
	d.Brief = "Yalnızca İstanbul"
	create(t, pool, d)
	exec(t, pool, `UPDATE campaigns SET created_at = '2026-12-27 10:00+00'::timestamptz + id * interval '1 minute'`)
	exec(t, pool, `UPDATE messages SET status = 'sent', claim_no = 1, attempts = 1, finished_at = now()
		WHERE campaign_id <= 2 OR campaign_id = 3 AND user_id = 1`)
	exec(t, pool, `UPDATE messages SET status = 'failed' WHERE campaign_id = 1`)
	rec := httptest.NewRecorder()
	List(pool)(rec, httptest.NewRequest("GET", "/api/campaigns", nil))
	matches(t, "campaigns.json", rec.Body.String())
}
