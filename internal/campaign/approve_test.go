package campaign

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

func postApprove(pool *pgxpool.Pool, id any, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/campaigns/{id}/approve", Approve(pool))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", fmt.Sprintf("/api/campaigns/%v/approve", id), strings.NewReader(body)))
	return rec
}

func approveVersion(pool *pgxpool.Pool, id, version int64) *httptest.ResponseRecorder {
	return postApprove(pool, id, fmt.Sprintf(`{"version_id": %d}`, version))
}

// setupIstanbul 1, 2 ve 3'ten oluşan kitleye onaylanabilir bir kampanya kaydeder: 3 SMS, 2 email.
func setupIstanbul(t *testing.T) (pool *pgxpool.Pool, id, version int64) {
	t.Helper()
	pool, d := setup(t)
	var err error
	if d.Recipients, err = segment.Audience(t.Context(), pool, istanbul, asOf); err != nil {
		t.Fatal(err)
	}
	d.Rule = istanbul
	id, version = create(t, pool, d)
	return pool, id, version
}

// queued kampanyanın yazılmış mesajlarıdır, özetteki sırayla.
func queued(t *testing.T, pool *pgxpool.Pool, id int64) []outgoing {
	t.Helper()
	rows, _ := pool.Query(t.Context(), `SELECT user_id, channel, destination, COALESCE(subject, ''), body
		FROM messages WHERE campaign_id = $1 ORDER BY user_id, channel DESC`, id)
	messages, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (m outgoing, err error) {
		return m, row.Scan(&m.userID, &m.channel, &m.destination, &m.subject, &m.body)
	})
	if err != nil {
		t.Fatal(err)
	}
	return messages
}

// wantUnapproved onayın da mesajın da olmadığını doğrular.
func wantUnapproved(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	if n := len(queued(t, pool, id)); n != 0 {
		t.Errorf("%d mesaj yazıldı", n)
	}
	if c := getCampaign(t, pool, id); c.Approved != nil || c.Preview == nil {
		t.Errorf("onay = %+v, önizleme = %+v", c.Approved, c.Preview)
	}
}

func TestApproveQueuesPreviewedMessages(t *testing.T) {
	pool, id, version := setupIstanbul(t)
	preview := getCampaign(t, pool, id).Preview
	if !preview.Approvable {
		t.Fatalf("engeller = %q", preview.Blockers)
	}
	a := decode[approvalResponse](t, approveVersion(pool, id, version), 200)
	if a.CampaignID != id || a.VersionID != version || a.Messages != preview.Messages {
		t.Errorf("onay = %+v, önizleme %d mesaj", a, preview.Messages)
	}

	// 2'nin email izni yok, 4 başka şehirde.
	got := queued(t, pool, id)
	want := []outgoing{
		{1, "sms", "+900000000001", "", "Merhaba Ali, %30"},
		{1, "email", "ali@example.com", "%30 indirim", "Merhaba Ali,\n\n%30"},
		{2, "sms", "+900000000002", "", "Merhaba Değerli Müşterimiz, %30"},
		{3, "sms", "+900000000003", "", "Merhaba Can, %30"},
		{3, "email", "can@example.com", "%30 indirim", "Merhaba Can,\n\n%30"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mesajlar = %+v", got)
	}
	v, err := latest(t.Context(), pool, id)
	if err != nil || !bytes.Equal(digest(got), v.hash) {
		t.Errorf("yazılan mesajların özeti versiyonunkinden farklı, %v", err)
	}
	// Önizlemede gösterilen her örnek, yazılan bir mesajla birebir aynıdır.
	for _, e := range preview.Examples {
		found := false
		for _, m := range got {
			found = found || m.channel == e.Channel && m.subject == e.Subject && m.body == e.Body
		}
		if !found {
			t.Errorf("örnek yazılmadı: %+v", e)
		}
	}
	var ready int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM messages WHERE version_id = $1 AND status = 'pending'
		AND next_attempt_at <= now() AND deadline_at = $2::timestamptz + interval '1 hour'`, version, a.ApprovedAt).Scan(&ready); err != nil || ready != len(want) {
		t.Errorf("%d mesaj gönderime hazır, %v", ready, err)
	}

	// Onaydan sonra bugünkü kitle gösterilmez, cevap onay cevabıyla aynı bilgiyi taşır. Kitle cümlesi kalır.
	if c := getCampaign(t, pool, id); c.Approved == nil || *c.Approved != a || c.Preview != nil || c.Version.ID != version ||
		c.Version.Audience != "Şehri İstanbul olan kullanıcılar" {
		t.Errorf("GET = %+v", c)
	}
}

// Mesajların durumu ve kitle değişse bile tekrar gelen onay ilk cevabı alır.
func TestRepeatedApprovalReturnsFirstResult(t *testing.T) {
	pool, id, version := setupIstanbul(t)
	first := approveVersion(pool, id, version)
	decode[approvalResponse](t, first, 200)
	exec(t, pool, `UPDATE messages SET status = 'sent', finished_at = now() WHERE user_id = 1;
		UPDATE users SET sms_consent = false, email_consent = false;`)
	if again := approveVersion(pool, id, version); again.Code != 200 || again.Body.String() != first.Body.String() {
		t.Errorf("ikinci cevap = %d %s\nilk cevap %s", again.Code, again.Body, first.Body)
	}
	if n := len(queued(t, pool, id)); n != 5 {
		t.Errorf("%d mesaj", n)
	}
}

func TestOnlyLatestVersionIsApproved(t *testing.T) {
	pool, id, first := setupIstanbul(t)
	second := decode[campaignResponse](t, post(pool, id, request(first, newSMS, "null")), 201).Version.ID

	wantError(t, approveVersion(pool, id, first), 409, "stale_version")
	wantUnapproved(t, pool, id)
	if a := decode[approvalResponse](t, approveVersion(pool, id, second), 200); a.Messages != 3 { // email kapalı
		t.Errorf("onay = %+v", a)
	}
	for _, other := range []int64{first, second + 1} {
		wantError(t, approveVersion(pool, id, other), 409, "already_approved")
	}
	if n := len(queued(t, pool, id)); n != 3 {
		t.Errorf("%d mesaj", n)
	}
}

func TestApproveRejectsChangedAudience(t *testing.T) {
	tests := []struct {
		name, change string
		recipients   int
		approved     bool
	}{
		{"SMS izni", `UPDATE users SET sms_consent = false WHERE id = 1`, 3, false},
		{"son kanalın izni", `UPDATE users SET sms_consent = false WHERE id = 2`, 2, false},
		{"adres", `UPDATE users SET phone = '+900000000009' WHERE id = 1`, 3, false},
		{"metindeki isim", `UPDATE users SET first_name = 'Ayşe' WHERE id = 1`, 3, false},
		{"kitleye giren", `UPDATE users SET city = 'İstanbul' WHERE id = 4`, 4, false},
		{"kitlenin boşalması", `UPDATE users SET city = 'İzmir'`, 0, false},
		{"kitle dışındaki kişi", `UPDATE users SET first_name = 'Efe', sms_consent = false WHERE id = 4`, 3, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, _, base := setupIstanbul(t)
			version := decode[campaignResponse](t, post(pool, 1, request(base, newSMS, newEmail)), 201).Version.ID
			exec(t, pool, tt.change)
			rec := approveVersion(pool, 1, version)
			if tt.approved {
				decode[approvalResponse](t, rec, 200)
				return
			}
			e := wantError(t, rec, 409, "audience_changed")
			if e.Recipients == nil || *e.Recipients != tt.recipients || !strings.Contains(e.Message, fmt.Sprintf("bugün %d kişi", tt.recipients)) {
				t.Errorf("hata = %+v, beklenen %d kişi", e, tt.recipients)
			}
			wantUnapproved(t, pool, 1)
		})
	}
}

// Yeni bir alışveriş kişiyi kitleden çıkarır; yenilenen versiyon onaylanır.
func TestApproveAfterRefresh(t *testing.T) {
	pool, d := setup(t)
	id, version := create(t, pool, d)
	exec(t, pool, `INSERT INTO events VALUES (9, 1, 'purchase', now(), 100), (10, 2, 'cart_add', now(), NULL)`)
	if e := wantError(t, approveVersion(pool, id, version), 409, "audience_changed"); *e.Recipients != 1 {
		t.Errorf("%d kişi", *e.Recipients)
	}
	version = decode[campaignResponse](t, post(pool, id, request(version, newSMS, newEmail)), 201).Version.ID
	if a := decode[approvalResponse](t, approveVersion(pool, id, version), 200); a.Messages != 1 {
		t.Errorf("onay = %+v", a)
	}
}

// Metinde isim yoksa isim değişikliği, kapalı kanalda da izin değişikliği hiçbir mesajı değiştirmez.
func TestApproveIgnoresIrrelevantChange(t *testing.T) {
	pool, id, base := setupIstanbul(t)
	version := decode[campaignResponse](t, post(pool, id, request(base, `{"body": "%30"}`, "null")), 201).Version.ID
	exec(t, pool, `UPDATE users SET first_name = 'Başka', email_consent = false`)
	if a := decode[approvalResponse](t, approveVersion(pool, id, version), 200); a.Messages != 3 {
		t.Errorf("onay = %+v", a)
	}
}

// Önizlemedeki engeller doğrudan API'ye gelen onayı da durdurur.
func TestApproveRespectsBlockers(t *testing.T) {
	long := func(n int) string { return strings.Repeat("ş", n) }
	email := func(subject, body string) string {
		return fmt.Sprintf(`{"subject": %q, "body": %q}`, subject, body)
	}
	tests := []struct {
		name, sms, email string
		blocked          bool
	}{
		{"SMS 160", `{"body": "` + long(160) + `"}`, "null", false},
		{"SMS 161", `{"body": "` + long(161) + `"}`, "null", true},
		{"tek kişide 161", `{"body": "{{first_name}} ` + long(157) + `"}`, "null", true},
		{"konu 80", "null", email(long(80), "a"), false},
		{"konu 81", "null", email(long(81), "a"), true},
		{"gövde 10.000", "null", email("a", long(10_000)), false},
		{"gövde 10.001", "null", email("a", long(10_001)), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, id, base := setupIstanbul(t)
			exec(t, pool, `UPDATE users SET first_name = 'Al' WHERE first_name IN ('', 'Can')`) // en uzunu Ali
			c := decode[campaignResponse](t, post(pool, id, request(base, tt.sms, tt.email)), 201)
			rec := approveVersion(pool, id, c.Version.ID)
			if !tt.blocked {
				decode[approvalResponse](t, rec, 200)
				return
			}
			if e := wantError(t, rec, 422, "not_approvable"); len(e.Blockers) != 1 || !reflect.DeepEqual(e.Blockers, c.Preview.Blockers) {
				t.Errorf("engeller = %q, önizlemede %q", e.Blockers, c.Preview.Blockers)
			}
			wantUnapproved(t, pool, id)
		})
	}

	t.Run("kimse yok", func(t *testing.T) {
		pool, id, base := setupIstanbul(t)
		exec(t, pool, `UPDATE users SET email_consent = false`)
		c := decode[campaignResponse](t, post(pool, id, request(base, "null", newEmail)), 201)
		e := wantError(t, approveVersion(pool, id, c.Version.ID), 422, "not_approvable")
		if !reflect.DeepEqual(e.Blockers, []string{nobody}) {
			t.Errorf("engeller = %q", e.Blockers)
		}
		wantUnapproved(t, pool, id)
	})
}

func TestBadApproveRequests(t *testing.T) {
	pool, d := setup(t)
	id, version := create(t, pool, d)
	good := fmt.Sprintf(`{"version_id": %d}`, version)
	for _, tt := range []struct {
		name   string
		id     any
		body   string
		status int
		code   string
	}{
		{"boş", id, "", 400, "bad_request"},
		{"versiyon yok", id, `{}`, 400, "bad_request"},
		{"versiyon null", id, `{"version_id": null}`, 400, "bad_request"},
		{"bilinmeyen alan", id, `{"version_id": 1, "force": true}`, 400, "bad_request"},
		{"fazla veri", id, good + good, 400, "bad_request"},
		{"64 KB'tan büyük", id, good + strings.Repeat(" ", 64<<10), 413, "too_large"},
		{"olmayan versiyon", id, `{"version_id": 99}`, 409, "stale_version"},
		{"olmayan kampanya", 99, good, 404, "not_found"},
		{"sayı olmayan kampanya", "abc", good, 404, "not_found"},
	} {
		t.Run(tt.name, func(t *testing.T) { wantError(t, postApprove(pool, tt.id, tt.body), tt.status, tt.code) })
	}
	wantUnapproved(t, pool, id)
}

// 20 onay aynı anda kilitte bekler; mesajlar bir kez yazılır, hepsi aynı cevabı alır.
func TestConcurrentApprovalsWriteOnce(t *testing.T) {
	pool, id, version := setupIstanbul(t)
	config := pool.Config()
	config.MaxConns = 20
	many, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(many.Close)

	tx := hold(t, pool, id)
	results := make(chan *httptest.ResponseRecorder, 20)
	for range 20 {
		go func() { results <- approveVersion(many, id, version) }()
	}
	waitForLocks(t, pool, 20)
	var released time.Time
	if err := tx.QueryRow(t.Context(), `SELECT clock_timestamp()`).Scan(&released); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := <-results
	if a := decode[approvalResponse](t, first, 200); a.Messages != 5 || a.ApprovedAt.Before(released) {
		t.Errorf("onay = %+v, kilit %s anında açıldı", a, released)
	}
	for range 19 {
		if rec := <-results; rec.Code != 200 || rec.Body.String() != first.Body.String() {
			t.Errorf("cevap = %d %s", rec.Code, rec.Body)
		}
	}
	if n := len(queued(t, pool, id)); n != 5 {
		t.Errorf("%d mesaj", n)
	}
}

// Kilit sırayla verilir: önce gelen kazanır, diğeri 409 alır.
func TestApproveAndEditRace(t *testing.T) {
	for _, approveFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("önce onay %t", approveFirst), func(t *testing.T) {
			pool, id, version := setupIstanbul(t)
			approved, edited := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
			startApprove := func() { approved <- approveVersion(pool, id, version) }
			startEdit := func() { edited <- post(pool, id, request(version, newSMS, newEmail)) }
			first, second := startApprove, startEdit
			if !approveFirst {
				first, second = startEdit, startApprove
			}
			tx := hold(t, pool, id)
			go first()
			waitForLocks(t, pool, 1)
			go second()
			waitForLocks(t, pool, 2)
			if err := tx.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if approveFirst {
				decode[approvalResponse](t, <-approved, 200)
				wantError(t, <-edited, 409, "already_approved")
				if n := versions(t, pool); n != 1 {
					t.Errorf("%d versiyon", n)
				}
				return
			}
			decode[campaignResponse](t, <-edited, 201)
			wantError(t, <-approved, 409, "stale_version")
			wantUnapproved(t, pool, id)
		})
	}
}

// Son mesaj yazılırken hata olursa öncekiler de onay da geri alınır; onay sonra yeniden denenebilir.
func TestFailedApprovalLeavesNothing(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	pool, id, version := setupIstanbul(t)
	exec(t, pool, `ALTER TABLE messages ADD CONSTRAINT dur CHECK (destination <> 'can@example.com')`)
	rec := approveVersion(pool, id, version)
	wantError(t, rec, 500, "internal")
	wantUnapproved(t, pool, id)
	if got := logs.String(); !strings.Contains(got, `error="postgres 23514"`) {
		t.Errorf("log = %s", got)
	}
	for _, private := range []string{"Can", "can@", "+90", "Merhaba", "%30"} {
		if strings.Contains(logs.String()+rec.Body.String(), private) {
			t.Errorf("%q sızdı: %s %s", private, &logs, rec.Body)
		}
	}

	exec(t, pool, `ALTER TABLE messages DROP CONSTRAINT dur`)
	if a := decode[approvalResponse](t, approveVersion(pool, id, version), 200); a.Messages != 5 {
		t.Errorf("onay = %+v", a)
	}
}

// Mesajlar yazılırken kullanıcılar değişse bile yazılanlar özeti hesaplanan listenin kendisidir.
func TestApproveUsesOneAudience(t *testing.T) {
	pool, id, version := setupIstanbul(t)
	exec(t, pool, `CREATE FUNCTION rename() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN UPDATE users SET first_name = 'Yeni', email_consent = false; RETURN NEW; END $$;
		CREATE TRIGGER rename BEFORE UPDATE ON campaigns FOR EACH ROW EXECUTE FUNCTION rename();`)
	if a := decode[approvalResponse](t, approveVersion(pool, id, version), 200); a.Messages != 5 {
		t.Errorf("onay = %+v", a)
	}
	v, err := latest(t.Context(), pool, id)
	if err != nil || !bytes.Equal(digest(queued(t, pool, id)), v.hash) {
		t.Errorf("mesajlar özetlenen listeden değil, %v", err)
	}
}

func TestUnapprovedCampaignSaysNull(t *testing.T) {
	pool, d := setup(t)
	id, _ := create(t, pool, d)
	var c map[string]json.RawMessage
	if err := json.Unmarshal(get(pool, id).Body.Bytes(), &c); err != nil || string(c["approved"]) != "null" {
		t.Errorf("approved = %s, %v", c["approved"], err)
	}
}
