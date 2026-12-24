package segment

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/seed"
)

var asOf = time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)

func seeded(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if err := seed.Run(context.Background(), pool, asOf); err != nil {
		t.Fatal(err)
	}
	return pool
}

func audience(t *testing.T, pool *pgxpool.Pool, rule *Rule) []Recipient {
	t.Helper()
	recipients, err := Audience(context.Background(), pool, rule, asOf)
	if err != nil {
		t.Fatal(err)
	}
	return recipients
}

func ids(recipients []Recipient) map[int64]bool {
	set := map[int64]bool{}
	for _, r := range recipients {
		set[r.UserID] = true
	}
	return set
}

// Seed testi aynı 456 kişiyi kendi yazdığı sorguyla sayar.
func TestExampleBriefSelects456People(t *testing.T) {
	pool := seeded(t)
	recipients := audience(t, pool, mustParse(t, exampleBrief))
	if len(recipients) != 456 {
		t.Errorf("kitle = %d kişi, beklenen 456", len(recipients))
	}
	got := ids(recipients)
	for id, want := range map[int64]bool{
		1:  true,  // boş isim
		10: false, // izni yok
		11: false, // SMS izni var, telefonu yok
		13: false, // sepetten sonra alışveriş
		14: false, // 25 gün önce alışveriş, dün sepet
		15: true,  // alışveriş 31 gün önce
		16: true,  // sepet 29 gün önce
		17: false, // sepet 31 gün önce
		18: false, // hareketi yok
		19: false, // İzmir
	} {
		if got[id] != want {
			t.Errorf("kullanıcı %d kitlede = %v, beklenen %v", id, got[id], want)
		}
	}
	for _, r := range recipients {
		if r.UserID == 8 && (r.Phone == nil || r.Email != nil) { // yalnızca SMS izni var
			t.Errorf("izinsiz kanalın adresi döndü: %+v", r)
		}
	}
}

func TestIncludeAndExcludeCoverEveryone(t *testing.T) {
	pool := seeded(t)
	all := audience(t, pool, &Rule{})
	in := audience(t, pool, mustParse(t, output("cities", `{"mode": "include", "names": ["istanbul"]}`)))
	out := audience(t, pool, mustParse(t, output("cities", `{"mode": "exclude", "names": ["istanbul"]}`)))
	if len(in) == 0 || len(out) == 0 || len(in)+len(out) != len(all) {
		t.Errorf("dahil %d + hariç %d, şehir koşulu olmayan %d", len(in), len(out), len(all))
	}
	for id := range ids(in) {
		if ids(out)[id] {
			t.Fatalf("kullanıcı %d iki kitlede de var", id)
		}
	}
}

func TestNeverPurchasedIsNotSameAsNotRecently(t *testing.T) {
	pool := seeded(t)
	never := ids(audience(t, pool, mustParse(t, output("purchase", `{"made": false, "days": null}`))))
	recent := ids(audience(t, pool, mustParse(t, output("purchase", `{"made": false, "days": 30}`))))
	if never[15] || !recent[15] { // alışverişi 31 gün önce
		t.Errorf("31 gün önce alışveriş yapan: hiç = %v, son 30 gün = %v; beklenen false ve true", never[15], recent[15])
	}
	if len(never) >= len(recent) {
		t.Errorf("hiç almayan %d, son 30 günde almayan %d; ilki daha küçük olmalı", len(never), len(recent))
	}
}

// Hiç alışveriş yapmayan 1.372 kişi "en fazla 500 TL" kitlesine girmemeli.
func TestSpendRequiresAPurchase(t *testing.T) {
	pool := seeded(t)
	low := audience(t, pool, mustParse(t, output("total_spend", `{"min_tl": null, "max_tl": 500}`)))
	if len(low) != 124 {
		t.Errorf("en fazla 500 TL = %d kişi, beklenen 124", len(low))
	}
	never := audience(t, pool, mustParse(t, output("purchase", `{"made": false, "days": null}`)))
	if len(never) != 1372 {
		t.Errorf("hiç almayan = %d kişi, beklenen 1372", len(never))
	}
}

// boundaryUsers her kullanıcıya tek bir alışveriş verir.
func boundaryUsers(t *testing.T, events string) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO users SELECT i, 'Ali', NULL, '+90000000000' || i, 'İzmir', true, false FROM generate_series(1, 4) i;
		INSERT INTO events (id, user_id, type, occurred_at, amount_kurus) VALUES `+events); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestThirtyDayBoundary(t *testing.T) {
	pool := boundaryUsers(t, `
		(1, 1, 'purchase', timestamptz '2026-01-15 12:00:00Z' - interval '720 hours', 100),
		(2, 2, 'purchase', timestamptz '2026-01-15 12:00:00Z' - interval '720 hours 1 microsecond', 100),
		(3, 3, 'purchase', timestamptz '2026-01-15 12:00:00Z' + interval '1 hour', 100)`)
	got := ids(audience(t, pool, mustParse(t, output("purchase", `{"made": true, "days": 30}`))))
	// 1: tam 30 gün önce, 2: 1 mikrosaniye daha eski, 3: önizlemeden sonra, 4: hiç almamış
	if want := map[int64]bool{1: true, 3: true}; !reflect.DeepEqual(got, want) {
		t.Errorf("son 30 günde alan = %v, beklenen %v", got, want)
	}
}

func TestSpendLimitsAreInclusiveAndSumAllPurchases(t *testing.T) {
	pool := boundaryUsers(t, `
		(1, 1, 'purchase', '2020-01-01', 30000), (2, 1, 'purchase', '2026-01-01', 20000),
		(3, 2, 'purchase', '2026-01-01', 50001), (4, 3, 'purchase', '2026-01-01', 49999)`)
	for data, want := range map[string]map[int64]bool{
		`{"min_tl": null, "max_tl": 500}`: {1: true, 3: true},
		`{"min_tl": 500, "max_tl": null}`: {1: true, 2: true},
		`{"min_tl": 500, "max_tl": 500}`:  {1: true},
	} {
		if got := ids(audience(t, pool, mustParse(t, output("total_spend", data)))); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, beklenen %v", data, got, want)
		}
	}
}

// Doğrulama atlansa bile değer SQL metnine karışmaz.
func TestQueryTreatsValuesAsData(t *testing.T) {
	pool := seeded(t)
	for _, evil := range []string{`İstanbul'; DROP TABLE users; --`, `' OR '1'='1`, `İstanbul","Ankara`} {
		if got := audience(t, pool, &Rule{Cities: &Cities{Mode: "include", Names: []string{evil}}}); len(got) != 0 {
			t.Errorf("%q %d kişi seçti", evil, len(got))
		}
	}
	var users int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM users`).Scan(&users); err != nil || users != 3000 {
		t.Errorf("kullanıcı = %d, %v; beklenen 3000", users, err)
	}
}

// Doğrulama atlanırsa eksik koşul "koşul yok" sayılıp herkesi seçmemeli.
func TestIncompleteRuleSelectsNobody(t *testing.T) {
	pool := seeded(t)
	for name, rule := range map[string]*Rule{
		"kural yok":             nil,
		"boş dahil listesi":     {Cities: &Cities{Mode: "include"}},
		"boş hariç listesi":     {Cities: &Cities{Mode: "exclude", Names: []string{}}},
		"bilinmeyen şehir modu": {Cities: &Cities{Mode: "only", Names: []string{"İstanbul"}}},
		"sınırsız harcama":      {TotalSpend: &TotalSpend{}},
	} {
		got, err := Audience(context.Background(), pool, rule, asOf)
		if err == nil || got != nil {
			t.Errorf("%s: hata = %v, %d kişi seçildi", name, err, len(got))
		}
	}
}

func TestSeedCitiesAreProvinces(t *testing.T) {
	pool := seeded(t)
	rows, err := pool.Query(context.Background(), `SELECT DISTINCT city FROM users`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var city string
		if err := rows.Scan(&city); err != nil {
			t.Fatal(err)
		}
		if province, _ := findProvince(city); province != city {
			t.Errorf("seed'deki %q il listesindeki yazımla aynı değil: %q", city, province)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
