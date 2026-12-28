package campaign

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

func post(pool *pgxpool.Pool, id any, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/campaigns/{id}/versions", Edit(pool))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", fmt.Sprintf("/api/campaigns/%v/versions", id), strings.NewReader(body)))
	return rec
}

// request sms ve email için hazır JSON alır.
func request(base int64, sms, email string) string {
	return fmt.Sprintf(`{"base_version_id": %d, "sms": %s, "email": %s}`, base, sms, email)
}

const (
	newSMS   = `{"body": "Selam {{first_name}}, %30"}`
	newEmail = `{"subject": "Yeni konu %30", "body": "Yeni gövde %30"}`
)

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) (v T) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || rec.Code != status {
		t.Fatalf("durum = %d, beklenen %d, hata %v: %s", rec.Code, status, err, rec.Body)
	}
	return v
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) errorResponse {
	t.Helper()
	e := decode[errorResponse](t, rec, status)
	if e.Code != code || e.Message == "" {
		t.Errorf("hata = %+v, beklenen %s", e, code)
	}
	return e
}

func versions(t *testing.T, pool *pgxpool.Pool) (n int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM campaign_versions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

func TestEditCreatesVersion(t *testing.T) {
	pool, d := setup(t)
	id, first := create(t, pool, d)
	before, err := latest(t.Context(), pool, id)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, pool, `INSERT INTO events VALUES (9, 1, 'cart_add', now(), NULL), (10, 2, 'cart_add', now(), NULL)`)

	start := time.Now().Truncate(time.Microsecond)
	c := decode[campaignResponse](t, post(pool, id, request(first, newSMS, newEmail)), 201)
	v := c.Version
	if c.ID != id || v.No != 2 || v.ID == first || v.SMS.Body != "Selam {{first_name}}, %30" || v.Email.Subject != "Yeni konu %30" || v.Email.Body != "Yeni gövde %30" {
		t.Errorf("versiyon = %+v", c)
	}
	if v.AsOf.Before(start) || v.AsOf.After(time.Now()) {
		t.Errorf("as_of yenilenmedi: %s", v.AsOf)
	}
	if got := getCampaign(t, pool, id); !reflect.DeepEqual(got, c) {
		t.Errorf("GET = %+v\nPOST  %+v", got, c)
	}
	// Brief, kural ve segment uyarıları istekte yoktur, önceki versiyondan gelir.
	after, err := latest(t.Context(), pool, id)
	if err != nil || after.brief != before.brief || !reflect.DeepEqual(after.rule, before.rule) || !slices.Equal(after.segmentWarnings, before.segmentWarnings) {
		t.Errorf("taşınan alanlar değişti: %+v, %v", after, err)
	}
	// Eski satır değişmez.
	var old string
	if err := pool.QueryRow(t.Context(), `SELECT sms_body FROM campaign_versions WHERE id = $1`, first).Scan(&old); err != nil || old != d.SMS {
		t.Errorf("eski metin = %q, %v", old, err)
	}
}

// Aynı metin ve kanallar yeni versiyon olur; kitle değiştiği için kapanan onay yeniden açılır.
func TestRefreshMakesCampaignApprovableAgain(t *testing.T) {
	pool, d := setup(t)
	exec(t, pool, `INSERT INTO events VALUES (9, 1, 'cart_add', now(), NULL), (10, 2, 'cart_add', now(), NULL)`)
	id, first := create(t, pool, d)
	exec(t, pool, `UPDATE users SET sms_consent = false WHERE id = 1`)
	if p := getCampaign(t, pool, id).Preview; p.Current || p.Approvable {
		t.Fatalf("değişiklik görülmedi: %+v", p)
	}
	same := func(base int64) string {
		email, _ := json.Marshal(emailEdit{&d.EmailSubject, &d.EmailBody})
		sms, _ := json.Marshal(smsEdit{&d.SMS})
		return request(base, string(sms), string(email))
	}
	c := decode[campaignResponse](t, post(pool, id, same(first)), 201)
	if !c.Preview.Current || !c.Preview.Approvable || c.Version.No != 2 || c.Version.SMS.Body != d.SMS || c.Preview.SMS.Recipients != 1 {
		t.Errorf("yenileme = %+v %+v", c.Version, c.Preview)
	}
	if again := decode[campaignResponse](t, post(pool, id, same(c.Version.ID)), 201); again.Version.No != 3 || !again.Version.AsOf.After(c.Version.AsOf) {
		t.Errorf("ikinci yenileme = %+v", again.Version)
	}
}

func TestClosedChannelKeepsText(t *testing.T) {
	pool, d := setup(t)
	d.Rule = istanbul
	id, base := create(t, pool, d)

	c := decode[campaignResponse](t, post(pool, id, request(base, newSMS, "null")), 201)
	if e := c.Version.Email; e.Enabled || e.Subject != d.EmailSubject || e.Body != d.EmailBody || c.Preview.Email != nil {
		t.Errorf("email = %+v, önizleme %+v", e, c.Preview.Email)
	}
	if c.Preview.Messages != 3 || c.Version.Recipients != 3 {
		t.Errorf("yalnızca SMS: %+v", c.Preview)
	}
	base = c.Version.ID
	closed := c.Preview.Limits // email kapalıyken de dolu

	// Yeniden açılırken metin denetlenir, geçersizse versiyon oluşmaz.
	e := wantError(t, post(pool, id, request(base, "null", `{"subject": "a\nb", "body": "{{ad}}"}`)), 422, "invalid_content")
	if len(e.Fields) != 2 {
		t.Errorf("alanlar = %v", e.Fields)
	}
	if n := versions(t, pool); n != 2 {
		t.Errorf("%d versiyon", n)
	}
	c = decode[campaignResponse](t, post(pool, id, request(base, "null", newEmail)), 201)
	if c.Version.SMS.Enabled || c.Version.SMS.Body != "Selam {{first_name}}, %30" || !c.Version.Email.Enabled || c.Preview.SMS != nil || c.Preview.Messages != 2 {
		t.Errorf("yalnızca email = %+v %+v", c.Version, c.Preview)
	}

	// Kapalıyken hesaplanan sayaç, kanal açılınca önizlemenin bulduğu sayıdır.
	want := counted(d.EmailBody, closed.EmailBody)
	reopened, _ := json.Marshal(emailEdit{&d.EmailSubject, &d.EmailBody})
	c = decode[campaignResponse](t, post(pool, id, request(c.Version.ID, "null", string(reopened))), 201)
	if c.Preview.Email.Body.MaxLength != want || c.Preview.Limits != closed {
		t.Errorf("kapalıyken %d, açılınca %d; limits %+v, %+v", want, c.Preview.Email.Body.MaxLength, closed, c.Preview.Limits)
	}
}

func TestInvalidContentNamesFields(t *testing.T) {
	pool, d := setup(t)
	id, base := create(t, pool, d)
	tests := []struct {
		name, sms, email string
		want             map[string]string // alan ve mesajdan bir parça
	}{
		{"boş SMS", `{"body": " "}`, newEmail, map[string]string{"sms.body": "boş olamaz"}},
		{"bilinmeyen değişken", `{"body": "{{ad}}"}`, "null", map[string]string{"sms.body": "bilinmeyen alan: {{ad}}"}},
		{"konuda satır sonu", newSMS, `{"subject": "a\nb", "body": "g"}`, map[string]string{"email.subject": "satır sonu"}},
		{"gövdede NUL", newSMS, `{"subject": "k", "body": "a\u0000"}`, map[string]string{"email.body": "kontrol karakteri"}},
		{"üçü birden", `{"body": "{{first_name}}'e"}`, `{"subject": "", "body": "{"}`,
			map[string]string{"sms.body": "ek getirilemez", "email.subject": "boş olamaz", "email.body": "süslü parantez"}},
		{"iki kanal da kapalı", "null", "null", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := wantError(t, post(pool, id, request(base, tt.sms, tt.email)), 422, "invalid_content")
			if !slices.Equal(slices.Sorted(maps.Keys(e.Fields)), slices.Sorted(maps.Keys(tt.want))) {
				t.Errorf("alanlar = %v", e.Fields)
			}
			for field, want := range tt.want {
				if !strings.Contains(e.Fields[field], want) {
					t.Errorf("%s = %q, beklenen %q", field, e.Fields[field], want)
				}
			}
		})
	}
	if n := versions(t, pool); n != 1 {
		t.Errorf("%d versiyon", n)
	}
}

func TestOverLimitIsSavedButBlocked(t *testing.T) {
	pool, d := setup(t)
	d.Rule = istanbul
	id, base := create(t, pool, d)
	long := func(n int) string { return strings.Repeat("ş", n) }
	c := decode[campaignResponse](t, post(pool, id, request(base, `{"body": "`+long(161)+`"}`,
		`{"subject": "`+long(81)+`", "body": "`+long(10_001)+`"}`)), 201)
	if c.Preview.Approvable || len(c.Preview.Blockers) != 3 || c.Version.SMS.Body != long(161) {
		t.Errorf("engeller = %q", c.Preview.Blockers)
	}
	c = decode[campaignResponse](t, post(pool, id, request(c.Version.ID, newSMS, newEmail)), 201)
	if !c.Preview.Approvable {
		t.Errorf("kısaltılan metin engelli: %q", c.Preview.Blockers)
	}
}

// Brief'te yalnızca %30 var.
func TestAddedRateAndLinkOnlyWarn(t *testing.T) {
	pool, d := setup(t)
	d.Rule, d.SegmentWarnings = istanbul, []string{}
	id, base := create(t, pool, d)
	c := decode[campaignResponse](t, post(pool, id, request(base, `{"body": "%30 ve %50, ornek.com/yaz"}`,
		`{"subject": "%40", "body": "bit.ly/Ab"}`)), 201)
	want := []string{
		"Brief'te olmayan %50 oranı SMS metninde var.", "Brief'te olmayan bağlantı SMS metninde var: ornek.com/yaz",
		"Brief'teki %30 oranı email'de yok.", "Brief'te olmayan %40 oranı email'de var.", "Brief'te olmayan bağlantı email'de var: bit.ly/Ab",
	}
	if !c.Preview.Approvable || !slices.Equal(c.Preview.Warnings, want) {
		t.Errorf("onaylanabilir = %t, uyarılar = %q", c.Preview.Approvable, c.Preview.Warnings)
	}
	// Kapalı kanalın metni uyarı üretmez.
	c = decode[campaignResponse](t, post(pool, id, request(c.Version.ID, newSMS, "null")), 201)
	if len(c.Preview.Warnings) != 0 {
		t.Errorf("uyarılar = %q", c.Preview.Warnings)
	}
}

// Kitle tutarını pazarlamacı yazarsa yalnızca uyarılır; kayıt ve onay sürer.
func TestSpendLimitOnlyWarns(t *testing.T) {
	pool, d := setup(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO events (id, user_id, type, amount_kurus, occurred_at)
		VALUES (5, 1, 'purchase', 500000, '2026-12-01 00:00+00')`); err != nil {
		t.Fatal(err)
	}
	limit := 4000
	d.Rule, d.SegmentWarnings = &segment.Rule{TotalSpend: &segment.TotalSpend{MinTL: &limit}}, []string{}
	d.Brief, d.SMS = "Toplam 4.000 TL ve üzeri harcayanlara %30 indirim", "4.000 TL ve üzerine %30"
	var err error
	if d.Recipients, err = segment.Audience(t.Context(), pool, d.Rule, asOf); err != nil {
		t.Fatal(err)
	}
	id, base := create(t, pool, d)
	warning := func(where string) string {
		return "4.000 TL brief'te kitle koşulu, ama " + where + " geçiyor. Teklifin koşulu gibi okunabilir, onaylamadan önce kontrol edin."
	}
	if p := getCampaign(t, pool, id).Preview; !p.Approvable || !slices.Equal(p.Warnings, []string{warning("SMS metninde")}) {
		t.Errorf("önizleme: onaylanabilir = %t, uyarılar = %q", p.Approvable, p.Warnings)
	}
	c := decode[campaignResponse](t, post(pool, id, request(base, newSMS, `{"subject": "₺4.000 üzeri", "body": "%30"}`)), 201)
	if !c.Preview.Approvable || !slices.Equal(c.Preview.Warnings, []string{warning("email'de")}) {
		t.Errorf("düzenleme: onaylanabilir = %t, uyarılar = %q", c.Preview.Approvable, c.Preview.Warnings)
	}
	if rec := approveVersion(pool, id, c.Version.ID); rec.Code != 200 {
		t.Errorf("onay = %d: %s", rec.Code, rec.Body)
	}
}

// Sepet ne kitlede ne brief'te varsa metindeki sepet için uyarılır; kayıt ve onay sürer.
func TestCartOnlyWarns(t *testing.T) {
	pool, d := setup(t)
	d.Rule, d.SegmentWarnings = &segment.Rule{}, []string{}
	d.Brief, d.SMS = "Herkese %30 indirim", "Sepetinizde %30"
	var err error
	if d.Recipients, err = segment.Audience(t.Context(), pool, d.Rule, asOf); err != nil {
		t.Fatal(err)
	}
	id, base := create(t, pool, d)
	warning := func(where string) string {
		return "Kitle ve brief sepetten söz etmiyor, ama " + where + " \"sepet\" geçiyor. Müşterinin sepetinde ürün olmayabilir, onaylamadan önce kontrol edin."
	}
	if p := getCampaign(t, pool, id).Preview; !p.Approvable || !slices.Equal(p.Warnings, []string{warning("SMS metninde")}) {
		t.Errorf("önizleme: onaylanabilir = %t, uyarılar = %q", p.Approvable, p.Warnings)
	}
	// Düzeltilen metnin uyarısı kalkar, sonradan yazılanınki gelir.
	c := decode[campaignResponse](t, post(pool, id, request(base, newSMS, newEmail)), 201)
	if slices.ContainsFunc(c.Preview.Warnings, func(w string) bool { return strings.Contains(w, "sepet") }) {
		t.Errorf("düzeltilen metin: uyarılar = %q", c.Preview.Warnings)
	}
	c = decode[campaignResponse](t, post(pool, id, request(c.Version.ID, newSMS, `{"subject": "SEPETİNİZDE %30", "body": "%30"}`)), 201)
	if !c.Preview.Approvable || !slices.Equal(c.Preview.Warnings, []string{warning("email'de")}) {
		t.Errorf("düzenleme: onaylanabilir = %t, uyarılar = %q", c.Preview.Approvable, c.Preview.Warnings)
	}
	if rec := approveVersion(pool, id, c.Version.ID); rec.Code != 200 {
		t.Errorf("onay = %d: %s", rec.Code, rec.Body)
	}
}

func TestBadEditRequests(t *testing.T) {
	pool, d := setup(t)
	id, base := create(t, pool, d)
	good := request(base, newSMS, newEmail)
	tests := []struct {
		name, body string
		status     int
		code       string
	}{
		{"JSON değil", "x", 400, "bad_request"},
		{"boş", "", 400, "bad_request"},
		{"null", "null", 400, "bad_request"},
		{"fazla veri", good + "{}", 400, "bad_request"},
		{"UTF-8 değil", strings.Replace(good, "Selam", "\xdd", 1), 400, "bad_request"},
		{"segment gönderilmiş", strings.Replace(good, "{", `{"segment": {}, `, 1), 400, "bad_request"},
		{"brief gönderilmiş", strings.Replace(good, "{", `{"brief": "x", `, 1), 400, "bad_request"},
		{"uyarı gönderilmiş", strings.Replace(good, "{", `{"segment_warnings": [], `, 1), 400, "bad_request"},
		{"sms içinde bilinmeyen alan", request(base, `{"body": "a", "enabled": true}`, newEmail), 400, "bad_request"},
		{"email içinde bilinmeyen alan", request(base, newSMS, `{"subject": "a", "body": "b", "html": "c"}`), 400, "bad_request"},
		{"base_version_id yok", `{"sms": null, "email": ` + newEmail + `}`, 400, "bad_request"},
		{"base_version_id null", strings.Replace(good, fmt.Sprint(base), "null", 1), 400, "bad_request"},
		{"sms unutulmuş", fmt.Sprintf(`{"base_version_id": %d, "email": %s}`, base, newEmail), 400, "bad_request"},
		{"email unutulmuş", fmt.Sprintf(`{"base_version_id": %d, "sms": %s}`, base, newSMS), 400, "bad_request"},
		{"sms gövdesiz", request(base, `{}`, newEmail), 400, "bad_request"},
		{"konusuz email", request(base, newSMS, `{"body": "a"}`), 400, "bad_request"},
		{"sms metin", request(base, `"a"`, newEmail), 400, "bad_request"},
		{"64 KB'tan büyük", good + strings.Repeat(" ", 64<<10), 413, "too_large"},
		{"olmayan versiyon", request(base+1, newSMS, newEmail), 409, "stale_version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { wantError(t, post(pool, id, tt.body), tt.status, tt.code) })
	}
	for _, missing := range []string{"99", "abc"} {
		wantError(t, post(pool, missing, good), 404, "not_found")
	}
	if n := versions(t, pool); n != 1 {
		t.Errorf("%d versiyon", n)
	}
}

// waitForLocks bu veritabanında n bağlantının satır kilidi beklemesini bekler.
func waitForLocks(t *testing.T, pool *pgxpool.Pool, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for waiting := 0; waiting != n; time.Sleep(5 * time.Millisecond) {
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d bağlantı kilit bekliyor, beklenen %d", waiting, n)
		}
	}
}

// hold kampanya satırını tutar; iki istek aynı anda kilitte beklesin diye.
func hold(t *testing.T, pool *pgxpool.Pool, id int64) pgx.Tx {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback(t.Context()) })
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM campaigns WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestConcurrentEditsSaveOnlyOne(t *testing.T) {
	pool, d := setup(t)
	id, base := create(t, pool, d)
	tx := hold(t, pool, id)
	results := make(chan *httptest.ResponseRecorder, 2)
	for _, sms := range []string{`{"body": "birinci"}`, `{"body": "ikinci"}`} {
		go func() { results <- post(pool, id, request(base, sms, newEmail)) }()
	}
	waitForLocks(t, pool, 2)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	won, lost := <-results, <-results
	if won.Code != 201 {
		won, lost = lost, won
	}
	c := decode[campaignResponse](t, won, 201)
	wantError(t, lost, 409, "stale_version")
	if got := getCampaign(t, pool, id); got.Version.SMS.Body != c.Version.SMS.Body || versions(t, pool) != 2 {
		t.Errorf("son versiyon = %+v, %d versiyon", got.Version, versions(t, pool))
	}
}

const approveSQL = `UPDATE campaigns SET approved_version_id = $1, approved_at = now() WHERE id = $2`

func TestApprovedCampaignCannotBeEdited(t *testing.T) {
	pool, d := setup(t)
	id, base := create(t, pool, d)
	other, otherBase := create(t, pool, d)
	if _, err := pool.Exec(t.Context(), approveSQL, base, id); err != nil {
		t.Fatal(err)
	}
	wantError(t, post(pool, id, request(base, newSMS, newEmail)), 409, "already_approved")

	// Düzenleme kilitte beklerken onaylanırsa da reddedilir.
	tx := hold(t, pool, other)
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- post(pool, other, request(otherBase, newSMS, newEmail)) }()
	waitForLocks(t, pool, 1)
	if _, err := tx.Exec(t.Context(), approveSQL, otherBase, other); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	wantError(t, <-result, 409, "already_approved")
	if n := versions(t, pool); n != 2 {
		t.Errorf("%d versiyon", n)
	}
}

// Versiyon yazıldığı anda kullanıcılar değişse bile sayı, özet ve önizleme aynı listeyi anlatır.
func TestEditUsesOneAudience(t *testing.T) {
	pool, d := setup(t)
	d.Rule = istanbul
	id, base := create(t, pool, d)
	exec(t, pool, `CREATE FUNCTION revoke() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN UPDATE users SET sms_consent = false, email_consent = false WHERE id = 1; RETURN NEW; END $$;
		CREATE TRIGGER revoke BEFORE INSERT ON campaign_versions FOR EACH ROW EXECUTE FUNCTION revoke();`)
	c := decode[campaignResponse](t, post(pool, id, request(base, newSMS, newEmail)), 201)
	if c.Version.Recipients != 3 || c.Preview.Recipients != 3 || !c.Preview.Current || c.Preview.Examples[0].Body != "Selam Ali, %30" {
		t.Errorf("kayıt %d kişi, önizleme %+v", c.Version.Recipients, c.Preview)
	}
	if p := getCampaign(t, pool, id).Preview; p.Current || p.Recipients != 2 {
		t.Errorf("sonraki okuma = %+v", p)
	}
}

func TestEditDoesNotLogText(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	pool, d := setup(t)
	id, base := create(t, pool, d)
	secret := request(base, `{"body": "gizli {{first_name}}"}`, `{"subject": "gizli", "body": "gizli"}`)
	post(pool, id, strings.ReplaceAll(secret, "first_name", "gizli"))
	exec(t, pool, `ALTER TABLE campaign_versions ADD CONSTRAINT dur CHECK (sms_body NOT LIKE 'gizli%')`)
	rec := post(pool, id, secret)
	wantError(t, rec, 500, "internal")
	if strings.Contains(rec.Body.String(), "gizli") {
		t.Errorf("cevap = %s", rec.Body)
	}
	if got := logs.String(); !strings.Contains(got, `error="postgres 23514"`) || strings.Contains(got, "gizli") || strings.Contains(got, "Ali") {
		t.Errorf("log = %s", got)
	}
	if n := versions(t, pool); n != 1 {
		t.Errorf("%d versiyon", n)
	}
}
