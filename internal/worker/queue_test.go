package worker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/provider"
)

// setup n izinli kullanıcı ve her birine birer SMS ve email yazar. Kullanıcı 1'in mesajı en eskidir.
// Testler zamanı "şimdi"ye değil bir dakika öncesine çeker: Docker Desktop'ta saat geri de atlayabilir.
func setup(t *testing.T, n int) (*pgxpool.Pool, *Queue) {
	t.Helper()
	pool := dbtest.New(t)
	exec(t, pool, fmt.Sprintf(`
		INSERT INTO users SELECT i, 'Ali', i || '@example.com', '+90' || (1000000000 + i), 'İstanbul', true, true FROM generate_series(1, %d) i;
		INSERT INTO campaigns (brief) VALUES ('b');
		INSERT INTO campaign_versions (campaign_id, version_no, brief, segment, sms_enabled, sms_body,
			email_enabled, email_subject, email_body, as_of, audience_hash, recipient_count)
			VALUES (1, 1, 'b', '{}', true, 's', true, 'k', 'g', now(), sha256(''), 1);
		INSERT INTO messages (campaign_id, version_id, user_id, channel, destination, subject, body, next_attempt_at, deadline_at)
			SELECT 1, 1, u.id, c, CASE c WHEN 'sms' THEN phone ELSE email END, CASE c WHEN 'email' THEN 'k' END, 'metin ' || u.id,
				now() - interval '1 minute' + u.id * interval '1 microsecond', now() + interval '1 hour'
			FROM users u, unnest(ARRAY['sms', 'email']) c;
		UPDATE rate_slots SET free_at = now() - interval '1 minute';
		ANALYZE;`, n))
	return pool, NewQueue(pool)
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func claim(t *testing.T, q *Queue, channel string, want int) []Delivery {
	t.Helper()
	deliveries, err := q.Claim(t.Context(), channel)
	if err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != want {
		t.Fatalf("%s: %d mesaj alındı, beklenen %d", channel, len(deliveries), want)
	}
	return deliveries
}

// finish Finish'in iki yazmasını bir saniye beklemeden yapar.
func finish(t *testing.T, q *Queue, d Delivery, r Result) {
	t.Helper()
	if err := errors.Join(q.record(t.Context(), d, r), q.release(t.Context(), d)); err != nil {
		t.Fatal(err)
	}
}

func cleanup(t *testing.T, q *Queue) {
	t.Helper()
	if err := q.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
}

type row struct {
	Status   string
	Attempts int
	ClaimNo  int
	Maybe    bool
	Error    string
	Finished bool
	Wait     float64 // sonraki denemeye kalan saniye
}

func message(t *testing.T, pool *pgxpool.Pool, id string) row {
	t.Helper()
	rows, _ := pool.Query(t.Context(), `SELECT status, attempts, claim_no, maybe_accepted, COALESCE(last_error, ''),
		finished_at IS NOT NULL, extract(epoch FROM next_attempt_at - clock_timestamp())::float8 FROM messages WHERE id = $1`, id)
	r, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[row])
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func count(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) (n int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM `+sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestClaimTakesMessageWithSlot(t *testing.T) {
	pool, q := setup(t, 2)
	// Onaydan sonra değişen adres kullanılmaz (karar 10).
	exec(t, pool, `UPDATE users SET phone = '+905550000000', email = 'yeni@example.com' WHERE id = 1`)
	exec(t, pool, `UPDATE messages SET next_attempt_at = now() + interval '1 minute' WHERE user_id = 2`)

	sms := claim(t, q, "sms", 1)[0]
	if want := (Delivery{sms.ID, 1, 1, "sms", "+901000000001", "", "metin 1", sms.deadline}); sms != want {
		t.Errorf("sms = %+v", sms)
	}
	email := claim(t, q, "email", 1)[0]
	if want := (Delivery{email.ID, 1, 1, "email", "1@example.com", "k", "metin 1", email.deadline}); email != want {
		t.Errorf("email = %+v", email)
	}
	for _, d := range []Delivery{sms, email} {
		if r := message(t, pool, d.ID); r.Status != "sending" || r.Attempts != 1 || r.Maybe || r.Finished {
			t.Errorf("mesaj = %+v", r)
		}
		if n := count(t, pool, `messages m JOIN rate_slots s ON s.message_id = m.id AND s.claim_no = m.claim_no AND s.channel = m.channel
			WHERE m.id = $1 AND lease_until - clock_timestamp() BETWEEN '10 s' AND '20 s' AND free_at - clock_timestamp() BETWEEN '10 s' AND '20 s'`, d.ID); n != 1 {
			t.Errorf("%s: lease ve slot = %d satır", d.Channel, n)
		}
	}
	claim(t, q, "sms", 0) // 1 yolda, 2'nin sırası gelmedi
}

// Kanal başına 100 slot vardır, kanallar birbirini etkilemez; en eski mesaj önce gider.
func TestClaimIsLimitedBySlots(t *testing.T) {
	pool, q := setup(t, 150)
	claim(t, q, "sms", 100)
	claim(t, q, "sms", 0)
	claim(t, q, "email", 100)
	if n := count(t, pool, `messages WHERE status = 'sending' AND user_id > 100`); n != 0 {
		t.Errorf("sıra bozuldu, %d", n)
	}
	exec(t, pool, `UPDATE rate_slots SET free_at = now() - interval '1 minute' WHERE channel = 'sms' AND slot_no <= 7`)
	claim(t, q, "sms", 7)
}

func TestFinish(t *testing.T) {
	tests := []struct {
		name           string
		outcome        Outcome
		earlier        bool // önceki bir deneme kabul edilmiş olabilir
		status         string
		attempts       int
		maybe, waiting bool
	}{
		{"gitti", Sent, false, "sent", 1, false, false},
		{"belirsizden sonra gitti", Sent, true, "sent", 1, true, false},
		{"ret", Rejected, false, "failed", 1, false, false},
		{"belirsizden sonra ret", Rejected, true, "uncertain", 1, true, false},
		{"belirsiz", Unknown, false, "pending", 1, true, true},
		{"bağlantı kurulamadı", Unreachable, false, "pending", 0, false, true},
		{"belirsizden sonra bağlantı kurulamadı", Unreachable, true, "pending", 0, true, true},
		{"429", Throttled, false, "pending", 0, false, false},
		{"hiç çıkmadı", Unsent, false, "pending", 0, false, false},
	}
	pool, q := setup(t, len(tests))
	for i, d := range claim(t, q, "sms", len(tests)) {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			exec(t, pool, `UPDATE messages SET maybe_accepted = $2 WHERE id = $1`, d.ID, tt.earlier)
			var slot int
			if err := pool.QueryRow(t.Context(), `SELECT slot_no FROM rate_slots WHERE message_id = $1`, d.ID).Scan(&slot); err != nil {
				t.Fatal(err)
			}
			finish(t, q, d, Result{Outcome: tt.outcome, ProviderID: "p1", Error: "tür"})
			r := message(t, pool, d.ID)
			if r.Status != tt.status || r.Attempts != tt.attempts || r.Maybe != tt.maybe || r.Finished != (tt.status != "pending") || r.Error != "tür" || r.ClaimNo != 1 {
				t.Errorf("mesaj = %+v", r)
			}
			if tt.status == "pending" && (r.Wait > 2) != tt.waiting {
				t.Errorf("bekleme = %.1f sn", r.Wait)
			}
			// Boşalan slot, saat geri atlasa da geçmişte kalır.
			if n := count(t, pool, `rate_slots WHERE channel = 'sms' AND slot_no = $1 AND message_id IS NULL
				AND free_at = '-infinity'`, slot); n != 1 {
				t.Error("slot boşalmadı")
			}
		})
	}
}

// Beşinci hak da harcanınca mesaj kapanır. Hak düşürmeyen sonuç beşinci denemede de kapatmaz.
func TestLastAttempt(t *testing.T) {
	tests := []struct {
		name     string
		outcome  Outcome
		earlier  bool
		status   string
		attempts int
	}{
		{"belirsiz", Unknown, true, "uncertain", 5},
		{"önce hiç belirsiz olmadı, bu belirsiz", Unknown, false, "uncertain", 5},
		{"kesin gitmedi", Rejected, false, "failed", 5},
		{"belirsizden sonra kesin gitmedi", Rejected, true, "uncertain", 5},
		{"gitti", Sent, true, "sent", 5},
		{"bağlantı kurulamadı", Unreachable, true, "pending", 4},
		{"429", Throttled, true, "pending", 4},
		{"hiç çıkmadı", Unsent, true, "pending", 4},
	}
	pool, q := setup(t, len(tests)+1)
	exec(t, pool, `UPDATE messages SET attempts = 4`)
	exec(t, pool, `UPDATE messages SET attempts = 3 WHERE user_id = $1`, len(tests)+1)
	d := claim(t, q, "sms", len(tests)+1)
	for i, tt := range tests {
		exec(t, pool, `UPDATE messages SET maybe_accepted = $2 WHERE id = $1`, d[i].ID, tt.earlier)
		if err := q.record(t.Context(), d[i], Result{Outcome: tt.outcome, Error: "tür"}); err != nil {
			t.Fatal(err)
		}
		if r := message(t, pool, d[i].ID); r.Status != tt.status || r.Attempts != tt.attempts || r.Finished != (tt.status != "pending") {
			t.Errorf("%s = %+v", tt.name, r)
		}
	}
	if err := q.record(t.Context(), d[len(tests)], Result{Outcome: Unknown}); err != nil {
		t.Fatal(err)
	}
	if r := message(t, pool, d[len(tests)].ID); r.Status != "pending" || r.Attempts != 4 {
		t.Errorf("dördüncü deneme = %+v", r)
	}
}

// Worker beşinci denemede ölürse mesaj altıncı kez gönderilmez; dördüncüde ölürse bir kez daha denenir.
func TestCrashOnLastAttempt(t *testing.T) {
	pool, q := setup(t, 2)
	exec(t, pool, `UPDATE messages SET attempts = CASE user_id WHEN 1 THEN 4 ELSE 3 END`)
	d := claim(t, q, "sms", 2)
	exec(t, pool, `UPDATE messages SET lease_until = now() - interval '1 minute' WHERE status = 'sending'`)
	cleanup(t, q)
	if r := message(t, pool, d[0].ID); r.Status != "uncertain" || r.Attempts != 5 || !r.Maybe || !r.Finished || r.Error != "lease_expired" {
		t.Errorf("beşinci denemede ölünce = %+v", r)
	}
	exec(t, pool, `UPDATE messages SET next_attempt_at = now() - interval '1 minute'`)
	if last := claim(t, q, "sms", 1)[0]; last.ID != d[1].ID || last.Attempt != 5 {
		t.Errorf("yeniden alınan = %+v", last)
	}
}

func TestDelays(t *testing.T) {
	q := &Queue{}
	for i, random := range []float64{0, 0.5, 1} {
		q.random = func() float64 { return random }
		for _, tt := range []struct {
			outcome Outcome
			attempt int
			seconds [3]float64 // sapma 0, 0,5 ve 1 iken
		}{
			{Unknown, 1, [3]float64{4, 5, 6}},
			{Unknown, 2, [3]float64{16, 20, 24}},
			{Unknown, 3, [3]float64{64, 80, 96}},
			{Unknown, 4, [3]float64{256, 320, 384}},
			{Unreachable, 1, [3]float64{4, 5, 6}},
			{Unreachable, 5, [3]float64{4, 5, 6}},
			{Throttled, 5, [3]float64{0, 0, 0}},
			{Unsent, 5, [3]float64{0, 0, 0}},
		} {
			got := q.delay(tt.outcome, tt.attempt).Round(time.Millisecond)
			if want := time.Duration(tt.seconds[i] * float64(time.Second)); got != want {
				t.Errorf("sonuç %d, deneme %d, sapma %v = %s, beklenen %s", tt.outcome, tt.attempt, random, got, want)
			}
		}
	}
	if q := NewQueue(nil); q.random() == q.random() {
		t.Error("çalışan kuyrukta sapma sabit")
	}
}

// Beklemeler veritabanına yazılır. Pay, Docker Desktop'taki saat atlaması içindir.
func TestBackoffIsStored(t *testing.T) {
	pool, q := setup(t, 4)
	q.random = func() float64 { return 0.5 }
	exec(t, pool, `UPDATE messages SET attempts = user_id - 1`)
	for i, d := range claim(t, q, "sms", 4) {
		if err := q.record(t.Context(), d, Result{Outcome: Unknown}); err != nil {
			t.Fatal(err)
		}
		if wait, want := message(t, pool, d.ID).Wait, []float64{5, 20, 80, 320}[i]; wait < want-3 || wait > want+3 {
			t.Errorf("%d. denemeden sonra %.1f sn, beklenen %.0f", i+1, wait, want)
		}
	}
}

// Hak yalnızca 500'de düşer, bekleme de yalnızca düşen hakla uzar.
func TestOnlyUncertainErrorsUseAttempts(t *testing.T) {
	pool, q := setup(t, 1)
	q.random = func() float64 { return 0.5 }
	p, c, _ := mockProvider(t,
		provider.Behavior{Status: 429}, provider.Behavior{Status: 500}, provider.Behavior{Status: 429},
		provider.Behavior{Status: 500}, provider.Behavior{Status: 500})
	closed := NewClient("http://127.0.0.1:1")
	var last row
	for i, tt := range []struct {
		client   *Client
		attempts int
		wait     float64
		kind     string
	}{
		{closed, 0, 5, "unreachable"},
		{c, 0, 0, "http_429"},
		{c, 1, 5, "http_500"},
		{closed, 1, 5, "unreachable"},
		{c, 1, 0, "http_429"},
		{c, 2, 20, "http_500"},
		{closed, 2, 5, "unreachable"},
		{c, 3, 80, "http_500"},
		{c, 4, 0, ""},
	} {
		exec(t, pool, `UPDATE messages SET next_attempt_at = now() - interval '1 minute'`)
		d := claim(t, q, "sms", 1)[0]
		r := tt.client.Send(d)
		r.RetryAfter = 0 // kanal durmasın, sıradaki adım beklemesin
		if err := q.record(t.Context(), d, r); err != nil {
			t.Fatal(err)
		}
		last = message(t, pool, d.ID)
		if last.Attempts != tt.attempts || last.Error != tt.kind || last.Status == "pending" && (last.Wait < tt.wait-3 || last.Wait > tt.wait+3) {
			t.Errorf("%d. adım = %+v, beklenen %+v", i+1, last, tt)
		}
	}
	if last.Status != "sent" || last.ClaimNo != 9 {
		t.Errorf("sonunda = %+v", last)
	}
	expectStats(t, p, "sms", 6, 1, 0)
}

// Provider kapalıyken yapılan denemeler ne kadar çok olursa olsun hak harcamaz.
func TestClosedProviderUsesNoAttempts(t *testing.T) {
	pool, q := setup(t, 1)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := ln.Addr().String()
	ln.Close()
	c := NewClient("http://" + address)
	try := func() row {
		exec(t, pool, `UPDATE messages SET next_attempt_at = now() - interval '1 minute'`)
		d := claim(t, q, "sms", 1)[0]
		if err := q.record(t.Context(), d, c.Send(d)); err != nil {
			t.Fatal(err)
		}
		return message(t, pool, d.ID)
	}
	for i := range 10 {
		if r := try(); r.Status != "pending" || r.Attempts != 0 || r.Maybe || r.Error != "unreachable" {
			t.Fatalf("%d. deneme = %+v", i+1, r)
		}
	}
	p := reopen(t, address)
	if r := try(); r.Status != "sent" || r.Attempts != 1 || r.ClaimNo != 11 {
		t.Errorf("provider açılınca = %+v", r)
	}
	expectStats(t, p, "sms", 1, 1, 0)
}

// Lease'i dolduktan sonra uyanan worker ne yeni denemeyi ne de onun slotunu değiştirir.
func TestLateWorkerChangesNothing(t *testing.T) {
	pool, q := setup(t, 1)
	old := claim(t, q, "sms", 1)[0]
	exec(t, pool, `UPDATE messages SET lease_until = now() - interval '1 minute' WHERE id = $1`, old.ID)
	exec(t, pool, `UPDATE rate_slots SET free_at = now() - interval '1 minute' WHERE message_id = $1`, old.ID)
	cleanup(t, q)
	if r := message(t, pool, old.ID); r.Status != "pending" || !r.Maybe || r.Attempts != 1 || r.Error != "lease_expired" || r.Wait > 2 {
		t.Errorf("lease dolunca = %+v", r)
	}
	finish(t, q, old, Result{Outcome: Rejected}) // henüz kimse almadan uyanırsa
	if r := message(t, pool, old.ID); r.Status != "pending" {
		t.Errorf("geç sonuç yazıldı: %+v", r)
	}

	exec(t, pool, `UPDATE rate_slots SET free_at = 'infinity' WHERE channel = 'sms' AND slot_no > 1`) // aynı slot alınsın
	exec(t, pool, `UPDATE rate_slots SET free_at = now() - interval '1 minute' WHERE channel = 'sms' AND slot_no = 1`)
	exec(t, pool, `UPDATE messages SET next_attempt_at = now() - interval '1 minute' WHERE id = $1`, old.ID)
	now := claim(t, q, "sms", 1)[0]
	if now.ID != old.ID || now.ClaimNo != 2 {
		t.Fatalf("ikinci alma = %+v", now)
	}
	const owned = `rate_slots WHERE slot_no = 1 AND message_id = $1 AND claim_no = 2 AND free_at > now() + interval '10 s'`
	finish(t, q, old, Result{Outcome: Sent})
	if r := message(t, pool, old.ID); r.Status != "sending" || r.ClaimNo != 2 || count(t, pool, owned, old.ID) != 1 {
		t.Errorf("geç kalan worker yeni denemeyi bozdu: %+v", r)
	}
	finish(t, q, now, Result{Outcome: Sent})
	if r := message(t, pool, old.ID); r.Status != "sent" || r.Attempts != 2 {
		t.Errorf("mesaj = %+v", r)
	}
}

// Duvar saati ileri atlasa da slot bir saniye boş kalır. Süre Go'nun monotonik saatiyle ölçülür.
func TestSlotRestsWhenClockJumps(t *testing.T) {
	pool, q := setup(t, 2)
	exec(t, pool, `UPDATE rate_slots SET free_at = 'infinity' WHERE channel = 'sms' AND slot_no > 1`)
	d := claim(t, q, "sms", 1)[0]

	start := time.Now()
	finished := make(chan error, 1)
	go func() { finished <- q.Finish(t.Context(), d, Result{Outcome: Sent}) }()
	for message(t, pool, d.ID).Status != "sent" { // sonuç slotu beklemeden yazılır
		if time.Since(start) > 5*time.Second {
			t.Fatal("sonuç yazılmadı")
		}
	}
	if waited := time.Since(start); waited >= time.Second {
		t.Errorf("sonuç %s bekledi", waited)
	}
	exec(t, pool, `UPDATE rate_slots SET free_at = free_at - interval '3 s' WHERE channel = 'sms' AND slot_no = 1`)

	for {
		deliveries, err := q.Claim(t.Context(), "sms")
		if err != nil {
			t.Fatal(err)
		}
		waited := time.Since(start)
		if len(deliveries) == 1 {
			if waited < time.Second {
				t.Errorf("slot %s sonra yeniden alındı", waited)
			}
			break
		}
		if waited > 5*time.Second {
			t.Fatal("slot bir saniye dolduktan sonra da alınamadı")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := <-finished; err != nil {
		t.Error(err)
	}
}

func TestCleanupClosesLateMessages(t *testing.T) {
	pool, q := setup(t, 5)
	d := claim(t, q, "sms", 5)
	for _, late := range d[:3] {
		finish(t, q, late, Result{Outcome: Unsent})
	}
	exec(t, pool, `UPDATE messages SET deadline_at = now() - interval '1 minute' WHERE id <> $1`, d[2].ID)
	exec(t, pool, `UPDATE messages SET maybe_accepted = true WHERE id = $1`, d[1].ID)
	exec(t, pool, `UPDATE messages SET next_attempt_at = 'infinity' WHERE id = $1`, d[0].ID) // sırası gelmese de süresi dolar
	exec(t, pool, `UPDATE messages SET lease_until = now() - interval '1 minute' WHERE id = $1`, d[3].ID)
	exec(t, pool, `UPDATE messages SET next_attempt_at = now() - interval '1 minute' WHERE id = $1`, d[2].ID)

	// Temizlik henüz çalışmamışken süresi dolan mesaj alınmaz.
	claim(t, q, "email", 0)
	if got := claim(t, q, "sms", 1)[0]; got.ID != d[2].ID {
		t.Errorf("alınan = %+v", got)
	}
	cleanup(t, q)
	for i, want := range []row{
		{Status: "failed", Error: "deadline"},
		{Status: "uncertain", Error: "deadline"},
		{Status: "sending"},
		{Status: "uncertain", Error: "deadline"}, // lease ve süre aynı temizlikte
		{Status: "sending"},                      // yoldaki denemeye dokunulmaz
	} {
		if r := message(t, pool, d[i].ID); r.Status != want.Status || want.Error != "" && r.Error != want.Error || r.Finished != (want.Error != "") {
			t.Errorf("%d = %+v, beklenen %s", i, r, want.Status)
		}
	}
}

// Kuyruğun başındaki izinsiz mesajlar ne slot harcar ne de arkadakileri bekletir.
func TestWithdrawnConsentDoesNotBlockQueue(t *testing.T) {
	pool, q := setup(t, 1100)
	exec(t, pool, `UPDATE users SET sms_consent = false WHERE id <= 1000`)
	start := time.Now()
	for _, d := range claim(t, q, "sms", 100) {
		if d.Destination <= "+901000001000" {
			t.Errorf("izinsiz kişi alındı: %s", d.Destination)
		}
	}
	t.Logf("1.000 izinsiz mesajın arkasından alma: %s", time.Since(start))
	claim(t, q, "email", 100) // diğer kanalın izni duruyor
	if n := count(t, pool, `messages WHERE channel = 'email' AND status = 'sending' AND user_id <= 1000`); n != 100 {
		t.Errorf("SMS izni email'i de durdurdu, en eskilerden %d alındı", n)
	}
	cleanup(t, q)
	if n := count(t, pool, `messages WHERE channel = 'sms' AND user_id <= 1000 AND status = 'skipped' AND last_error = 'consent' AND attempts = 0`); n != 1000 {
		t.Errorf("%d mesaj kapandı", n)
	}
	if n := count(t, pool, `messages WHERE status = 'skipped'`); n != 1000 {
		t.Errorf("toplam %d mesaj kapandı", n)
	}
}

// İzin her denemede yeniden okunur.
func TestConsentIsCheckedBeforeEveryAttempt(t *testing.T) {
	pool, q := setup(t, 2)
	d := claim(t, q, "sms", 2)
	finish(t, q, d[0], Result{Outcome: Unknown})
	finish(t, q, d[1], Result{Outcome: Unreachable})
	exec(t, pool, `UPDATE users SET sms_consent = false`)
	cleanup(t, q)
	if r := message(t, pool, d[0].ID); r.Status != "pending" { // sırası gelmeden kapanmaz
		t.Errorf("mesaj = %+v", r)
	}
	exec(t, pool, `UPDATE messages SET next_attempt_at = now() - interval '1 minute' WHERE channel = 'sms'`)
	claim(t, q, "sms", 0)
	cleanup(t, q)
	for i, want := range []string{"uncertain", "skipped"} { // ilki gitmiş olabilir
		if r := message(t, pool, d[i].ID); r.Status != want || r.Error != "consent" || !r.Finished {
			t.Errorf("%d = %+v, beklenen %s", i, r, want)
		}
	}
}

// Başka bir worker'ın kilitlediği satırlar beklenmez, geri kalanlar alınır ve temizlenir.
// Bekleyen sorgu dbTimeout'ta hata verir.
func TestLockedRowsAreSkipped(t *testing.T) {
	pool, q := setup(t, 120)
	exec(t, pool, `UPDATE rate_slots SET free_at = 'infinity' WHERE channel = 'sms' AND slot_no > 2`)
	left := claim(t, q, "sms", 2) // yarım kalan iki deneme, ilki kilitlenecek
	exec(t, pool, `UPDATE messages SET lease_until = now() - interval '1 minute' WHERE status = 'sending'`)
	exec(t, pool, `UPDATE messages SET deadline_at = now() - interval '1 minute' WHERE channel = 'email' AND user_id <= 20`)
	exec(t, pool, `UPDATE rate_slots SET free_at = now() - interval '1 minute'`)

	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	for _, sql := range []string{
		`SELECT FROM messages WHERE user_id <= 10 AND id <> '` + left[1].ID + `' FOR UPDATE`,
		`SELECT FROM rate_slots WHERE slot_no <= 40 FOR UPDATE`,
	} {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	claim(t, q, "sms", 60)
	if n := count(t, pool, `messages WHERE status = 'sending' AND claim_no = 1 AND user_id <= 10`); n != 2 {
		t.Errorf("kilitli mesaj alındı, %d", n)
	}
	cleanup(t, q)
	if a, b := message(t, pool, left[0].ID), message(t, pool, left[1].ID); a.Status != "sending" || b.Status != "pending" {
		t.Errorf("lease temizliği: kilitli %+v, kilitsiz %+v", a, b)
	}
	if n := count(t, pool, `messages WHERE status = 'failed' AND user_id > 10`); n != 10 || count(t, pool, `messages WHERE status = 'failed'`) != 10 {
		t.Errorf("süresi dolan %d mesaj kapandı, beklenen yalnızca kilitsiz 10", n)
	}
}

// İki kanalın 200 sonucu, en küçük havuzda (4 bağlantı) ve kapanma sinyalinden sonra yazılır.
func TestAllResultsAtOnce(t *testing.T) {
	pool, _ := setup(t, 100)
	q := NewQueue(smallPool(t, pool))
	deliveries := append(claim(t, q, "sms", 100), claim(t, q, "email", 100)...)
	ctx, stop := context.WithCancel(t.Context())
	stop()
	start := time.Now()
	var wg sync.WaitGroup
	for _, d := range deliveries {
		wg.Go(func() {
			if err := q.Finish(ctx, d, Result{Outcome: Sent}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	// Bir saniye beklemedir, üstü sonuçların ve boşaltmaların bağlantı beklemesidir.
	t.Logf("200 sonuç ve boşaltma, 4 bağlantı: %s", time.Since(start))
	if n := count(t, pool, `messages WHERE status = 'sent'`); n != 200 {
		t.Errorf("%d sonuç yazıldı", n)
	}
	if n := count(t, pool, `rate_slots WHERE free_at = '-infinity' AND message_id IS NULL`); n != 200 {
		t.Errorf("%d slot boşaldı", n)
	}
}

func smallPool(t *testing.T, pool *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	config := pool.Config()
	config.MaxConns = 4
	return poolWith(t, config)
}

func poolWith(t *testing.T, config *pgxpool.Config) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Dört worker aynı anda alır, sonuç yazar ve temizler. Bazı denemeler belirsiz biter, bazılarında
// worker sonucu yazmadan ölür. Hiçbir sorgu hata vermez, hiçbir mesaj aynı anda iki workerda olmaz.
func TestWorkersShareQueue(t *testing.T) {
	const users = 300
	pool, _ := setup(t, users)
	exec(t, pool, `UPDATE users SET sms_consent = false WHERE id % 10 = 0`)
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()

	var mu sync.Mutex
	working := map[string]bool{}
	claims := 0
	enter := func(d Delivery) {
		mu.Lock()
		defer mu.Unlock()
		if working[d.ID] {
			t.Errorf("mesaj iki workerda: %+v", d)
		}
		working[d.ID] = true
		claims++
	}
	leave := func(d Delivery) {
		mu.Lock()
		defer mu.Unlock()
		delete(working, d.ID)
	}
	run := func(sql string, args ...any) {
		if _, err := pool.Exec(ctx, sql, args...); err != nil && ctx.Err() == nil {
			t.Error(err)
		}
	}

	var wg sync.WaitGroup
	for range 4 {
		q := NewQueue(smallPool(t, pool))
		wg.Go(func() {
			for ctx.Err() == nil {
				if err := q.Cleanup(ctx); err != nil {
					t.Error(err)
				}
			}
		})
		for _, channel := range []string{"sms", "email"} {
			wg.Go(func() {
				for ctx.Err() == nil {
					deliveries, err := q.Claim(ctx, channel)
					if err != nil {
						t.Error(err)
					}
					for i, d := range deliveries {
						enter(d)
						wg.Go(func() {
							if d.ClaimNo == 1 && i%5 == 0 { // öldü
								leave(d)
								run(`UPDATE messages SET lease_until = now() - interval '1 minute' WHERE id = $1`, d.ID)
								return
							}
							r := Result{Outcome: Sent}
							if d.ClaimNo == 1 && i%5 == 1 {
								r = Result{Outcome: Unknown}
							}
							leave(d)
							if err := q.Finish(ctx, d, r); err != nil {
								t.Error(err)
							}
							if r.Outcome == Unknown { // 5 saniye beklemeyelim
								run(`UPDATE messages SET next_attempt_at = now() - interval '1 minute' WHERE id = $1`, d.ID)
							}
						})
					}
				}
			})
		}
	}
	for ctx.Err() == nil && count(t, pool, `messages WHERE status IN ('pending', 'sending')`) > 0 {
		// Bu test hızı ölçmez, ölen worker'ın 15 saniyelik slotu da beklenmez.
		run(`UPDATE rate_slots SET free_at = now() - interval '1 minute' WHERE free_at > now()`)
		time.Sleep(20 * time.Millisecond)
	}
	timedOut := ctx.Err() != nil
	stop()
	wg.Wait()
	if timedOut {
		t.Fatal("kuyruk 20 saniyede boşalmadı")
	}
	if n := count(t, pool, `messages WHERE status = 'sent'`); n != 2*users-users/10 {
		t.Errorf("%d mesaj gitti", n)
	}
	if n := count(t, pool, `messages WHERE status = 'skipped' AND claim_no = 0`); n != users/10 {
		t.Errorf("%d mesaj izinsiz kapandı", n)
	}
	var recorded int
	if err := pool.QueryRow(t.Context(), `SELECT sum(claim_no) FROM messages`).Scan(&recorded); err != nil || recorded != claims {
		t.Errorf("kayıtlı deneme %d, yapılan %d, %v", recorded, claims, err)
	}
	if n := count(t, pool, `messages WHERE maybe_accepted AND claim_no = 2 AND attempts = 2`); n == 0 {
		t.Error("yarım kalan deneme hiç denenmedi")
	}
}
