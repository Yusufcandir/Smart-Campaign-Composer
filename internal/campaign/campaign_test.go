package campaign

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

var (
	asOf = time.Date(2026, 12, 25, 11, 0, 0, 123456000, time.UTC)
	days = 30
	// Son 30 günde sepete ekleyip alışveriş yapmayan İstanbullular.
	rule = &segment.Rule{Cities: istanbul.Cities, Cart: &segment.Cart{Added: true, Days: &days}, Purchase: &segment.Purchase{Days: &days}}
)

// Kitlede yalnızca 1 ve 2 var. 3'ün sepeti 1 mikrosaniyeyle dışarıda, 4 başka şehirde.
const users = `
INSERT INTO users VALUES (1, 'Ali', 'ali@example.com', '+900000000001', 'İstanbul', true, true),
                         (2, '', 'bos@example.com', '+900000000002', 'İstanbul', true, false),
                         (3, 'Can', 'can@example.com', '+900000000003', 'İstanbul', true, true),
                         (4, 'Ece', 'ece@example.com', '+900000000004', 'İzmir', true, true);
INSERT INTO events (id, user_id, type, occurred_at) VALUES
    (1, 1, 'cart_add', '2026-11-25 11:00:00.123456+00'), (2, 2, 'cart_add', '2026-12-20 00:00+00'),
    (3, 3, 'cart_add', '2026-11-25 11:00:00.123455+00'), (4, 4, 'cart_add', '2026-12-20 00:00+00');`

func setup(t *testing.T) (*pgxpool.Pool, Draft) {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := pool.Exec(t.Context(), users); err != nil {
		t.Fatal(err)
	}
	recipients, err := segment.Audience(t.Context(), pool, rule, asOf)
	if err != nil {
		t.Fatal(err)
	}
	return pool, Draft{Brief: "İstanbul'a %30 indirim", Rule: rule, SegmentWarnings: []string{`"kadın" kullanılmadı`, "ikinci, uyarı"},
		AsOf: asOf, Recipients: recipients, SMS: "Merhaba {{first_name}}, %30", EmailSubject: "%30 indirim", EmailBody: "Merhaba {{first_name}},\n\n%30"}
}

func create(t *testing.T, pool *pgxpool.Pool, d Draft) (campaignID, versionID int64) {
	t.Helper()
	campaignID, versionID, err := Create(t.Context(), pool, d)
	if err != nil {
		t.Fatal(err)
	}
	return campaignID, versionID
}

func get(pool *pgxpool.Pool, id any) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/campaigns/{id}", Get(pool))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", fmt.Sprintf("/api/campaigns/%v", id), nil))
	return rec
}

func getCampaign(t *testing.T, pool *pgxpool.Pool, id int64) campaignResponse {
	t.Helper()
	rec := get(pool, id)
	var c campaignResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil || rec.Code != 200 {
		t.Fatalf("durum = %d, hata = %v: %s", rec.Code, err, rec.Body)
	}
	return c
}

func TestSavedCampaignCanBeRead(t *testing.T) {
	pool, d := setup(t)
	create(t, pool, d) // kimlikler karışmasın diye ikinci kampanya okunur
	d.Brief = "ikinci %30"
	campaignID, versionID := create(t, pool, d)
	if campaignID != 2 || versionID != 2 {
		t.Fatalf("kampanya = %d, versiyon = %d", campaignID, versionID)
	}

	c := getCampaign(t, pool, campaignID)
	want := versionResponse{versionID, 1, rule.Describe(), asOf, 2, smsResponse{true, d.SMS}, emailResponse{true, d.EmailSubject, d.EmailBody}}
	if c.ID != campaignID || c.Brief != d.Brief || !reflect.DeepEqual(c.Version, want) {
		t.Errorf("kampanya = %+v", c)
	}
	p := c.Preview
	if !p.Current || !p.Approvable || p.Recipients != 2 || p.Messages != 3 || p.SMS.Recipients != 2 || p.Email.Recipients != 1 || p.SMS.Fallback != 1 {
		t.Errorf("önizleme = %+v", p)
	}
	if !reflect.DeepEqual(p.Warnings, d.SegmentWarnings) {
		t.Errorf("uyarılar = %q", p.Warnings)
	}
}

func matches(t *testing.T, file, got string) {
	t.Helper()
	want, err := os.ReadFile("../../web/src/testdata/" + file)
	if err != nil || got != string(want) {
		t.Errorf("web/src/testdata/%s güncel değil (%v):\n%s", file, err, got)
	}
}

// Sayfanın testleri kampanyayı bu dosyalardan okur; cevap değişirse dosyalar da güncellenmelidir.
func TestPageReadsRealCampaign(t *testing.T) {
	pool, d := setup(t)
	compare := func(file string, id int64) {
		t.Helper()
		matches(t, file, get(pool, id).Body.String())
	}
	id, version := create(t, pool, d)
	compare("campaign.json", id)

	if rec := approveVersion(pool, id, version); rec.Code != 200 {
		t.Fatalf("onay: %d %s", rec.Code, rec.Body)
	}
	exec(t, pool, `UPDATE campaigns SET approved_at = '2026-12-25 12:08:22.797241+00'`)
	compare("campaign-approved.json", id)

	// Kitle kayıttan sonra değişir, SMS sınırı aşar, email kapalıdır.
	d.Rule, d.SMS = &segment.Rule{}, strings.Repeat("ş", 161)
	id, _ = create(t, pool, d)
	exec(t, pool, `UPDATE campaign_versions SET email_enabled = false WHERE campaign_id = 2`)
	compare("campaign-blocked.json", id)

	// Düzenleme cevapları: sayacın karşılaştırılacağı üç metin ve sayfanın ayırdığı hatalar.
	d.Rule = istanbul
	id, version = create(t, pool, d)
	var answers strings.Builder
	edit := func(sms, email string) {
		rec := post(pool, id, request(version, sms, email))
		answers.WriteString(regexp.MustCompile(`"as_of":"[^"]*"`).ReplaceAllString(rec.Body.String(), `"as_of":"2026-12-25T11:00:00Z"`))
		if rec.Code == http.StatusCreated {
			version = getCampaign(t, pool, id).Version.ID
		}
	}
	edit(`{"body": "İsim geçmeyen metin"}`, `{"subject": "Konu", "body": "Gövde"}`)
	edit(`{"body": "{{first_name}}, merhaba {{first_name}}!"}`, `{"subject": "{{first_name}} için", "body": "{{first_name}}\n{{first_name}}"}`)
	edit(`{"body": "Merhaba {{first_name}} 😀👍"}`, `{"subject": "🎉 Konu", "body": "Gövde 😀"}`)
	edit(`{"body": "{{ad}}"}`, `{"subject": " ", "body": "Gövde"}`)
	version--
	edit(newSMS, newEmail)
	version++
	approveVersion(pool, id, version)
	edit(newSMS, newEmail)
	matches(t, "edits.jsonl", answers.String())

	// Onay cevapları, sayfanın ayırdığı sırayla: eski versiyon, değişen kitle, engel, başarı, başka versiyon.
	id, version = create(t, pool, d)
	answers.Reset()
	save := func(sms string) {
		version = decode[campaignResponse](t, post(pool, id, request(version, sms, newEmail)), 201).Version.ID
	}
	approve := func(version int64) {
		answers.WriteString(regexp.MustCompile(`"approved_at":"[^"]*"`).ReplaceAllString(approveVersion(pool, id, version).Body.String(),
			`"approved_at":"2026-12-25T12:08:22.797241Z"`))
	}
	save(newSMS)
	approve(version - 1)
	exec(t, pool, `UPDATE users SET city = 'İstanbul' WHERE id = 4`)
	approve(version)
	save(`{"body": "` + strings.Repeat("ş", 161) + `"}`)
	approve(version)
	save(newSMS)
	approve(version)
	approve(version - 1)
	matches(t, "approvals.jsonl", answers.String())
}

// Kural da saklanır; yanlış okunsaydı önizleme başka bir kitleyi sayardı.
func TestRuleSurvivesStorage(t *testing.T) {
	pool, d := setup(t)
	low, high := 100, 2000
	for _, r := range []*segment.Rule{
		{}, rule,
		{Cities: &segment.Cities{Mode: "exclude", Names: []string{"İzmir", "Şanlıurfa"}}, Cart: &segment.Cart{}, Purchase: &segment.Purchase{Made: true}},
		{TotalSpend: &segment.TotalSpend{MinTL: &low}}, {TotalSpend: &segment.TotalSpend{MinTL: &low, MaxTL: &high}},
	} {
		d.Rule = r
		id, _ := create(t, pool, d)
		v, err := latest(t.Context(), pool, id)
		if err != nil || !reflect.DeepEqual(v.rule, r) {
			t.Errorf("kural = %+v, hata %v; beklenen %+v", v.rule, err, r)
		}
	}
}

func TestPreviewDetectsChanges(t *testing.T) {
	tests := []struct {
		name, sql  string
		current    bool
		recipients int
	}{
		{"değişiklik yok", `SELECT 1`, true, 2},
		{"SMS izni geri çekildi", `UPDATE users SET sms_consent = false WHERE id = 1`, false, 2},
		{"son izin geri çekildi", `UPDATE users SET sms_consent = false WHERE id = 2`, false, 1},
		{"yeni izin verildi", `UPDATE users SET email_consent = true WHERE id = 2`, false, 2},
		{"telefon değişti", `UPDATE users SET phone = '+900000000009' WHERE id = 1`, false, 2},
		{"email değişti", `UPDATE users SET email = 'yeni@example.com' WHERE id = 1`, false, 2},
		{"izinsiz email değişti", `UPDATE users SET email = 'yeni@example.com' WHERE id = 2`, true, 2},
		{"isim değişti", `UPDATE users SET first_name = 'Alp' WHERE id = 1`, false, 2},
		{"alışveriş yaptı", `INSERT INTO events VALUES (9, 1, 'purchase', now(), 100)`, false, 1},
		{"kitleye biri girdi", `INSERT INTO events VALUES (9, 3, 'cart_add', now(), NULL)`, false, 3},
		{"aynı sayıda başka kişi", `UPDATE users SET city = 'İzmir' WHERE id = 1; INSERT INTO events VALUES (9, 3, 'cart_add', now(), NULL)`, false, 2},
		{"kimse kalmadı", `UPDATE users SET city = 'İzmir'`, false, 0},
		{"kitle dışındaki kişi değişti", `UPDATE users SET first_name = 'Eda' WHERE id = 4`, true, 2},
	}
	pool, d := setup(t)
	id, _ := create(t, pool, d)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := pool.Exec(t.Context(), tt.sql); err != nil {
				t.Fatal(err)
			}
			c := getCampaign(t, pool, id)
			if _, err := pool.Exec(t.Context(), `TRUNCATE users CASCADE;`+users); err != nil {
				t.Fatal(err)
			}
			p := c.Preview
			if p.Current != tt.current || p.Approvable != tt.current || p.Recipients != tt.recipients || c.Version.Recipients != 2 {
				t.Errorf("güncel = %t, onaylanabilir = %t, bugün %d, kayıtta %d kişi", p.Current, p.Approvable, p.Recipients, c.Version.Recipients)
			}
			if told := strings.Contains(strings.Join(p.Blockers, " "), "bugünkü kitleye aittir, bu versiyon onaylanamaz"); told == tt.current {
				t.Errorf("engeller = %q", p.Blockers)
			}
		})
	}
}

// Versiyon yazılamazsa yarım bir kampanya kalmamalı.
func TestCreateIsAtomic(t *testing.T) {
	pool, d := setup(t)
	d.EmailBody = "NUL \x00"
	if _, _, err := Create(t.Context(), pool, d); err == nil {
		t.Fatal("NUL içeren metin kaydedildi")
	}
	d.EmailBody, d.SegmentWarnings = "a", nil // yalnızca ikinci tablonun kısıtını bozar
	if _, _, err := Create(t.Context(), pool, d); err == nil {
		t.Fatal("kısıta uymayan versiyon kaydedildi")
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM campaigns`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d kampanya kaldı, hata %v", n, err)
	}
}

func TestNotFound(t *testing.T) {
	pool := dbtest.New(t)
	for _, id := range []string{"1", "0", "-1", "abc", "99999999999999999999"} {
		rec := get(pool, id)
		var e errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || rec.Code != 404 || e.Code != "not_found" || e.Message == "" {
			t.Errorf("%s: durum = %d, gövde = %s", id, rec.Code, rec.Body)
		}
	}
}

// Hata yanıtı ve log ayrıntı içermez.
func TestErrorsHideData(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	pool, d := setup(t)
	id, _ := create(t, pool, d)
	if _, err := pool.Exec(t.Context(), `ALTER TABLE users RENAME COLUMN first_name TO gizli`); err != nil {
		t.Fatal(err)
	}
	rec := get(pool, id)
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), `"code":"internal"`) || strings.Contains(rec.Body.String(), "first_name") {
		t.Errorf("durum = %d, gövde = %s", rec.Code, rec.Body)
	}
	if got := logs.String(); !strings.Contains(got, `error="postgres 42703"`) || strings.Contains(got, "first_name") {
		t.Errorf("log = %s", got)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Create(ctx, pool, d); ErrorKind(err) != "canceled" {
		t.Errorf("tür = %q", ErrorKind(err))
	}
}
