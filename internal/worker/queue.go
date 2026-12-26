// Package worker onaylanan mesajları kuyruktan hız sınırına uyarak alır ve sonuçlarını yazar.
package worker

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	lease     = 15 * time.Second // dolunca mesajı başka bir worker alabilir
	slotRest  = time.Second      // slot sonuçtan sonra bu kadar boş kalır
	dbTimeout = 2 * time.Second
	// Alma başlamadan önce işler ve isteği de kapsar; lease'ten kısa olmalıdır.
	sendTimeout = 5 * time.Second
	// Sonuç, bekleme ve boşaltma. sendTimeout ile birlikte compose'daki 10 saniyeye sığar.
	finishTimeout = 3 * time.Second

	maxAttempts = 5
	// Bağlantı kurulamayınca. Hak düşmez.
	retryDelay = 5 * time.Second
)

// backoff belirsiz biten 1., 2., 3. ve 4. denemeden sonraki beklemedir; toplamı yaklaşık 7 dakika.
var backoff = [maxAttempts - 1]time.Duration{5 * time.Second, 20 * time.Second, 80 * time.Second, 320 * time.Second}

// Delivery mesajın tek bir gönderim denemesidir.
type Delivery struct {
	ID          string // Idempotency-Key, denemeler arasında değişmez
	ClaimNo     int
	Attempt     int // hak düşüren kaçıncı deneme, bu dahil
	Channel     string
	Destination string
	Subject     string // SMS'te boş
	Body        string

	deadline time.Time // monotonik saatle; dolduysa istek gönderilmez
}

// Outcome bir denemenin nasıl bittiğidir.
type Outcome int

const (
	Sent        Outcome = iota
	Rejected            // kesin ret, tekrar denenmez
	Unknown             // provider kabul etmiş olabilir
	Unreachable         // bağlantı kurulamadı, mesaj kesin gitmedi ve deneme hakkı harcanmaz
	Throttled           // 429, mesaj kesin gitmedi ve deneme hakkı harcanmaz; bütün kanal durur
	Unsent              // istek hiç çıkmadı, deneme hakkı harcanmaz
)

// Result denemenin sonucudur. Error yalnızca hatanın türüdür; adres veya metin içermez.
type Result struct {
	Outcome    Outcome
	ProviderID string
	Error      string
	// Yalnızca 429'da: kanalın ne kadar duracağı.
	RetryAfter time.Duration
	// Retry-After neden kullanılamadı: "missing" veya "invalid". Header'ın değerini içermez.
	RetryAfterError string
}

// Queue veritabanındaki kuyruktur. Birden fazla worker aynı anda kullanabilir: Claim ve Cleanup
// başkasının kilitlediği satırı beklemez, atlar.
type Queue struct {
	pool   *pgxpool.Pool
	random func() float64 // [0, 1); testler sabitler

	mu     sync.Mutex
	pauses map[string]pause // kanal adıyla
}

// pause kanalın bu worker'daki duraklamasıdır. Veritabanının duvar saati ileri atlarsa paused_until
// erken geçmiş olur; until monotonik olduğu için kanal yine de zamanında açılır.
type pause struct {
	until time.Time
	seen  time.Time // hesaba katılmış son paused_until
}

func NewQueue(pool *pgxpool.Pool) *Queue {
	return &Queue{pool: pool, random: rand.Float64, pauses: map[string]pause{}}
}

// hold kanalı bu worker'da en az d kadar durdurur. Süren duraklama kısalmaz.
func (q *Queue) hold(channel string, d time.Duration, seen *time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	p := q.pauses[channel]
	if seen != nil {
		// Aynı değerin kalan süresi yeniden hesaplanmaz, saat atladıysa yanlış çıkardı.
		if seen.Equal(p.seen) {
			return
		}
		p.seen = *seen
	}
	if until := time.Now().Add(d); until.After(p.until) {
		p.until = until
	}
	q.pauses[channel] = p
}

func (q *Queue) held(channel string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return time.Now().Before(q.pauses[channel].until)
}

// detached kapanma sinyalinden ve HTTP süresinden bağımsız, kısa bir süre verir. Yarıda iptal
// edilen sorgu veritabanında yine de tamamlanmış olabilir, sonuç da yazılmadan kaybolurdu.
func detached(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), d)
}

// Claim boş slot sayısı kadar sırası gelmiş mesajı slotlarıyla birlikte alır. İzni geri çekilen
// ve süresi dolan mesajı atlar; onları Cleanup kapatır, slot harcamazlar.
//
// Karşılaştırmalar now() ile yapılır, clock_timestamp() indeksle kullanılamaz. Bekleyen mesaj
// yoksa slotlar da kilitlenmez, yoksa boş kuyruk her sorguda 100 satır yazardı.
//
// Kanal bu worker'da veya veritabanında duruyorsa hiçbir şey almaz. Sorgu yine de çalışır: başka bir
// worker'ın yazdığı duraklama böyle görülür.
func (q *Queue) Claim(ctx context.Context, channel string) ([]Delivery, error) {
	deadline := time.Now().Add(sendTimeout)
	ctx, cancel := detached(ctx, dbTimeout)
	defer cancel()
	rows, _ := q.pool.Query(ctx, `
		WITH free AS (
			SELECT slot_no FROM rate_slots
			WHERE channel = $1 AND free_at <= now() AND NOT $3
				AND NOT EXISTS (SELECT FROM channels WHERE channel = $1 AND paused_until > now()) AND EXISTS (
				SELECT FROM messages WHERE channel = $1 AND status = 'pending' AND next_attempt_at <= now())
			ORDER BY slot_no FOR UPDATE SKIP LOCKED
		), due AS (
			SELECT m.id FROM messages m JOIN users u ON u.id = m.user_id
			WHERE m.channel = $1 AND m.status = 'pending' AND m.next_attempt_at <= now() AND m.deadline_at > now()
				AND CASE m.channel WHEN 'sms' THEN u.sms_consent ELSE u.email_consent END
			ORDER BY m.next_attempt_at LIMIT (SELECT count(*) FROM free)
			FOR UPDATE OF m SKIP LOCKED
		), pairs AS (
			SELECT id, slot_no
			FROM (SELECT id, row_number() OVER () AS n FROM due) d
			JOIN (SELECT slot_no, row_number() OVER () AS n FROM free) f USING (n)
		), claimed AS (
			UPDATE messages m SET status = 'sending', attempts = attempts + 1, claim_no = claim_no + 1,
				lease_until = clock_timestamp() + $2::interval
			FROM pairs WHERE m.id = pairs.id
			RETURNING m.id, m.claim_no, m.attempts, m.channel, m.destination, m.subject, m.body, pairs.slot_no
		), taken AS (
			UPDATE rate_slots s SET free_at = clock_timestamp() + $2::interval, message_id = c.id, claim_no = c.claim_no
			FROM claimed c WHERE s.channel = c.channel AND s.slot_no = c.slot_no
		)
		SELECT ch.paused_until, ch.paused_until - clock_timestamp(), COALESCE(c.id::text, ''), COALESCE(c.claim_no, 0),
			COALESCE(c.attempts, 0), ch.channel, COALESCE(c.destination, ''), COALESCE(c.subject, ''), COALESCE(c.body, '')
		FROM channels ch LEFT JOIN claimed c ON true WHERE ch.channel = $1`, channel, lease, q.held(channel))
	// Mesaj alınmasa da tek satır gelir, içinde yalnızca duraklama vardır.
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
		Paused *time.Time
		Left   *time.Duration
		Delivery
	}])
	var deliveries []Delivery
	for _, f := range found {
		if f.Paused != nil {
			q.hold(channel, *f.Left, f.Paused)
		}
		if f.ID != "" {
			f.deadline = deadline
			deliveries = append(deliveries, f.Delivery)
		}
	}
	return deliveries, err
}

// Finish denemenin sonucunu hemen yazar, slotu bir saniye sonra boşaltır ve ancak o zaman döner.
//
// Saniye monotonik saatle ölçülür: veritabanının duvar saati ileri atlayabilir ve slot erken
// boşalırdı. Beklerken slot lease ile dolu kalır; worker ölürse veya boşaltma yazılamazsa slotu
// lease'in dolması kurtarır.
func (q *Queue) Finish(ctx context.Context, d Delivery, r Result) error {
	rested := time.After(slotRest)
	ctx, cancel := detached(ctx, finishTimeout)
	defer cancel()
	err := q.record(ctx, d, r)
	<-rested
	return errors.Join(err, q.release(ctx, d))
}

// release slotu boşaltır. Slot artık başka bir denemeninse değişmez. '-infinity' saat geri
// atlasa da geçmişte kalır.
func (q *Queue) release(ctx context.Context, d Delivery) error {
	_, err := q.pool.Exec(ctx, `
		UPDATE rate_slots SET free_at = '-infinity', message_id = NULL, claim_no = NULL
		WHERE channel = $1 AND message_id = $2 AND claim_no = $3`, d.Channel, d.ID, d.ClaimNo)
	return err
}

// record sonucu mesaja, 429'un süresini de kanala yazar. Mesajı bu arada başka bir deneme aldıysa
// mesaj değişmez, ama kanal yine durur.
func (q *Queue) record(ctx context.Context, d Delivery, r Result) error {
	ctx, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()
	status, maybe, refund := "pending", false, 0
	switch r.Outcome {
	case Sent:
		status = "sent"
	case Rejected:
		status = "failed"
	case Unknown:
		maybe = true
		if d.Attempt >= maxAttempts {
			status = "uncertain"
		}
	case Unreachable, Throttled, Unsent:
		refund = 1
	}
	if r.RetryAfter > 0 { // yazma başarısız olsa da bu worker durur
		q.hold(d.Channel, r.RetryAfter, nil)
	}
	_, err := q.pool.Exec(ctx, `
		WITH paused AS (
			UPDATE channels SET paused_until = GREATEST(paused_until, clock_timestamp() + $9::interval)
			WHERE channel = $10 AND $9::interval > '0'
		)
		UPDATE messages SET
			status = CASE WHEN $3 = 'failed' AND maybe_accepted THEN 'uncertain' ELSE $3 END,
			maybe_accepted = maybe_accepted OR $4,
			attempts = attempts - $5,
			next_attempt_at = clock_timestamp() + $6::interval,
			lease_until = NULL,
			finished_at = CASE WHEN $3 <> 'pending' THEN clock_timestamp() END,
			last_error = NULLIF($7, ''),
			provider_message_id = NULLIF($8, '')
		WHERE id = $1 AND claim_no = $2 AND status = 'sending'`,
		d.ID, d.ClaimNo, status, maybe, refund, q.delay(r.Outcome, d.Attempt), r.Error, r.ProviderID,
		r.RetryAfter, d.Channel)
	return err
}

// delay mesajın yeniden sıraya girmeden önceki beklemesidir. Yüzde 20 sapma, birlikte hata alan
// mesajların birlikte dönmesini önler.
func (q *Queue) delay(o Outcome, attempt int) time.Duration {
	jitter := func(d time.Duration) time.Duration { return time.Duration(float64(d) * (0.8 + 0.4*q.random())) }
	switch {
	case o == Unknown && attempt < maxAttempts:
		return jitter(backoff[attempt-1])
	case o == Unreachable:
		return jitter(retryDelay)
	}
	return 0
}

// Cleanup yarım kalan denemeleri kuyruğa geri koyar, gönderilmeyecek mesajları kapatır.
func (q *Queue) Cleanup(ctx context.Context) error {
	ctx, cancel := detached(ctx, dbTimeout)
	defer cancel()
	// Worker isteği gönderdikten sonra ölmüş olabilir; deneme hakkı geri verilmez.
	_, err := q.pool.Exec(ctx, `
		WITH expired AS (
			SELECT id FROM messages WHERE status = 'sending' AND lease_until <= now() FOR UPDATE SKIP LOCKED
		)
		UPDATE messages m SET maybe_accepted = true, lease_until = NULL,
			status = CASE WHEN attempts >= $1 THEN 'uncertain' ELSE 'pending' END,
			finished_at = CASE WHEN attempts >= $1 THEN clock_timestamp() END,
			next_attempt_at = clock_timestamp(), last_error = 'lease_expired'
		FROM expired WHERE m.id = expired.id`, maxAttempts)
	if err != nil {
		return err
	}
	_, err = q.pool.Exec(ctx, `
		WITH ended AS (
			SELECT m.id, m.deadline_at <= now() AS late
			FROM messages m JOIN users u ON u.id = m.user_id
			WHERE m.status = 'pending' AND (m.deadline_at <= now() OR m.next_attempt_at <= now()
				AND NOT CASE m.channel WHEN 'sms' THEN u.sms_consent ELSE u.email_consent END)
			FOR UPDATE OF m SKIP LOCKED
		)
		UPDATE messages m SET finished_at = clock_timestamp(),
			status = CASE WHEN maybe_accepted THEN 'uncertain' WHEN late THEN 'failed' ELSE 'skipped' END,
			last_error = CASE WHEN late THEN 'deadline' ELSE 'consent' END
		FROM ended WHERE m.id = ended.id`)
	return err
}
