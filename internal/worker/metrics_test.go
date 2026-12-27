package worker

import (
	"context"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"
)

// attempted yapılan iş sırasında artan deneme sayılarını döner.
func attempted(work func()) map[string]int64 {
	read := func() map[string]int64 {
		all := map[string]int64{}
		for _, channel := range []string{"sms", "email"} {
			for _, result := range []string{"sent", "rejected", "unknown", "unreachable", "throttled", "unsent"} {
				all[channel+" "+result] = Attempts.Value(channel, result)
			}
		}
		return all
	}
	before := read()
	work()
	after := read()
	maps.DeleteFunc(after, func(name string, n int64) bool { return n == before[name] })
	for name := range after {
		after[name] -= before[name]
	}
	return after
}

func TestAttemptsAreCountedByResult(t *testing.T) {
	pool, _ := setup(t, 40)
	// Kişi 1 reddedilir, 2'nin sonucu belirsiz kalır; ilk email 429 alır.
	throttled := make(chan struct{}, 1)
	throttled <- struct{}{}
	c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/email") {
			select {
			case <-throttled:
				reply429(w, "1")
			default:
			}
			return
		}
		switch {
		case strings.Contains(string(body), `"metin 1"`):
			w.WriteHeader(400)
		case strings.Contains(string(body), `"metin 2"`):
			w.WriteHeader(500)
		}
	}))
	got := attempted(func() {
		stop := start(t, pool, c.url, 2)
		wait(t, 15*time.Second, "mesajlar bitmedi", func() bool {
			return count(t, pool, `messages WHERE status = 'sent'`) == 78 && count(t, pool, `messages WHERE attempts = 1 AND last_error = 'http_500'`) == 1
		})
		stop()
	})
	want := map[string]int64{"sms sent": 38, "sms rejected": 1, "sms unknown": 1, "email sent": 40, "email throttled": 1}
	if !maps.Equal(got, want) {
		t.Errorf("sayılan %v, beklenen %v", got, want)
	}
}

// Provider'a hiç ulaşmayan denemeler: kapalı port ve gönderilmeden kapanan worker.
func TestAttemptsWithoutRequestAreCounted(t *testing.T) {
	pool, _ := setup(t, 1)
	got := attempted(func() {
		stop := start(t, pool, "http://127.0.0.1:1", 1)
		wait(t, 10*time.Second, "kapalı provider denenmedi", func() bool {
			return count(t, pool, `messages WHERE last_error = 'unreachable'`) == 2
		})
		stop()
	})
	if want := map[string]int64{"sms unreachable": 1, "email unreachable": 1}; !maps.Equal(got, want) {
		t.Errorf("kapalı port: sayılan %v, beklenen %v", got, want)
	}

	pool, _ = setup(t, 1)
	config := pool.Config()
	config.MaxConns = 1
	busy := poolWith(t, config)
	conn, err := busy.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got = attempted(func() {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { Run(ctx, busy, "http://127.0.0.1:1"); close(done) }()
		time.Sleep(500 * time.Millisecond) // iki kanalın alma sorgusu da bağlantı bekliyor
		cancel()
		conn.Release()
		<-done
	})
	if want := map[string]int64{"sms unsent": 1, "email unsent": 1}; !maps.Equal(got, want) {
		t.Errorf("kapanma: sayılan %v, beklenen %v", got, want)
	}
}
