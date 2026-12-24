package seed

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
)

var start = time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)

func run(t *testing.T, pool *pgxpool.Pool, start time.Time) {
	t.Helper()
	if err := Run(context.Background(), pool, start); err != nil {
		t.Fatal(err)
	}
}

func query[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Bütün satırların özeti: satır eklenmesi, silinmesi veya değişmesi özeti değiştirir.
func digest(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	return query[string](t, pool, `
		SELECT md5((SELECT string_agg(u::text, '|' ORDER BY id) FROM users u) ||
		           (SELECT string_agg(e::text, '|' ORDER BY id) FROM events e))`)
}

func TestSeedIsRepeatable(t *testing.T) {
	pool := dbtest.New(t)
	run(t, pool, start)
	before := digest(t, pool)
	run(t, pool, start.Add(48*time.Hour)) // sonraki açılış daha geç bir andadır
	if n := query[int](t, pool, `SELECT count(*) FROM users`); n != 3000 {
		t.Errorf("kullanıcı = %d, beklenen 3000", n)
	}
	if digest(t, pool) != before {
		t.Error("ikinci çalıştırma veriyi değiştirdi")
	}
}

func TestSeedIsSameInAnotherDatabase(t *testing.T) {
	first, second := dbtest.New(t), dbtest.New(t)
	run(t, first, start)
	run(t, second, start)
	if digest(t, first) != digest(t, second) {
		t.Error("aynı başlangıç anı iki veritabanında farklı veri üretti")
	}
}

func TestSeedKeepsWithdrawnConsent(t *testing.T) {
	pool := dbtest.New(t)
	run(t, pool, start)
	if _, err := pool.Exec(context.Background(), `UPDATE users SET sms_consent = false WHERE id = 7`); err != nil {
		t.Fatal(err)
	}
	run(t, pool, start)
	if query[bool](t, pool, `SELECT sms_consent FROM users WHERE id = 7`) {
		t.Error("geri çekilen izin seed ile geri geldi")
	}
}

// Case'teki örnek brief: son 30 günde sepete ekleyip alışveriş yapmayan İstanbul'daki kullanıcılar.
// Kişi, izin verdiği en az bir kanalda adresi varsa sayılır.
const exampleAudience = `
	FROM users u
	WHERE city = 'İstanbul'
	  AND ((sms_consent AND phone IS NOT NULL) OR (email_consent AND email IS NOT NULL))
	  AND EXISTS (SELECT 1 FROM events WHERE user_id = u.id AND type = 'cart_add'
	              AND occurred_at >= $1::timestamptz - interval '30 days')
	  AND NOT EXISTS (SELECT 1 FROM events WHERE user_id = u.id AND type = 'purchase'
	              AND occurred_at >= $1::timestamptz - interval '30 days')`

func TestExampleBriefAudience(t *testing.T) {
	pool := dbtest.New(t)
	run(t, pool, start)

	n := query[int](t, pool, `SELECT count(*)`+exampleAudience, start)
	t.Logf("örnek brief'in kitlesi: %d kişi", n)
	if n < 300 || n > 600 {
		t.Errorf("kitle = %d kişi, beklenen 300-600", n)
	}

	for name, want := range map[string]bool{
		"":       true,  // boş isim
		"Deniz":  true,  // yalnızca SMS izni
		"Kerem":  false, // izni yok
		"Selin":  false, // SMS izni var, telefonu yok
		"Zeynep": false, // sepetten sonra alışveriş
		"Mert":   false, // 25 gün önce alışveriş, dün sepet
		"Elif":   true,  // alışveriş 31 gün önce
		"Can":    true,  // sepet 29 gün önce
		"Buse":   false, // sepet 31 gün önce
		"Emre":   false, // hareketi yok
		"Gül":    false, // İzmir
	} {
		got := query[bool](t, pool, `SELECT EXISTS (SELECT 1`+exampleAudience+` AND id <= $2 AND first_name = $3)`,
			start, len(edgeCases), name)
		if got != want {
			t.Errorf("%q kitlede = %v, beklenen %v", name, got, want)
		}
	}
}
