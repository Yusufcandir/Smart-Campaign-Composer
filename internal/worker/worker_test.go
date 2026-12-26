package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	osexec "os/exec"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/provider"
)

// start ayrı havuzları olan n worker çalıştırır. stop kapanma sinyali verip hepsini bekler.
func start(t *testing.T, pool *pgxpool.Pool, url string, n int) (stop func() time.Duration) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for range n {
		own := smallPool(t, pool)
		wg.Go(func() { Run(ctx, own, url) })
	}
	stop = func() time.Duration {
		began := time.Now()
		cancel()
		wg.Wait()
		return time.Since(began)
	}
	t.Cleanup(func() { stop() })
	return stop
}

// wait koşul sağlanana kadar bekler.
func wait(t *testing.T, limit time.Duration, what string, done func() bool) {
	t.Helper()
	for began := time.Now(); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Since(began) > limit {
			t.Fatalf("%s içinde olmadı: %s", limit, what)
		}
	}
}

func allSent(t *testing.T, pool *pgxpool.Pool) func() bool {
	return func() bool { return count(t, pool, `messages WHERE status <> 'sent'`) == 0 }
}

func expectNothingHeld(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if n := count(t, pool, `messages WHERE status = 'sending'`); n != 0 {
		t.Errorf("%d mesaj sending durumunda kaldı", n)
	}
	if n := count(t, pool, `rate_slots WHERE message_id IS NOT NULL OR free_at > now()`); n != 0 {
		t.Errorf("%d slot dolu kaldı", n)
	}
}

// Provider gecikmesizdir: slotlar en hızlı döner, sınır en çok burada zorlanır.
func TestThreeWorkersFinishQueueWithinLimit(t *testing.T) {
	const users = 300
	pool, _ := setup(t, users)
	p, c, _ := mockProvider(t)
	began := time.Now()
	stop := start(t, pool, c.url, 3)
	wait(t, 30*time.Second, "bütün mesajlar gitmedi", allSent(t, pool))
	speed := users / time.Since(began).Seconds()
	stop()
	expectNothingHeld(t, pool)
	for _, channel := range []string{"sms", "email"} {
		expectStats(t, p, channel, users, users, 0)
		most := p.Stats()[channel].MaxPerSecond
		t.Logf("%s: ortalama %.0f/sn, bir saniyede en çok %d", channel, speed, most)
		if most > 100 {
			t.Errorf("%s: bir saniyede %d istek", channel, most)
		}
	}
	if speed < 50 {
		t.Errorf("ortalama hız %.0f/sn", speed)
	}
	if n := count(t, pool, `messages WHERE claim_no <> 1 OR attempts <> 1`); n != 0 {
		t.Errorf("%d mesaj birden fazla denendi", n)
	}
}

// Bir kanalın provider'ı yanıt vermezken diğer kanal beklemez.
func TestChannelsDoNotWaitForEachOther(t *testing.T) {
	pool, _ := setup(t, 150)
	release := make(chan struct{})
	c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sms") {
			<-release
		}
	}))
	start(t, pool, c.url, 1)
	t.Cleanup(func() { close(release) }) // kapanmadan önce
	began := time.Now()
	wait(t, sendTimeout, "email SMS'i bekledi", func() bool {
		return count(t, pool, `messages WHERE channel = 'email' AND status = 'sent'`) == 150
	})
	t.Logf("150 email %s sürdü", time.Since(began))
	if n := count(t, pool, `messages WHERE channel = 'sms' AND status = 'sending'`); n != 100 {
		t.Errorf("yolda %d SMS var, beklenen 100", n)
	}
}

// TestWorkerProcess test değildir: aşağıdaki testin öldürdüğü ayrı worker sürecidir.
func TestWorkerProcess(t *testing.T) {
	url := os.Getenv("WORKER_PROCESS_PROVIDER")
	if url == "" {
		return
	}
	config, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.Database = os.Getenv("WORKER_PROCESS_DATABASE")
	Run(t.Context(), poolWith(t, config), url)
}

// Worker, provider mesajı kabul ettikten sonra ama yanıt gelmeden ölür.
func TestKilledWorkerIsReplaced(t *testing.T) {
	pool, _ := setup(t, 1)
	database := pool.Config().ConnConfig.Database
	p, c, _ := mockProvider(t, provider.Behavior{Delay: time.Minute}, provider.Behavior{Delay: time.Minute})
	cmd := osexec.Command(os.Args[0], "-test.run=^TestWorkerProcess$")
	cmd.Env = append(os.Environ(), "WORKER_PROCESS_PROVIDER="+c.url, "WORKER_PROCESS_DATABASE="+database)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	accepted := func() bool { return p.Stats()["sms"].Accepted+p.Stats()["email"].Accepted == 2 }
	for began := time.Now(); !accepted() && time.Since(began) < 10*time.Second; {
		time.Sleep(5 * time.Millisecond)
	}
	cmd.Process.Kill()
	cmd.Wait()
	if !accepted() {
		t.Fatal("ilk worker mesajları göndermedi")
	}
	if n := count(t, pool, `messages WHERE status = 'sending'`); n != 2 {
		t.Fatalf("%d mesaj yarım kaldı, beklenen 2", n)
	}

	start(t, pool, c.url, 1)
	time.Sleep(300 * time.Millisecond)
	if n := count(t, pool, `messages WHERE claim_no > 1`); n != 0 {
		t.Errorf("lease dolmadan %d mesaj alındı", n)
	}
	exec(t, pool, `UPDATE messages SET lease_until = now() - interval '1 minute' WHERE claim_no = 1 AND status = 'sending'`)
	wait(t, 10*time.Second, "ikinci worker bitirmedi", allSent(t, pool))
	expectStats(t, p, "sms", 2, 1, 1)
	expectStats(t, p, "email", 2, 1, 1)
}

// Kapanınca yoldaki istekler biter, kalan mesajlar kuyrukta sırasını bekler.
func TestStopUnderLoad(t *testing.T) {
	const users = 250
	pool, _ := setup(t, users)
	p := provider.New(func() provider.Behavior {
		return provider.Behavior{Delay: 50*time.Millisecond + rand.N(400*time.Millisecond)}
	})
	mux := http.NewServeMux()
	p.Register(mux)
	c, _ := serve(t, mux)
	stop := start(t, pool, c.url, 3)
	wait(t, 10*time.Second, "gönderim başlamadı", func() bool { return p.Stats()["sms"].Accepted > 120 })
	took := stop()
	t.Logf("kapanma %s sürdü", took)
	if took > sendTimeout+finishTimeout {
		t.Errorf("kapanma %s sürdü", took)
	}
	expectNothingHeld(t, pool)
	sent := count(t, pool, `messages WHERE status = 'sent'`)
	if s := p.Stats(); sent != s["sms"].Accepted+s["email"].Accepted || sent == 2*users {
		t.Errorf("%d mesaj gitti, provider %+v kabul etti", sent, s)
	}
	if n := count(t, pool, `messages WHERE status = 'pending' AND NOT maybe_accepted AND attempts = 0`); n != 2*users-sent {
		t.Errorf("%d mesaj temiz bekliyor, beklenen %d", n, 2*users-sent)
	}

	start(t, pool, c.url, 1)
	wait(t, 30*time.Second, "kalan mesajlar gitmedi", allSent(t, pool))
	expectStats(t, p, "sms", users, users, 0)
	expectStats(t, p, "email", users, users, 0)
}

// Sinyal alma sürerken gelirse sorgu iptal edilmez; alınan mesaj gönderilmeden geri konur.
func TestStopDuringClaim(t *testing.T) {
	pool, _ := setup(t, 1)
	p, c, _ := mockProvider(t)
	config := pool.Config()
	config.MaxConns = 1
	busy := poolWith(t, config)
	conn, err := busy.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { Run(ctx, busy, c.url); close(done) }()
	time.Sleep(500 * time.Millisecond) // iki kanalın alma sorgusu da bağlantı bekliyor
	cancel()
	conn.Release()
	<-done
	expectNothingHeld(t, pool)
	expectStats(t, p, "sms", 0, 0, 0)
	expectStats(t, p, "email", 0, 0, 0)
	if n := count(t, pool, `messages WHERE status = 'pending' AND claim_no = 1 AND attempts = 0 AND NOT maybe_accepted AND last_error = 'shutdown'`); n != 2 {
		t.Errorf("%d mesaj kuyruğa döndü, beklenen 2", n)
	}
}

// reopen kapalı porttaki provider'ı açar.
func reopen(t *testing.T, address string) *provider.Server {
	t.Helper()
	p := provider.New(func() provider.Behavior { return provider.Behavior{} })
	mux := http.NewServeMux()
	p.Register(mux)
	ln, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(mux)
	server.Listener.Close()
	server.Listener = ln
	server.Start()
	t.Cleanup(server.Close)
	return p
}

func TestWorkerWaitsForProvider(t *testing.T) {
	pool, _ := setup(t, 20)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := ln.Addr().String()
	ln.Close()
	start(t, pool, "http://"+address, 1)
	wait(t, 10*time.Second, "kapalı provider denenmedi", func() bool {
		return count(t, pool, `messages WHERE last_error = 'unreachable' AND status = 'pending' AND attempts = 0`) == 40
	})

	p := reopen(t, address)
	wait(t, 20*time.Second, "provider açılınca gitmedi", allSent(t, pool))
	expectStats(t, p, "sms", 20, 20, 0)
	expectStats(t, p, "email", 20, 20, 0)
}

// Alma sorgusu hata verdiği sürece worker çalışmayı sürdürür. Temizlik de yeniden denenir.
func TestWorkerSurvivesDatabaseErrors(t *testing.T) {
	pool, _ := setup(t, 5)
	p, c, _ := mockProvider(t)
	exec(t, pool, `ALTER TABLE messages RENAME TO hidden`)
	start(t, pool, c.url, 1)
	time.Sleep(1500 * time.Millisecond)
	exec(t, pool, `UPDATE users SET sms_consent = false WHERE id = 1`)
	exec(t, pool, `ALTER TABLE hidden RENAME TO messages`)
	wait(t, 10*time.Second, "veritabanı düzelince gitmedi", func() bool {
		return count(t, pool, `messages WHERE status = 'sent'`) == 9 && count(t, pool, `messages WHERE status = 'skipped'`) == 1
	})
	expectStats(t, p, "sms", 4, 4, 0)
}

// Süren hata 30 saniyede bir satır olur, satırda yalnızca türü ve sayısı vardır.
func TestRepeatedErrorsAreLoggedOnce(t *testing.T) {
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&out, nil)))
	defer slog.SetDefault(old)
	synctest.Test(t, func(t *testing.T) {
		var errs errorLog
		for range 65 {
			for range 100 {
				errs.add("send", "unreachable")
			}
			errs.add("claim", "timeout")
			time.Sleep(time.Second)
		}
	})
	counts := map[string][]int{}
	for line := range strings.Lines(out.String()) {
		var l struct {
			Msg, Step, Error string
			Count            int
		}
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatal(err)
		}
		counts[l.Step+" "+l.Error] = append(counts[l.Step+" "+l.Error], l.Count)
	}
	if got := counts["send unreachable"]; len(got) != 3 || got[0] != 1 || got[1] != 3000 || got[2] != 3000 {
		t.Errorf("send satırları = %v", got)
	}
	if got := counts["claim timeout"]; len(got) != 3 || got[0] != 1 || got[1] != 30 {
		t.Errorf("claim satırları = %v", got)
	}
}

// Bozuk Retry-After ayrı bir satırdır; değeri yazılmaz, her 429 için de tekrarlanmaz.
func TestBadRetryAfterIsLoggedOnce(t *testing.T) {
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	pool, _ := setup(t, 20)
	c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sms") {
			w.Header().Set("Retry-After", "gizli-deger")
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	stop := start(t, pool, c.url, 1)
	wait(t, 10*time.Second, "429 yazılmadı", func() bool {
		return count(t, pool, `messages WHERE last_error = 'http_429'`) == 40
	})
	stop()
	for _, want := range []string{"step=retry_after error=invalid", "step=retry_after error=missing"} {
		if n := strings.Count(out.String(), want); n != 1 {
			t.Errorf("%q %d kez yazıldı", want, n)
		}
	}
	if strings.Contains(out.String(), "gizli") {
		t.Errorf("header'ın değeri log'da:\n%s", out.String())
	}
}
