// Package provider gerçek bir SMS/email servisini taklit eder: hata, gecikme,
// 429 ve kabul ettiği halde kopan bağlantı üretir.
package provider

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// limit herhangi bir 1 saniyede kanal başına kabul edilen en fazla istektir.
const limit = 100

// Behavior bir isteğe nasıl yanıt verileceğidir. Sıfır değeri hemen kabul eder.
type Behavior struct {
	Status     int           // 0 ise kabul edilir, değilse mesaj kabul edilmeden bu durum döner
	RetryAfter string        // yalnızca reddedilen istekte, boşsa header gönderilmez
	Delay      time.Duration // yanıttan önce beklenir; mesaj bu sırada zaten kabul edilmiştir
	Drop       bool          // mesaj kabul edilir, bağlantı yanıtsız kapatılır
}

type message struct {
	Channel string `json:"-"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

type accepted struct {
	message message
	id      string
}

// Stats bir kanalın sayaçlarıdır. Received reddedilen ve bozuk istekleri de içerir.
type Stats struct {
	Received     int `json:"received"`
	Accepted     int `json:"accepted"`
	Duplicates   int `json:"duplicates"`
	MaxPerSecond int `json:"max_per_second"` // herhangi bir 1 saniyedeki en yüksek istek sayısı
}

type channel struct {
	stats    Stats
	arrivals []time.Time // son 1 saniye
}

// Server mock provider'dır. Kayıtlar bellektedir, yeniden başlayınca silinir.
type Server struct {
	next func() Behavior

	mu       sync.Mutex
	channels map[string]*channel
	accepted map[string]accepted // Idempotency-Key ile
}

// New her istekte nasıl davranacağını next'e soran bir provider döner.
func New(next func() Behavior) *Server {
	return &Server{
		next:     next,
		channels: map[string]*channel{"sms": {}, "email": {}},
		accepted: map[string]accepted{},
	}
}

// Register provider'ın adreslerini mux'a ekler.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /messages/sms", s.send("sms"))
	mux.HandleFunc("POST /messages/email", s.send("email"))
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.Stats())
	})
}

// Stats kanal adına göre sayaçları döner.
func (s *Server) Stats() map[string]Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := map[string]Stats{}
	for name, c := range s.channels {
		stats[name] = c.stats
	}
	return stats
}

func (s *Server) send(channel string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.arrive(channel) > limit {
			reject(w, http.StatusTooManyRequests, retryAfter(time.Second))
			return
		}

		msg := message{Channel: channel}
		key := r.Header.Get("Idempotency-Key")
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&msg)
		if err != nil || key == "" || msg.To == "" || msg.Body == "" || (channel == "email") != (msg.Subject != "") {
			reject(w, http.StatusBadRequest, "")
			return
		}

		behavior := s.next()
		var id string
		if behavior.Status == 0 {
			var ok bool
			if id, ok = s.accept(key, msg); !ok {
				reject(w, http.StatusUnprocessableEntity, "")
				return
			}
		}
		select {
		case <-time.After(behavior.Delay):
		case <-r.Context().Done():
			return
		}
		switch {
		case behavior.Status != 0:
			reject(w, behavior.Status, behavior.RetryAfter)
		case behavior.Drop:
			panic(http.ErrAbortHandler) // net/http bağlantıyı yanıt yazmadan kapatır
		default:
			writeJSON(w, http.StatusOK, map[string]string{"id": id})
		}
	}
}

// arrive isteği sayar ve son 1 saniyede gelen istek sayısını döner.
// Geliş anı kilit altında alınır, yoksa kayıtlar sırasız olabilirdi.
func (s *Server) arrive(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.channels[name]
	now := time.Now()
	for len(c.arrivals) > 0 && now.Sub(c.arrivals[0]) >= time.Second {
		c.arrivals = c.arrivals[1:]
	}
	c.arrivals = append(c.arrivals, now)
	c.stats.Received++
	c.stats.MaxPerSecond = max(c.stats.MaxPerSecond, len(c.arrivals))
	return len(c.arrivals)
}

// accept anahtar kontrolü ile kabulü tek kilit altında yapar; aynı anahtarla
// aynı anda gelen iki istek tek mesaj olur. Anahtar farklı içerikle
// kullanılmışsa false döner.
func (s *Server) accept(key string, msg message) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := &s.channels[msg.Channel].stats
	if old, ok := s.accepted[key]; ok {
		if old.message != msg {
			return "", false
		}
		stats.Duplicates++
		return old.id, true
	}
	id := rand.Text()
	s.accepted[key] = accepted{msg, id}
	stats.Accepted++
	return id, true
}

var retryAfterTurn atomic.Int64

// retryAfter header'ı bir saniye, bir HTTP tarihi biçiminde üretir.
func retryAfter(wait time.Duration) string {
	if retryAfterTurn.Add(1)%2 == 1 {
		return strconv.Itoa(int(wait / time.Second))
	}
	// HTTP tarihinde saniyeden küçük kısım yoktur; yukarı yuvarlanmazsa süre kısalır.
	at := time.Now().Add(wait + time.Second - 1).Truncate(time.Second)
	return at.UTC().Format(http.TimeFormat)
}

func reject(w http.ResponseWriter, status int, retryAfter string) {
	if retryAfter != "" {
		w.Header().Set("Retry-After", retryAfter)
	}
	writeJSON(w, status, map[string]string{"error": http.StatusText(status)})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
