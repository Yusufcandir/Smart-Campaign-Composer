package campaign

import (
	"context"
	"regexp"
	"slices"
	"testing"
	"time"
)

func TestMetricsCountMessagesOfAllCampaigns(t *testing.T) {
	pool, d := setupSeven(t)
	approved(t, pool, d, newSMS, newEmail)
	approved(t, pool, d, newSMS, "null")
	const done = `, finished_at = now(), claim_no = 1, attempts = 1 WHERE campaign_id = 1 AND channel = `
	exec(t, pool, `UPDATE messages SET status = 'sent'`+done+`'sms' AND user_id <= 3`)
	exec(t, pool, `UPDATE messages SET status = 'failed'`+done+`'email' AND user_id = 1`)
	exec(t, pool, `UPDATE messages SET status = 'uncertain', maybe_accepted = true`+done+`'email' AND user_id IN (2, 3)`)
	exec(t, pool, `UPDATE messages SET status = 'skipped'`+done+`'sms' AND user_id = 5`)
	exec(t, pool, `UPDATE messages SET status = 'sending', lease_until = now() + interval '1 minute' WHERE channel = 'email' AND user_id = 6`)
	exec(t, pool, `UPDATE channels SET paused_until = now() + interval '1 hour' WHERE channel = 'sms'`)
	exec(t, pool, `UPDATE channels SET paused_until = now() - interval '1 hour' WHERE channel = 'email'`)

	all, err := Metrics(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	for channel, want := range map[string][]int64{"sms": {10, 0, 3, 0, 0, 1}, "email": {3, 1, 0, 1, 2, 0}} {
		var got []int64
		for _, status := range statusLabel.Values {
			got = append(got, all[0].Value(channel, status))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v = %v, beklenen %v", channel, statusLabel.Values, got, want)
		}
	}
	if sms, email := all[1].Value("sms"), all[1].Value("email"); sms < 3590 || sms > 3600 || email != 0 {
		t.Errorf("duraklama %d ve %d", sms, email)
	}
}

// Şemaya yeni bir durum veya kanal eklenirse metrikte de olmalıdır.
func TestMetricLabelsMatchSchema(t *testing.T) {
	pool, _ := setup(t)
	var rule string
	if err := pool.QueryRow(t.Context(), `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'messages'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%''skipped''%''uncertain''%'
		AND pg_get_constraintdef(oid) NOT LIKE '%maybe_accepted%'`).Scan(&rule); err != nil {
		t.Fatal(err)
	}
	var statuses, channels []string
	for _, m := range regexp.MustCompile(`'(\w+)'`).FindAllStringSubmatch(rule, -1) {
		statuses = append(statuses, m[1])
	}
	if err := pool.QueryRow(t.Context(), `SELECT array_agg(channel) FROM channels`).Scan(&channels); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2][]string{{statuses, statusLabel.Values}, {channels, channelLabel.Values}} {
		if a, b := slices.Sorted(slices.Values(pair[0])), slices.Sorted(slices.Values(pair[1])); !slices.Equal(a, b) {
			t.Errorf("şemada %v, metrikte %v", a, b)
		}
	}
}

// Tablo kilitliyken sorgu süre dolunca bırakılır.
func TestMetricsStopAtDeadline(t *testing.T) {
	pool, _ := setup(t)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(t.Context(), `LOCK TABLE messages IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	// Sorgu süreyi dinlemezse test asılı kalmasın, kilit açılsın.
	defer time.AfterFunc(3*time.Second, func() { tx.Rollback(context.Background()) }).Stop()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	if all, err := Metrics(ctx, pool); err == nil || all != nil || time.Since(began) > 2*time.Second {
		t.Errorf("%v sürdü: %v, %v", time.Since(began), all, err)
	}
}
