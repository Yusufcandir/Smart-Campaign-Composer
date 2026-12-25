package db_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/db"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
)

func count(t *testing.T, pool *pgxpool.Pool, sql string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Seed olmadan da gönderim satırları hazır olmalı; kurulum tekrar edince çoğalmamalı.
func TestMigrateIsRepeatableAndCreatesSlots(t *testing.T) {
	pool := dbtest.New(t)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if err := db.Migrate(context.Background(), pool); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := count(t, pool, `SELECT count(*) FROM channels`); n != 2 {
		t.Errorf("kanal = %d, beklenen 2", n)
	}
	for _, channel := range []string{"sms", "email"} {
		if n := count(t, pool, `SELECT count(*) FROM rate_slots WHERE channel = '`+channel+`'`); n != 100 {
			t.Errorf("%s slot = %d, beklenen 100", channel, n)
		}
	}
}

// Yalnızca ilk migration'ı görmüş, içinde kampanya olan bir veritabanı veri kaybetmeden güncellenir.
func TestMigrateKeepsOldData(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	first, err := os.ReadFile("migrations/0001_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{`DROP SCHEMA public CASCADE; CREATE SCHEMA public;`, string(first), fixture,
		`CREATE TABLE schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now());
		 INSERT INTO schema_migrations (name) VALUES ('migrations/0001_schema.sql');`} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM campaign_versions WHERE segment_warnings = '{}' AND sms_body = 'metin'`); n != 2 {
		t.Errorf("%d eski versiyon kaldı, beklenen 2", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM messages`); n != 1 {
		t.Errorf("%d mesaj kaldı", n)
	}
}

// Kampanya 1'in versiyonu 1, kampanya 2'nin versiyonu 2. Kampanya 1'in tek mesajı var.
const fixture = `
INSERT INTO users VALUES (1, 'Ali', 'ali@example.com', '+900000000001', 'İzmir', true, true),
                         (2, 'Işıl', NULL, NULL, 'İzmir', true, true);
INSERT INTO campaigns (brief) VALUES ('bir'), ('iki');
INSERT INTO campaign_versions (campaign_id, version_no, brief, segment, sms_enabled, sms_body,
    email_enabled, email_subject, email_body, as_of, audience_hash, recipient_count)
SELECT id, 1, brief, '{}', true, 'metin', true, 'konu', 'metin', now(), sha256(''), 1
FROM campaigns ORDER BY id;
INSERT INTO messages (campaign_id, version_id, user_id, channel, destination, body, deadline_at)
VALUES (1, 1, 1, 'sms', '+900000000001', 'metin', now() + interval '1 hour');`

const insertMessage = `INSERT INTO messages (campaign_id, version_id, user_id, channel, destination, subject, body, deadline_at) VALUES `

func TestConstraints(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, fixture); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		sql  string
		want string // kısıt veya sütun adı; boşsa işlem kabul edilmeli
	}{
		{"aynı kişiye aynı kanaldan ikinci mesaj", insertMessage + `(1, 1, 1, 'sms', 'x', NULL, 'm', now())`, "messages_once_per_user_and_channel"},
		{"aynı kişiye diğer kanaldan mesaj", insertMessage + `(1, 1, 1, 'email', 'x', 'k', 'm', now())`, ""},
		{"mesajda başka kampanyanın versiyonu", insertMessage + `(1, 2, 2, 'sms', 'x', NULL, 'm', now())`, "messages_version_is_own"},
		{"konusuz email", insertMessage + `(1, 1, 2, 'email', 'x', NULL, 'm', now())`, "messages_subject_only_on_email"},
		{"deadline_at boş", insertMessage + `(1, 1, 2, 'sms', 'x', NULL, 'm', NULL)`, "deadline_at"},
		{"next_attempt_at boş", `UPDATE messages SET next_attempt_at = NULL`, "next_attempt_at"},
		{"lease'siz sending", `UPDATE messages SET status = 'sending'`, "messages_lease_only_while_sending"},
		{"lease'li sending", `UPDATE messages SET status = 'sending', lease_until = now()`, ""},
		{"lease'li pending", `UPDATE messages SET lease_until = now()`, "messages_lease_only_while_sending"},
		{"bitiş zamanı olmayan sent", `UPDATE messages SET status = 'sent'`, "messages_finished_at_only_when_final"},
		{"bitiş zamanı olan pending", `UPDATE messages SET finished_at = now()`, "messages_finished_at_only_when_final"},
		{"gitmiş olabilecek failed", `UPDATE messages SET status = 'failed', finished_at = now(), maybe_accepted = true`, "messages_maybe_accepted_is_not_failed"},
		{"gitmiş olabilecek skipped", `UPDATE messages SET status = 'skipped', finished_at = now(), maybe_accepted = true`, "messages_maybe_accepted_is_not_failed"},
		{"gitmediği kesin failed", `UPDATE messages SET status = 'failed', finished_at = now()`, ""},
		{"işaretsiz uncertain", `UPDATE messages SET status = 'uncertain', finished_at = now()`, "messages_uncertain_needs_maybe_accepted"},
		{"işaretli uncertain", `UPDATE messages SET status = 'uncertain', finished_at = now(), maybe_accepted = true`, ""},
		{"başka kampanyanın versiyonunu onaylama", `UPDATE campaigns SET approved_version_id = 2, approved_at = now() WHERE id = 1`, "campaigns_approved_version_is_own"},
		{"kendi versiyonunu onaylama", `UPDATE campaigns SET approved_version_id = 1, approved_at = now() WHERE id = 1`, ""},
		{"zamansız onay", `UPDATE campaigns SET approved_version_id = 1 WHERE id = 1`, "campaigns_approval_complete"},
		{"iki kanalı da kapalı versiyon", `UPDATE campaign_versions SET sms_enabled = false, email_enabled = false`, "campaign_versions_has_channel"},
		{"aynı telefon iki kullanıcıda", `UPDATE users SET phone = '+900000000001' WHERE id = 2`, "users_phone_unique"},
		{"aynı email iki kullanıcıda", `UPDATE users SET email = 'ali@example.com' WHERE id = 2`, "users_email_unique"},
		{"büyük harfli email", `UPDATE users SET email = 'Ali@example.com' WHERE id = 2`, "users_email_lowercase"},
		{"tutarsız alışveriş", `INSERT INTO events VALUES (1, 1, 'purchase', now(), NULL)`, "events_amount_only_on_purchase"},
		{"tutarlı sepet", `INSERT INTO events VALUES (1, 1, 'cart_add', now(), 100)`, "events_amount_only_on_purchase"},
		{"101. slot", `INSERT INTO rate_slots (channel, slot_no) VALUES ('sms', 101)`, "rate_slots_number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			_, err = tx.Exec(ctx, tt.sql)

			var got string
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) {
				got = pgErr.ConstraintName + pgErr.ColumnName
			}
			if got != tt.want || (err != nil) != (tt.want != "") {
				t.Fatalf("reddeden kısıt = %q (%v), beklenen %q", got, err, tt.want)
			}
		})
	}
}
