package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

const validSMS = `{"to":"+900000000007","body":"Merhaba Ali"}`

// script davranışları sırayla verir, liste bitince normal davranır.
func script(behaviors ...Behavior) func() Behavior {
	var mu sync.Mutex
	return func() Behavior {
		mu.Lock()
		defer mu.Unlock()
		if len(behaviors) == 0 {
			return Behavior{}
		}
		b := behaviors[0]
		behaviors = behaviors[1:]
		return b
	}
}

func newProvider(behaviors ...Behavior) (*Server, http.Handler) {
	s := New(script(behaviors...))
	mux := http.NewServeMux()
	s.Register(mux)
	return s, mux
}

func request(url, key, body string) *http.Request {
	r := httptest.NewRequest("POST", url, strings.NewReader(body))
	r.RequestURI = "" // http.Client ile de kullanılabilsin
	r.Header.Set("Idempotency-Key", key)
	return r
}

// call handler'ı ağ olmadan, doğrudan çağırır.
func call(h http.Handler, path, key, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, request(path, key, body))
	return w
}

func messageID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct{ ID string }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 200 || body.ID == "" {
		t.Fatalf("kabul yanıtı bekleniyordu: %d %s", w.Code, w.Body)
	}
	return body.ID
}

func TestConcurrentSameKeyIsOneMessage(t *testing.T) {
	s, h := newProvider()
	ids := make([]string, 50)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			var body struct{ ID string }
			json.Unmarshal(call(h, "/messages/sms", "k1", validSMS).Body.Bytes(), &body)
			ids[i] = body.ID
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("kimlikler farklı: %q ve %q", id, ids[0])
		}
	}
	if got := s.Stats()["sms"]; got.Accepted != 1 || got.Duplicates != 49 || got.Received != 50 {
		t.Errorf("sayaçlar = %+v, beklenen 1 kabul, 49 tekrar, 50 istek", got)
	}
}

func TestSameKeyWithDifferentContent(t *testing.T) {
	s, h := newProvider()
	call(h, "/messages/sms", "k1", validSMS)
	for path, body := range map[string]string{
		"/messages/sms":   `{"to":"+900000000007","body":"başka metin"}`,
		"/messages/email": `{"to":"a@example.com","subject":"k","body":"m"}`,
	} {
		if w := call(h, path, "k1", body); w.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d, beklenen 422", path, w.Code)
		}
	}
	if got := s.Stats()["sms"].Accepted + s.Stats()["email"].Accepted; got != 1 {
		t.Errorf("kabul edilen = %d, beklenen 1", got)
	}
}

// Gerçek sunucu ve istemciyle: istemci hata görür ama mesaj kabul edilmiştir.
func TestDropAfterAccept(t *testing.T) {
	s, h := newProvider(Behavior{Drop: true})
	server := httptest.NewServer(h)
	defer server.Close()

	if res, err := server.Client().Do(request(server.URL+"/messages/sms", "k1", validSMS)); err == nil {
		res.Body.Close()
		t.Fatalf("bağlantı kopmalıydı, yanıt geldi: %s", res.Status)
	}
	if got := s.Stats()["sms"].Accepted; got != 1 {
		t.Fatalf("kopan istekte kabul = %d, beklenen 1", got)
	}

	res, err := server.Client().Do(request(server.URL+"/messages/sms", "k1", validSMS))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if got := s.Stats()["sms"]; res.StatusCode != 200 || got.Accepted != 1 || got.Duplicates != 1 {
		t.Errorf("tekrar = %d, sayaçlar = %+v; beklenen 200, 1 kabul, 1 tekrar", res.StatusCode, got)
	}
}

func TestErrorIsNotAccepted(t *testing.T) {
	s, h := newProvider(Behavior{Status: 500}, Behavior{Status: 429, RetryAfter: "abc"}, Behavior{Status: 429})
	if w := call(h, "/messages/sms", "k1", validSMS); w.Code != 500 {
		t.Errorf("1. yanıt = %d, beklenen 500", w.Code)
	}
	if w := call(h, "/messages/sms", "k1", validSMS); w.Code != 429 || w.Header().Get("Retry-After") != "abc" {
		t.Errorf("2. yanıt = %d %v, beklenen 429 ve geçersiz header", w.Code, w.Header())
	}
	if w := call(h, "/messages/sms", "k1", validSMS); w.Code != 429 || w.Header().Values("Retry-After") != nil {
		t.Errorf("3. yanıt = %d %v, beklenen header'sız 429", w.Code, w.Header())
	}
	if got := s.Stats()["sms"].Accepted; got != 0 {
		t.Errorf("reddedilen istekler kabul sayıldı: %d", got)
	}
	messageID(t, call(h, "/messages/sms", "k1", validSMS))
}

func TestInvalidRequests(t *testing.T) {
	s, h := newProvider()
	tests := []struct{ name, path, key, body string }{
		{"anahtar yok", "/messages/sms", "", validSMS},
		{"bozuk JSON", "/messages/sms", "k", `{`},
		{"adres yok", "/messages/sms", "k", `{"body":"m"}`},
		{"metin yok", "/messages/sms", "k", `{"to":"+900000000007"}`},
		{"konulu SMS", "/messages/sms", "k", `{"to":"+900000000007","subject":"k","body":"m"}`},
		{"konusuz email", "/messages/email", "k", `{"to":"a@example.com","body":"m"}`},
		{"çok büyük gövde", "/messages/sms", "k", `{"to":"x","body":"` + strings.Repeat("a", 65<<10) + `"}`},
	}
	for _, tt := range tests {
		if w := call(h, tt.path, tt.key, tt.body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, beklenen 400", tt.name, w.Code)
		}
	}
	if w := call(h, "/messages/fax", "k", validSMS); w.Code != http.StatusNotFound {
		t.Errorf("bilinmeyen kanal: %d, beklenen 404", w.Code)
	}
	if got := s.Stats()["sms"]; got.Received != 6 || got.Accepted != 0 {
		t.Errorf("sayaçlar = %+v; bozuk istekler sayılmalı, kabul edilmemeli", got)
	}
}

// burst n istek gönderir ve kaçının 429 aldığını döner.
func burst(h http.Handler, path, body string, n int) (limited int) {
	for i := range n {
		key := strconv.FormatInt(time.Now().UnixNano(), 10) + "-" + strconv.Itoa(i)
		if call(h, path, key, body).Code == http.StatusTooManyRequests {
			limited++
		}
	}
	return limited
}

func TestLimitIs100InAnySecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, h := newProvider()
		if got := burst(h, "/messages/sms", validSMS, 101); got != 1 {
			t.Errorf("aynı anda 101 istekte 429 = %d, beklenen 1", got)
		}
		if got := burst(h, "/messages/email", `{"to":"a@example.com","subject":"k","body":"m"}`, 100); got != 0 {
			t.Errorf("SMS sınırı email'i etkiledi: %d adet 429", got)
		}
		time.Sleep(time.Second - 1)
		if got := burst(h, "/messages/sms", validSMS, 1); got != 1 {
			t.Error("1 saniye dolmadan istek kabul edildi")
		}
		time.Sleep(1)
		if got := burst(h, "/messages/sms", validSMS, 1); got != 0 {
			t.Error("1 saniye dolunca istek reddedildi")
		}
		if got := s.Stats()["sms"].MaxPerSecond; got != 102 {
			t.Errorf("en yüksek = %d, beklenen 102 (429 alanlar dahil)", got)
		}
	})
}

// Sabit pencere bunu kaçırırdı: istekler iki takvim saniyesine bölünmüş ama 0,7 saniye içinde.
func TestLimitAcrossSecondBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h := newProvider()
		time.Sleep(500 * time.Millisecond)
		first := burst(h, "/messages/sms", validSMS, 60)
		time.Sleep(700 * time.Millisecond)
		if second := burst(h, "/messages/sms", validSMS, 41); first != 0 || second != 1 {
			t.Errorf("429 sayısı = %d ve %d, beklenen 0 ve 1", first, second)
		}
	})
}

func TestMalformedRequestsCountTowardsLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h := newProvider()
		burst(h, "/messages/sms", `{`, 100)
		if got := burst(h, "/messages/sms", validSMS, 1); got != 1 {
			t.Error("bozuk istekler sınıra sayılmadı")
		}
	})
}

func TestDelayHappensAfterAccept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, h := newProvider(Behavior{Delay: 7 * time.Second})
		began := time.Now()
		done := make(chan time.Duration)
		go func() {
			call(h, "/messages/sms", "k1", validSMS)
			done <- time.Since(began)
		}()
		synctest.Wait()
		if got := s.Stats()["sms"].Accepted; got != 1 {
			t.Errorf("beklerken kabul = %d, beklenen 1", got)
		}
		if got := <-done; got != 7*time.Second {
			t.Errorf("yanıt süresi = %v, beklenen 7s", got)
		}
	})
}

func TestRetryAfterAlternatesFormats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(300 * time.Millisecond) // tarih biçiminin saniyeye yuvarlanması da denensin
		seconds, dates := 0, 0
		for range 4 {
			value := retryAfter(2 * time.Second)
			if value == "2" {
				seconds++
				continue
			}
			at, err := http.ParseTime(value)
			if err != nil {
				t.Fatalf("ne saniye ne tarih: %q", value)
			}
			if wait := time.Until(at); wait < 2*time.Second || wait >= 3*time.Second {
				t.Errorf("tarih %v sonrasını gösteriyor, beklenen 2-3s", wait)
			}
			dates++
		}
		if seconds != 2 || dates != 2 {
			t.Errorf("saniye = %d, tarih = %d; beklenen 2 ve 2", seconds, dates)
		}
	})
}

func TestRandomFollowsRates(t *testing.T) {
	tests := []struct {
		name  string
		rates Rates
		ok    func(Behavior) bool
	}{
		{"hatasız", Rates{}, func(b Behavior) bool { return b.Status == 0 && !b.Drop && b.Delay < time.Second }},
		{"hata", Rates{Error: 1}, func(b Behavior) bool { return b.Status == 500 }},
		{"429", Rates{Throttle: 1}, func(b Behavior) bool { return b.Status == 429 && b.RetryAfter != "" }},
		{"koparma", Rates{Drop: 1}, func(b Behavior) bool { return b.Status == 0 && b.Drop }},
		{"yavaş", Rates{Slow: 1}, func(b Behavior) bool { return b.Status == 0 && b.Delay > 5*time.Second }},
	}
	for _, tt := range tests {
		next := Random(tt.rates)
		for range 100 {
			if b := next(); !tt.ok(b) {
				t.Errorf("%s: beklenmeyen davranış %+v", tt.name, b)
				break
			}
		}
	}
}

func TestRatesFromEnv(t *testing.T) {
	env := map[string]string{
		"PROVIDER_ERROR_RATE": "0.03", "PROVIDER_THROTTLE_RATE": "0.005",
		"PROVIDER_DROP_RATE": "0.01", "PROVIDER_SLOW_RATE": "0.01",
	}
	getenv := func(name string) string { return env[name] }
	if got, err := RatesFromEnv(getenv); err != nil || got != (Rates{0.03, 0.005, 0.01, 0.01}) {
		t.Errorf("oranlar = %+v, %v", got, err)
	}
	for _, bad := range []string{"", "abc", "-0.1", "1.1", "NaN", "0.98"} { // 0.98 toplamı 1'in üstüne çıkarır
		env["PROVIDER_ERROR_RATE"] = bad
		if _, err := RatesFromEnv(getenv); err == nil {
			t.Errorf("%q kabul edildi", bad)
		}
	}
}
