package worker

import (
	"io"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// arrivals provider'a gelen isteklerin kanala göre geliş anlarıdır. Süreler monotoniktir.
type arrivals struct {
	mu sync.Mutex
	at map[string][]time.Time
}

func (a *arrivals) add(r *http.Request) (n int, sms bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	channel := strings.TrimPrefix(r.URL.Path, "/messages/")
	if a.at == nil {
		a.at = map[string][]time.Time{}
	}
	a.at[channel] = append(a.at[channel], time.Now())
	return len(a.at[channel]), channel == "sms"
}

func (a *arrivals) between(channel string, from, to time.Time) (n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, at := range a.at[channel] {
		if at.After(from) && at.Before(to) {
			n++
		}
	}
	return n
}

func (a *arrivals) first(channel string, after time.Time) time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, at := range a.at[channel] {
		if at.After(after) {
			return at
		}
	}
	return time.Time{}
}

// mostPerSecond herhangi bir 1 saniyede gelen en fazla istektir.
func (a *arrivals) mostPerSecond(channel string) (most int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	at := slices.SortedFunc(slices.Values(a.at[channel]), time.Time.Compare)
	for i, from := 0, 0; i < len(at); i++ {
		for at[i].Sub(at[from]) >= time.Second {
			from++
		}
		most = max(most, i-from+1)
	}
	return most
}

func reply429(w http.ResponseWriter, retryAfter string) {
	w.Header().Set("Retry-After", retryAfter)
	w.WriteHeader(http.StatusTooManyRequests)
}

// Provider üç worker'dan yalnızca birine 429 döner. Üçünün de SMS'i durur, email sürer; kanal açılınca
// hız sınırı aşılmaz.
func TestOneThrottleStopsAllWorkers(t *testing.T) {
	const users, retryAfter = 700, 4 * time.Second
	pool, _ := setup(t, users)
	var a arrivals
	var mu sync.Mutex
	sent := map[int]int{} // worker'a göre SMS
	var throttled time.Time
	for i := range 3 {
		c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			n, sms := a.add(r)
			if !sms {
				return
			}
			time.Sleep(rand.N(300 * time.Millisecond)) // slotlar birlikte boşalırsa hepsini tek worker alabilir
			mu.Lock()
			defer mu.Unlock()
			sent[i]++
			if throttled.IsZero() && n > 100 && len(sent) == 3 {
				throttled = time.Now()
				reply429(w, "4")
			}
		}))
		start(t, pool, c.url, 1)
	}
	at := func() time.Time { mu.Lock(); defer mu.Unlock(); return throttled }
	wait(t, 20*time.Second, "429 dönmedi", func() bool { return !at().IsZero() })
	time.Sleep(time.Until(at().Add(2 * time.Second)))
	if n := count(t, pool, `rate_slots WHERE channel = 'sms' AND message_id IS NOT NULL`); n != 0 {
		t.Errorf("dururken %d slot dolu", n)
	}
	wait(t, 30*time.Second, "kanal açılınca bitmedi", allSent(t, pool))

	opened := a.first("sms", at().Add(500*time.Millisecond)).Sub(at())
	t.Logf("429'dan sonra yolda olan %d SMS, kanal %s sonra açıldı, worker'lar %v",
		a.between("sms", at(), at().Add(500*time.Millisecond)), opened, sent)
	if opened < retryAfter || opened > retryAfter+time.Second {
		t.Errorf("kanal %s sonra açıldı", opened)
	}
	if n := a.between("email", at().Add(500*time.Millisecond), at().Add(retryAfter)); n < 100 {
		t.Errorf("SMS dururken yalnızca %d email gitti", n)
	}
	for _, channel := range []string{"sms", "email"} {
		if most := a.mostPerSecond(channel); most > 100 {
			t.Errorf("%s: bir saniyede %d istek", channel, most)
		}
	}
	if n := count(t, pool, `messages WHERE attempts <> 1 OR maybe_accepted`); n != 0 {
		t.Errorf("%d mesajın hakkı düştü", n)
	}
	if n := count(t, pool, `messages WHERE claim_no = 2`); n != 1 {
		t.Errorf("%d mesaj iki kez alındı, beklenen 1", n)
	}
}

// 100 sonuç aynı anda yazılır; süreler karışık sıradadır, en uzunu kalır.
func TestThrottlesAtOnceKeepLongest(t *testing.T) {
	pool, q := setup(t, 101)
	d := claim(t, q, "sms", 100)
	var wg sync.WaitGroup
	began := time.Now()
	for i := range d {
		wg.Go(func() {
			seconds := time.Duration((i*37)%100 + 1) // 1-100, her biri bir kez
			if err := q.record(t.Context(), d[i], Result{Outcome: Throttled, RetryAfter: seconds * time.Second, Error: "http_429"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if took := time.Since(began); took > dbTimeout {
		t.Errorf("yazma %s sürdü", took)
	}
	if n := count(t, pool, `messages WHERE channel = 'sms' AND status = 'pending' AND attempts = 0 AND NOT maybe_accepted
		AND next_attempt_at < clock_timestamp() + interval '3 s'`); n != 101 {
		t.Errorf("%d mesaj beklemeden sırada, beklenen 101", n)
	}
	expectPause(t, pool, "sms", 100)
	if n := count(t, pool, `channels WHERE channel = 'email' AND paused_until IS NULL`); n != 1 {
		t.Error("email de durdu")
	}
}

// expectPause veritabanındaki kalan süreye bakar. Pay, Docker Desktop'taki saat atlaması içindir.
func expectPause(t *testing.T, pool *pgxpool.Pool, channel string, seconds float64) {
	t.Helper()
	var left float64
	if err := pool.QueryRow(t.Context(), `SELECT extract(epoch FROM paused_until - clock_timestamp())::float8 FROM channels
		WHERE channel = $1`, channel).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left < seconds-5 || left > seconds+3 {
		t.Errorf("%s %.1f sn duruyor, beklenen %.0f", channel, left, seconds)
	}
}

// Kısa süre uzun duraklamayı ne veritabanında ne de worker'ın kendisinde kısaltır. En uzun süre 24 saattir.
func TestPauseNeverGetsShorter(t *testing.T) {
	pool, q := setup(t, 3)
	d := claim(t, q, "sms", 3)
	for i, seconds := range []time.Duration{60, 1, 24 * 3600} {
		if err := q.record(t.Context(), d[i], Result{Outcome: Throttled, RetryAfter: seconds * time.Second}); err != nil {
			t.Fatal(err)
		}
		expectPause(t, pool, "sms", []float64{60, 60, 24 * 3600}[i])
		if left := time.Until(q.pauses["sms"].until).Seconds(); left < []float64{59, 58, 24*3600 - 1}[i] {
			t.Errorf("worker'da %.1f sn kaldı", left)
		}
	}
	other := NewQueue(pool)
	claim(t, other, "sms", 0)
	if left := time.Until(other.pauses["sms"].until); left < 24*time.Hour-5*time.Second {
		t.Errorf("diğer worker'da %s kaldı", left)
	}
}

// Dururken mesaj alınmaz ve slot kilitlenmez, ama gönderilmeyecek mesajlar kapanır. Diğer kanal sürer.
func TestPausedChannelIsStillCleaned(t *testing.T) {
	pool, q := setup(t, 4)
	exec(t, pool, `UPDATE channels SET paused_until = now() + interval '1 minute' WHERE channel = 'sms'`)
	exec(t, pool, `UPDATE messages SET deadline_at = now() - interval '1 minute' WHERE user_id IN (1, 2)`)
	exec(t, pool, `UPDATE messages SET maybe_accepted = true WHERE user_id = 2`)
	exec(t, pool, `UPDATE users SET sms_consent = false WHERE id = 3`)
	claim(t, q, "sms", 0)
	cleanup(t, q)
	claim(t, q, "sms", 0)
	for id, want := range map[int]string{1: "failed", 2: "uncertain", 3: "skipped", 4: "pending"} {
		if n := count(t, pool, `messages WHERE channel = 'sms' AND user_id = $1 AND status = $2 AND claim_no = 0`, id, want); n != 1 {
			t.Errorf("%d. kişinin SMS'i %s değil", id, want)
		}
	}
	if n := count(t, pool, `rate_slots WHERE channel = 'sms' AND message_id IS NULL AND free_at < now()`); n != 100 {
		t.Errorf("%d slot boş, beklenen 100", n)
	}
	claim(t, q, "email", 2)
}

// 429 veritabanına yazılamazsa onu alan worker yine de durur, süre bitince sürer.
func TestThrottleHoldsWithoutDatabase(t *testing.T) {
	pool, q := setup(t, 2)
	exec(t, pool, `UPDATE messages SET next_attempt_at = now() + interval '1 hour' WHERE user_id = 2`)
	d := claim(t, q, "sms", 1)[0]
	exec(t, pool, `UPDATE messages SET next_attempt_at = now() - interval '1 minute' WHERE user_id = 2`)
	exec(t, pool, `ALTER TABLE channels ADD CONSTRAINT broken CHECK (paused_until IS NULL)`)
	received := time.Now()
	if err := q.record(t.Context(), d, Result{Outcome: Throttled, RetryAfter: 2 * time.Second}); err == nil {
		t.Fatal("yazma başarılı oldu")
	}
	if r := message(t, pool, d.ID); r.Status != "sending" { // ikisi tek ifadedir
		t.Errorf("mesaj = %+v", r)
	}
	for {
		deliveries, err := q.Claim(t.Context(), "sms")
		if err != nil {
			t.Fatal(err)
		}
		waited := time.Since(received)
		if len(deliveries) == 1 {
			if waited < 2*time.Second {
				t.Errorf("kanal %s sonra açıldı", waited)
			}
			return
		}
		if waited > 4*time.Second {
			t.Fatal("süre bitince de alınmadı")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// shiftableClock now() ve clock_timestamp() yerine kaydırılabilen bir saat koyar ve onu kullanan havuzu döner.
func shiftableClock(t *testing.T, pool *pgxpool.Pool) (*pgxpool.Pool, func(shift string)) {
	t.Helper()
	exec(t, pool, `
		CREATE TABLE clock (shift interval);
		INSERT INTO clock VALUES ('0');
		CREATE FUNCTION public.now() RETURNS timestamptz STABLE LANGUAGE sql AS 'SELECT pg_catalog.now() + shift FROM public.clock';
		CREATE FUNCTION public.clock_timestamp() RETURNS timestamptz VOLATILE LANGUAGE sql AS 'SELECT pg_catalog.clock_timestamp() + shift FROM public.clock'`)
	config := pool.Config()
	config.ConnConfig.RuntimeParams["search_path"] = "public, pg_catalog"
	return poolWith(t, config), func(shift string) { exec(t, pool, `UPDATE clock SET shift = $1::text::interval`, shift) }
}

// Duraklama sırasında veritabanının saati atlar. Kanal erken açılmaz; geri atlamada en çok atlama kadar geç açılır.
func TestClockJumpsDuringPause(t *testing.T) {
	const retryAfter = 3 * time.Second
	for _, tt := range []struct {
		name, shift, then string
		latest            time.Duration
	}{
		{"ileri", "3 s", "3 s", retryAfter + time.Second},
		{"geri", "-3 s", "-3 s", retryAfter + 3*time.Second + time.Second},
		{"kısa süre geri, sonra düzelir", "-1 hour", "0", retryAfter + time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			real, _ := setup(t, 20)
			pool, jump := shiftableClock(t, real)
			var a arrivals
			var once sync.Once
			throttled := make(chan time.Time, 1)
			c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, sms := a.add(r); sms {
					once.Do(func() { throttled <- time.Now(); reply429(w, "3") })
				}
			}))
			start(t, pool, c.url, 2)
			at := <-throttled
			time.Sleep(time.Second)
			jump(tt.shift)
			time.Sleep(500 * time.Millisecond)
			jump(tt.then)
			wait(t, 15*time.Second, "kanal açılmadı", allSent(t, pool))
			opened := a.first("sms", at.Add(500*time.Millisecond)).Sub(at)
			t.Logf("kanal %s sonra açıldı", opened)
			if opened < retryAfter || opened > tt.latest {
				t.Errorf("kanal %s sonra açıldı, beklenen %s-%s", opened, retryAfter, tt.latest)
			}
		})
	}
}

// Duraklama sırasında başlayan worker da bekler. Pay, Docker Desktop'taki saat atlaması içindir.
func TestWorkerStartedDuringPauseWaits(t *testing.T) {
	pool, _ := setup(t, 5)
	p, c, _ := mockProvider(t)
	exec(t, pool, `UPDATE channels SET paused_until = clock_timestamp() + interval '6 s' WHERE channel = 'sms'`)
	start(t, pool, c.url, 1)
	time.Sleep(3 * time.Second)
	expectStats(t, p, "sms", 0, 0, 0)
	expectStats(t, p, "email", 5, 5, 0)
	wait(t, 10*time.Second, "kanal açılmadı", allSent(t, pool))
	expectStats(t, p, "sms", 5, 5, 0)
}

func TestStopDuringPause(t *testing.T) {
	pool, _ := setup(t, 5)
	c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reply429(w, "3600") }))
	stop := start(t, pool, c.url, 1)
	wait(t, 10*time.Second, "429 yazılmadı", func() bool {
		return count(t, pool, `messages WHERE last_error = 'http_429' AND status = 'pending'`) == 10
	})
	time.Sleep(1500 * time.Millisecond) // slotların boşalma beklemesi de bitsin
	if took := stop(); took > 500*time.Millisecond {
		t.Errorf("kapanma %s sürdü", took)
	}
	expectNothingHeld(t, pool)
	if n := count(t, pool, `messages WHERE status = 'pending' AND claim_no = 1 AND attempts = 0`); n != 10 {
		t.Errorf("%d mesaj temiz bekliyor, beklenen 10", n)
	}
}
