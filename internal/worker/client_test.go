package worker

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/provider"
)

// serve handler'ı gerçek TCP üzerinden sunar, istemciyi ve açılan bağlantı sayısını döner.
func serve(t *testing.T, h http.Handler) (*Client, *atomic.Int32) {
	t.Helper()
	var opened atomic.Int32
	server := httptest.NewUnstartedServer(h)
	server.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			opened.Add(1)
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	c := NewClient(server.URL)
	t.Cleanup(c.transport.CloseIdleConnections)
	return c, &opened
}

// mockProvider davranışları sırayla verir, liste bitince kabul eder.
func mockProvider(t *testing.T, behaviors ...provider.Behavior) (*provider.Server, *Client, *atomic.Int32) {
	t.Helper()
	next := make(chan provider.Behavior, len(behaviors))
	for _, b := range behaviors {
		next <- b
	}
	p := provider.New(func() provider.Behavior {
		select {
		case b := <-next:
			return b
		default:
			return provider.Behavior{}
		}
	})
	mux := http.NewServeMux()
	p.Register(mux)
	c, opened := serve(t, mux)
	return p, c, opened
}

func sms(id string) Delivery {
	return Delivery{ID: id, Channel: "sms", Destination: "+900000000007", Body: "Merhaba Ali", deadline: time.Now().Add(sendTimeout)}
}

func expect(t *testing.T, got Result, outcome Outcome, kind string) {
	t.Helper()
	if got.Outcome != outcome || got.Error != kind || (got.ProviderID != "") != (outcome == Sent) {
		t.Errorf("sonuç = %+v, beklenen %d %q", got, outcome, kind)
	}
}

func expectStats(t *testing.T, p *provider.Server, channel string, received, accepted, duplicates int) {
	t.Helper()
	if s := p.Stats()[channel]; s.Received != received || s.Accepted != accepted || s.Duplicates != duplicates {
		t.Errorf("%s = %+v, beklenen %d istek, %d kabul, %d tekrar", channel, s, received, accepted, duplicates)
	}
}

func TestSendToProvider(t *testing.T) {
	p, c, opened := mockProvider(t, provider.Behavior{}, provider.Behavior{},
		provider.Behavior{Status: 500}, provider.Behavior{Status: 429, RetryAfter: "1"})
	expect(t, c.Send(sms("a")), Sent, "")
	email := sms("b")
	email.Channel, email.Destination, email.Subject = "email", "ali@example.com", "Konu"
	expect(t, c.Send(email), Sent, "")
	expect(t, c.Send(sms("c")), Unknown, "http_500")
	expect(t, c.Send(sms("c")), Throttled, "http_429")

	empty := sms("d")
	empty.Body = ""
	expect(t, c.Send(empty), Rejected, "http_400")
	changed := sms("a")
	changed.Body = "Başka metin"
	expect(t, c.Send(changed), Rejected, "http_422")

	expectStats(t, p, "sms", 5, 1, 0)
	expectStats(t, p, "email", 1, 1, 0)
	if n := opened.Load(); n != 1 { // hata yanıtları da bağlantıyı kapatmaz
		t.Errorf("%d bağlantı açıldı", n)
	}
}

// Yeniden kullanılan bağlantı kopunca Go isteği kendiliğinden tekrar göndermez.
func TestDroppedConnectionIsOneRequest(t *testing.T) {
	p, c, opened := mockProvider(t, provider.Behavior{}, provider.Behavior{Drop: true})
	expect(t, c.Send(sms("a")), Sent, "")
	expect(t, c.Send(sms("b")), Unknown, "connection_lost")
	if n := opened.Load(); n != 1 {
		t.Fatalf("bağlantı yeniden kullanılmadı, %d bağlantı", n)
	}
	expectStats(t, p, "sms", 2, 2, 0)
	expect(t, c.Send(sms("b")), Sent, "")
	expectStats(t, p, "sms", 3, 2, 1)
}

func TestSlowReplyIsUnknown(t *testing.T) {
	p, c, _ := mockProvider(t, provider.Behavior{Delay: 10 * time.Second})
	d := sms("a")
	d.deadline = time.Now().Add(time.Second)
	start := time.Now()
	expect(t, c.Send(d), Unknown, "timeout")
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("süre dolunca kesilmedi: %s", took)
	}
	expectStats(t, p, "sms", 1, 1, 0)
	expect(t, c.Send(sms("a")), Sent, "")
	expectStats(t, p, "sms", 2, 1, 1)
}

func TestExpiredDeliveryIsNotSent(t *testing.T) {
	p, c, opened := mockProvider(t)
	d := sms("a")
	d.deadline = time.Now()
	expect(t, c.Send(d), Unsent, "expired")
	expectStats(t, p, "sms", 0, 0, 0)
	if n := opened.Load(); n != 0 {
		t.Errorf("%d bağlantı açıldı", n)
	}
}

func TestClosedPortIsUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	expect(t, NewClient("http://"+ln.Addr().String()).Send(sms("a")), Unreachable, "unreachable")
	expect(t, NewClient("http://a b").Send(sms("a")), Unreachable, "invalid_url")
}

// Yanıt vermeyen bir adres gerçek ağda güvenilir biçimde üretilemez, bağlantı burada bekletilir.
func TestConnectTimeoutIsUnreachable(t *testing.T) {
	c := NewClient("http://provider.test")
	c.transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	d := sms("a")
	d.deadline = time.Now().Add(100 * time.Millisecond)
	expect(t, c.Send(d), Unreachable, "unreachable")
}

// Bağlantı kurulduysa provider isteği görmüş olabilir.
func TestConnectionLostBeforeReply(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	expect(t, NewClient("http://"+ln.Addr().String()).Send(sms("a")), Unknown, "connection_lost")
}

func TestStatusCodes(t *testing.T) {
	var status, received atomic.Int32
	c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		w.Header().Set("Location", "/baska")
		w.Header().Set("Retry-After", "7") // yalnızca 429'da okunur, 503'te de değil
		w.WriteHeader(int(status.Load()))
	}))
	codes := map[int]Outcome{
		301: Unknown, 302: Unknown, 303: Unknown, 304: Unknown, 307: Unknown, 308: Unknown,
		401: Rejected, 404: Rejected, 408: Rejected,
		500: Unknown, 503: Unknown, 600: Unknown,
	}
	for code, want := range codes {
		status.Store(int32(code))
		r := c.Send(sms("a"))
		expect(t, r, want, fmt.Sprintf("http_%d", code))
		if r.RetryAfter != 0 || r.RetryAfterError != "" {
			t.Errorf("%d: Retry-After okundu: %+v", code, r)
		}
	}
	if n := received.Load(); int(n) != len(codes) {
		t.Errorf("%d denemede %d istek geldi", len(codes), n)
	}
}

func TestRetryAfter(t *testing.T) {
	const day = 24 * time.Hour
	date := "Sat, 26 Dec 2026 10:00:00 GMT"
	now := time.Date(2026, 12, 26, 12, 0, 0, 500e6, time.UTC) // bizim saat 2 saat ileri
	tests := []struct {
		name    string
		values  []string
		date    string // yanıtın Date header'ı
		want    time.Duration
		problem string
	}{
		{"saniye", []string{"7"}, date, 7 * time.Second, ""},
		{"saniye, Date yok", []string{"7"}, "", 7 * time.Second, ""},
		{"boşluklu saniye", []string{" \t7 "}, date, 7 * time.Second, ""},
		{"baştaki sıfırlar", []string{"007"}, date, 7 * time.Second, ""},
		{"tarih", []string{"Sat, 26 Dec 2026 10:00:10 GMT"}, date, 11 * time.Second, ""},
		{"tarih, RFC 850", []string{"Saturday, 26-Dec-26 10:00:10 GMT"}, date, 11 * time.Second, ""},
		{"tarih, asctime", []string{"Sat Dec 26 10:00:10 2026"}, date, 11 * time.Second, ""},
		{"boşluklu tarih", []string{" Sat, 26 Dec 2026 10:00:10 GMT "}, date, 11 * time.Second, ""},
		{"Date de RFC 850", []string{"Sat, 26 Dec 2026 10:00:10 GMT"}, "Saturday, 26-Dec-26 10:00:00 GMT", 11 * time.Second, ""},
		{"Date yok, bizim saat", []string{"Sat, 26 Dec 2026 12:00:10 GMT"}, "", 10500 * time.Millisecond, ""},
		{"Date bozuk, bizim saat", []string{"Sat, 26 Dec 2026 12:00:10 GMT"}, "dün", 10500 * time.Millisecond, ""},
		{"yok", nil, date, 5 * time.Second, "missing"},
		{"boş", []string{""}, date, 5 * time.Second, "invalid"},
		{"metin", []string{"abc"}, date, 5 * time.Second, "invalid"},
		{"negatif", []string{"-5"}, date, 5 * time.Second, "invalid"},
		{"artı işaretli", []string{"+5"}, date, 5 * time.Second, "invalid"},
		{"birimli", []string{"5s"}, date, 5 * time.Second, "invalid"},
		{"ondalıklı", []string{"1.5"}, date, 5 * time.Second, "invalid"},
		{"arada boşluk", []string{"1 5"}, date, 5 * time.Second, "invalid"},
		{"ASCII olmayan rakam", []string{"٧"}, date, 5 * time.Second, "invalid"},
		{"olmayan tarih", []string{"Sat, 32 Dec 2026 10:00:10 GMT"}, date, 5 * time.Second, "invalid"},
		{"sıfır", []string{"0"}, date, time.Second, ""},
		{"geçmiş tarih", []string{"Sat, 26 Dec 2026 09:00:00 GMT"}, date, time.Second, ""},
		{"çok eski tarih", []string{"Mon, 01 Jan 0001 00:00:00 GMT"}, date, time.Second, ""},
		{"şu an", []string{date}, date, time.Second, ""},
		{"24 saat", []string{"86400"}, date, day, ""},
		{"24 saatten uzun", []string{"86401"}, date, day, ""},
		{"Duration'a sığmayan saniye", []string{"9223372037"}, date, day, ""},
		{"int64'e sığmayan", []string{"9223372036854775808"}, date, day, ""},
		{"uint64'e sığmayan", []string{"99999999999999999999999"}, date, day, ""},
		{"24 saatten uzak tarih", []string{"Sun, 27 Dec 2026 10:00:00 GMT"}, date, day, ""},
		{"çok uzak tarih", []string{"Fri, 31 Dec 9999 23:59:59 GMT"}, date, day, ""},
		{"iki kez, uzunu sonda", []string{"2", "9"}, date, 9 * time.Second, ""},
		{"iki kez, uzunu başta", []string{"9", "2"}, date, 9 * time.Second, ""},
		{"saniye ve tarih", []string{"2", "Sat, 26 Dec 2026 10:00:10 GMT"}, date, 11 * time.Second, ""},
		{"biri bozuk", []string{"abc", "9"}, date, 9 * time.Second, "invalid"},
		{"biri bozuk, diğeri kısa", []string{"2", "abc"}, date, 5 * time.Second, "invalid"},
	}
	for _, tt := range tests {
		h := http.Header{}
		for _, v := range tt.values {
			h.Add("Retry-After", v)
		}
		if tt.date != "" {
			h.Set("Date", tt.date)
		}
		if got, problem := retryAfter(h, now); got != tt.want || problem != tt.problem {
			t.Errorf("%s = %s %q, beklenen %s %q", tt.name, got, problem, tt.want, tt.problem)
		}
	}
}

// Mock provider'ın kendi ürettiği saniye ve tarihle: hesaplanan süre istenenden kısa çıkmaz.
func TestRetryAfterFromProvider(t *testing.T) {
	random := provider.Random(provider.Rates{Throttle: 1})
	var asked string
	p := provider.New(func() provider.Behavior {
		b := random()
		asked = b.RetryAfter
		return b
	})
	mux := http.NewServeMux()
	p.Register(mux)
	c, _ := serve(t, mux)
	seconds, dates := 0, 0
	for range 6 {
		r := c.Send(sms("a"))
		received := time.Now()
		expect(t, r, Throttled, "http_429")
		if n, err := strconv.Atoi(asked); err == nil {
			seconds++
			if r.RetryAfter != time.Duration(n)*time.Second {
				t.Errorf("%q = %s", asked, r.RetryAfter)
			}
			continue
		}
		dates++
		at, err := http.ParseTime(asked)
		if err != nil {
			t.Fatal(err)
		}
		// Provider 1-2 saniye ister; tarih yuvarlanınca ve pay eklenince en çok 4 saniye olur.
		if received.Add(r.RetryAfter).Before(at) || r.RetryAfter > 4*time.Second {
			t.Errorf("%q = %s, alındığı an %s", asked, r.RetryAfter, received.UTC())
		}
	}
	if seconds == 0 || dates == 0 {
		t.Errorf("%d saniye, %d tarih geldi", seconds, dates)
	}
}

// 2xx geldiyse yanıtın gövdesi ne olursa olsun mesaj gitmiştir.
func TestAcceptedWithBadBody(t *testing.T) {
	for name, tt := range map[string]struct {
		status int
		id     string
		reply  func(http.ResponseWriter)
	}{
		"201":         {201, "p1", func(w http.ResponseWriter) { io.WriteString(w, `{"id":"p1"}`) }},
		"boş":         {204, "", func(http.ResponseWriter) {}},
		"bozuk":       {200, "", func(w http.ResponseWriter) { io.WriteString(w, `<html>`) }},
		"sayı kimlik": {200, "", func(w http.ResponseWriter) { io.WriteString(w, `{"id":7}`) }},
		"sıfır baytı": {200, "", func(w http.ResponseWriter) { io.WriteString(w, `{"id":"a\u0000b"}`) }},
		"yarım": {200, "", func(w http.ResponseWriter) {
			io.WriteString(w, `{"id":"p`)
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}},
		"çok büyük": {200, "", func(w http.ResponseWriter) {
			io.WriteString(w, `{"id":"`+strings.Repeat("a", 10<<20)+`"}`)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				tt.reply(w)
			}))
			if r := c.Send(sms("a")); r != (Result{Outcome: Sent, ProviderID: tt.id}) {
				t.Errorf("sonuç = %d %q, kimlik %d karakter", r.Outcome, r.Error, len(r.ProviderID))
			}
		})
	}
}

// Yanıtın gövdesi hiç bitmese de sonuç bilinir ve süre aşılmaz.
func TestAcceptedWithEndlessBody(t *testing.T) {
	c, _ := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // istemcinin kopması ancak gövde okununca fark edilir
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	d := sms("a")
	d.deadline = time.Now().Add(time.Second)
	if r := c.Send(d); r != (Result{Outcome: Sent}) {
		t.Errorf("sonuç = %+v", r)
	}
}

// Aynı anda yolda olan 200 istek 200 bağlantı açar, sonraki turlar aynı bağlantıları kullanır.
func TestConnectionsAreReused(t *testing.T) {
	const rounds = 3
	arrived := make(chan struct{}, rounds*maxConns)
	release := make(chan struct{}, rounds*maxConns)
	p := provider.New(func() provider.Behavior { // 200 istek de gelmeden kimseye yanıt vermez
		arrived <- struct{}{}
		select {
		case <-release:
		case <-time.After(sendTimeout):
		}
		return provider.Behavior{}
	})
	mux := http.NewServeMux()
	p.Register(mux)
	c, opened := serve(t, mux)
	for round := range rounds {
		if round > 0 {
			time.Sleep(1100 * time.Millisecond) // provider'ın sınırı
		}
		var wg sync.WaitGroup
		for i := range maxConns {
			d := sms(fmt.Sprintf("%d-%d", round, i))
			if i%2 == 1 {
				d.Channel, d.Subject = "email", "Konu"
			}
			wg.Go(func() { expect(t, c.Send(d), Sent, "") })
		}
		wg.Go(func() {
			late := time.After(sendTimeout)
			for range maxConns {
				select {
				case <-arrived:
				case <-late:
					t.Error("istekler aynı anda yolda değil")
					return
				}
			}
			for range maxConns {
				release <- struct{}{}
			}
		})
		wg.Wait()
		t.Logf("%d. turdan sonra açılan bağlantı: %d", round+1, opened.Load())
	}
	if n := opened.Load(); n != maxConns {
		t.Errorf("%d istek için %d bağlantı açıldı, beklenen %d", rounds*maxConns, n, maxConns)
	}
	expectStats(t, p, "sms", rounds*maxConns/2, rounds*maxConns/2, 0)
}

// Süre, alma sorgusu bağlantı veya kilit beklerken de işler; monotonik saat taşır.
func TestDeadlineStartsBeforeClaim(t *testing.T) {
	pool, _ := setup(t, 1)
	config := pool.Config()
	config.MaxConns = 1
	busy := poolWith(t, config)
	conn, err := busy.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	claimed := make(chan []Delivery, 1)
	go func() {
		d, err := NewQueue(busy).Claim(t.Context(), "sms")
		if err != nil {
			t.Error(err)
		}
		claimed <- d
	}()
	time.Sleep(500 * time.Millisecond)
	released := time.Now()
	conn.Release()
	d := <-claimed
	if len(d) != 1 {
		t.Fatalf("%d mesaj alındı", len(d))
	}
	if began := d[0].deadline.Add(-sendTimeout); began.Before(start) || !began.Before(released) {
		t.Errorf("süre almaya başlandıktan %s sonra başladı", began.Sub(start))
	}
	if !strings.Contains(d[0].deadline.String(), "m=") {
		t.Error("süre duvar saatine bağlı")
	}
}

// Kuyrukla birlikte: provider kabul edip bağlantıyı koparır, ikinci deneme aynı anahtarla gider.
func TestUncertainMessageIsSentOnce(t *testing.T) {
	pool, q := setup(t, 1)
	p, c, _ := mockProvider(t, provider.Behavior{Drop: true})
	first := claim(t, q, "sms", 1)[0]
	finish(t, q, first, c.Send(first))
	if r := message(t, pool, first.ID); r.Status != "pending" || !r.Maybe || r.Error != "connection_lost" {
		t.Errorf("ilk denemeden sonra = %+v", r)
	}
	exec(t, pool, `UPDATE messages SET next_attempt_at = now() - interval '1 minute'`) // 5 saniye beklemeyelim
	second := claim(t, q, "sms", 1)[0]
	finish(t, q, second, c.Send(second))
	if r := message(t, pool, first.ID); r.Status != "sent" || r.Attempts != 2 || r.ClaimNo != 2 || r.Error != "" {
		t.Errorf("ikinci denemeden sonra = %+v", r)
	}
	expectStats(t, p, "sms", 2, 1, 1)
	if n := count(t, pool, `messages WHERE id = $1 AND provider_message_id <> ''`, first.ID); n != 1 {
		t.Error("provider kimliği yazılmadı")
	}
}
