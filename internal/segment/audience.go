package segment

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Recipient kitledeki bir kişidir. Phone ve Email yalnızca o kanala izni varsa doludur.
type Recipient struct {
	UserID    int64
	FirstName string
	Phone     *string
	Email     *string
}

// Querier hem *pgxpool.Pool hem pgx.Tx olabilir.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Sorgu metni hiç değişmez. Kullanılmayan koşulun parametresi NULL gider.
// Alışverişi olmayanın toplamı NULL'dır ve harcama koşulunu sağlamaz.
const audienceSQL = `
SELECT id, first_name,
       CASE WHEN sms_consent THEN phone END,
       CASE WHEN email_consent THEN email END
FROM users u
WHERE ((sms_consent AND phone IS NOT NULL) OR (email_consent AND email IS NOT NULL))
  AND ($1::text[] IS NULL OR city = ANY ($1))
  AND ($2::text[] IS NULL OR city <> ALL ($2))
  AND ($3::boolean IS NULL OR $3 = EXISTS (
        SELECT 1 FROM events WHERE user_id = u.id AND type = 'cart_add'
        AND ($4::timestamptz IS NULL OR occurred_at >= $4)))
  AND ($5::boolean IS NULL OR $5 = EXISTS (
        SELECT 1 FROM events WHERE user_id = u.id AND type = 'purchase'
        AND ($6::timestamptz IS NULL OR occurred_at >= $6)))
  AND (($7::bigint IS NULL AND $8::bigint IS NULL) OR (
        SELECT sum(amount_kurus) >= COALESCE($7, 0) AND ($8 IS NULL OR sum(amount_kurus) <= $8)
        FROM events WHERE user_id = u.id AND type = 'purchase'))
ORDER BY id`

// Audience kurala uyan ve en az bir kanaldan ulaşılabilen kişileri döner.
// "Son N gün" asOf anından geriye sayılır ve üst sınırı yoktur.
// Koşulu eksik kural bütün kullanıcıları seçmek yerine hata verir.
func Audience(ctx context.Context, db Querier, rule *Rule, asOf time.Time) ([]Recipient, error) {
	if err := rule.check(); err != nil {
		return nil, err
	}
	since := func(days *int) *time.Time {
		if days == nil {
			return nil
		}
		return new(asOf.Add(-time.Duration(*days) * 24 * time.Hour))
	}
	kurus := func(tl *int) *int64 {
		if tl == nil {
			return nil
		}
		return new(int64(*tl) * 100)
	}

	var (
		included, excluded       []string
		cartAdded, purchaseMade  *bool
		cartSince, purchaseSince *time.Time
		minKurus, maxKurus       *int64
	)
	if c := rule.Cities; c != nil {
		if c.Mode == "exclude" {
			excluded = c.Names
		} else {
			included = c.Names
		}
	}
	if c := rule.Cart; c != nil {
		cartAdded, cartSince = &c.Added, since(c.Days)
	}
	if p := rule.Purchase; p != nil {
		purchaseMade, purchaseSince = &p.Made, since(p.Days)
	}
	if s := rule.TotalSpend; s != nil {
		minKurus, maxKurus = kurus(s.MinTL), kurus(s.MaxTL)
	}

	rows, err := db.Query(ctx, audienceSQL, included, excluded,
		cartAdded, cartSince, purchaseMade, purchaseSince, minKurus, maxKurus)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Recipient])
}
