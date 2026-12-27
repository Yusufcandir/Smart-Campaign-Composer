package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/provider"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/seed"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/worker"
)

type sending struct {
	Finished bool
	Channels []struct {
		Channel                                                             string
		Total, Waiting, Sending, Retrying, Sent, Failed, Uncertain, Skipped int
		PausedSeconds                                                       *int `json:"paused_seconds"`
	}
}

// troubled mock provider'ın önünde durur. İlk aşamada bütün SMS'lere 429 döner; email'lerden birine
// 500, birine 400 döner, birini kabul edip bağlantıyı koparır. İkinci aşamada her isteği iletir.
type troubled struct {
	inner http.Handler

	mu       sync.Mutex
	calm     bool
	trouble  map[string]int                 // email'in anahtarı ve sorunu
	accepted map[string]map[string]struct{} // "kanal adres" ve kabul edilen anahtarlar
}

func (p *troubled) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	key, channel := r.Header.Get("Idempotency-Key"), strings.TrimPrefix(r.URL.Path, "/messages/")

	p.mu.Lock()
	calm := p.calm
	trouble, known := p.trouble[key]
	if !calm && channel == "email" && !known {
		trouble = len(p.trouble)
		p.trouble[key] = trouble
	}
	p.mu.Unlock()

	if !calm && channel == "sms" {
		w.Header().Set("Retry-After", "3600") // test açana kadar sürer
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if !calm && trouble < 2 {
		w.WriteHeader([]int{http.StatusInternalServerError, http.StatusBadRequest}[trouble])
		return
	}
	reply := httptest.NewRecorder()
	p.inner.ServeHTTP(reply, r)
	if reply.Code == http.StatusOK {
		var message struct{ To string }
		json.Unmarshal(body, &message)
		p.mu.Lock()
		to := channel + " " + message.To
		if p.accepted[to] == nil {
			p.accepted[to] = map[string]struct{}{}
		}
		p.accepted[to][key] = struct{}{}
		p.mu.Unlock()
	}
	if !calm && trouble == 2 {
		panic(http.ErrAbortHandler)
	}
	for name, values := range reply.Header() {
		w.Header()[name] = values
	}
	w.WriteHeader(reply.Code)
	w.Write(reply.Body.Bytes())
}

// Brief'ten gönderimin bitişine kadar bütün yol gerçek adreslerden geçer: üretim, önizleme, onay,
// worker, provider ve durum. Yalnızca LLM ve provider sahtedir.
//
// Test hiçbir yerde belirli bir süre beklemez: sorunlar test onları kaldırana kadar sürer, yeniden
// deneme beklemesi veritabanında öne alınır.
func TestFromBriefToFinishedSending(t *testing.T) {
	began := time.Now()
	pool := dbtest.New(t)
	if err := seed.Run(t.Context(), pool, time.Now()); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(newAPI(t.Context(), pool, &page{}, llm.Mock{}, llm.MockName))
	defer api.Close()

	mock, mux := provider.New(func() provider.Behavior { return provider.Behavior{} }), http.NewServeMux()
	mock.Register(mux)
	p := &troubled{inner: mux, trouble: map[string]int{}, accepted: map[string]map[string]struct{}{}}
	providerServer := httptest.NewServer(p)
	defer providerServer.Close()

	stream := call(t, "POST", api.URL+"/api/generate", map[string]string{"brief": llm.Examples()[0].Brief})
	_, content, _ := strings.Cut(stream, "event: content\ndata: ")
	created := parse[struct {
		ID int64 `json:"campaign_id"`
	}](t, content)
	campaignURL := fmt.Sprintf("%s/api/campaigns/%d", api.URL, created.ID)
	previewed := parse[struct {
		Version struct{ ID int64 }
		Preview struct{ Messages int }
	}](t, call(t, "GET", campaignURL, nil))
	approved := parse[struct{ Messages int }](t, call(t, "POST", campaignURL+"/approve", map[string]int64{"version_id": previewed.Version.ID}))
	if approved.Messages == 0 || approved.Messages != previewed.Preview.Messages {
		t.Fatalf("önizlemede %d mesaj, kuyrukta %d", previewed.Preview.Messages, approved.Messages)
	}

	// status her cevapta toplamları ve finished'ı da denetler.
	status := func() (s sending) {
		s = parse[sending](t, call(t, "GET", campaignURL+"/status", nil))
		if len(s.Channels) != 2 || s.Channels[0].Channel != "sms" || s.Channels[1].Channel != "email" {
			t.Fatalf("kanallar = %+v", s)
		}
		total, open := 0, 0
		for _, c := range s.Channels {
			if c.Waiting+c.Sending+c.Retrying+c.Sent+c.Failed+c.Uncertain+c.Skipped != c.Total {
				t.Errorf("sayılar toplamı tutmuyor: %+v", c)
			}
			total, open = total+c.Total, open+c.Waiting+c.Sending+c.Retrying
		}
		if total != approved.Messages || s.Finished != (open == 0) {
			t.Errorf("toplam %d, bitmemiş %d, finished %t", total, open, s.Finished)
		}
		return s
	}
	until := func(what string, done func(sending) bool) sending {
		t.Helper()
		for limit := time.Now().Add(2 * time.Minute); ; time.Sleep(20 * time.Millisecond) {
			s := status()
			if done(s) {
				return s
			}
			if time.Now().After(limit) {
				t.Fatalf("olmadı: %s: %+v", what, s)
			}
		}
	}

	if status().Finished {
		t.Error("gönderim başlamadan bitmiş görünüyor")
	}
	stop := work(t, pool, providerServer.URL)
	troubled := until("SMS durdu, email'den yalnızca sorunlular kaldı", func(s sending) bool {
		sms, email := s.Channels[0], s.Channels[1]
		return sms.PausedSeconds != nil && sms.Sending == 0 && sms.Retrying > 0 &&
			email.Waiting == 0 && email.Sending == 0 && email.Retrying == 2 && email.Failed == 1
	})
	sms, email := troubled.Channels[0], troubled.Channels[1]
	if email.PausedSeconds != nil || email.Sent != email.Total-3 || sms.Sent != 0 {
		t.Errorf("sorunlar sürerken %+v", troubled)
	}
	// 429 deneme hakkını geri verir; mesaj yine de yeniden denenecek sayılır.
	if n := count(t, pool, `channel = 'sms' AND status = 'pending' AND attempts = 0 AND last_error = 'http_429'`); n != sms.Retrying {
		t.Errorf("429 alan %d mesaj, yeniden denenecek %d", n, sms.Retrying)
	}

	// Sırası gelmemiş bir alıcı iznini geri çeker. Kanal dururken de kapanır.
	execute(t, pool, `UPDATE users SET sms_consent = false WHERE id = (
		SELECT user_id FROM messages WHERE channel = 'sms' AND claim_no = 0 ORDER BY user_id LIMIT 1)`)
	until("izni geri çekilen kapandı", func(s sending) bool { return s.Channels[0].Skipped == 1 })

	// Provider düzelir. Worker duraklamayı bellekte de tuttuğu için yenisi başlatılır.
	stop()
	p.mu.Lock()
	p.calm = true
	p.mu.Unlock()
	execute(t, pool, `UPDATE channels SET paused_until = NULL`)
	execute(t, pool, `UPDATE messages SET next_attempt_at = now() WHERE status = 'pending'`)
	work(t, pool, providerServer.URL)
	finished := until("gönderim bitti", func(s sending) bool { return s.Finished })
	sms, email = finished.Channels[0], finished.Channels[1]
	if sms.Sent != sms.Total-1 || sms.Skipped != 1 || email.Sent != email.Total-1 || email.Failed != 1 {
		t.Errorf("sonuç %+v", finished)
	}
	listed := parse[struct {
		Campaigns []struct {
			ID       int64
			Status   string
			Problems int
		}
	}](t, call(t, "GET", api.URL+"/api/campaigns", nil)).Campaigns
	if len(listed) != 1 || listed[0].ID != created.ID || listed[0].Status != "finished" || listed[0].Problems != 2 {
		t.Errorf("kampanya listesi %+v", listed)
	}

	// /metrics aynı mesajları sayar.
	numbers := call(t, "GET", api.URL+"/metrics", nil)
	for _, line := range []string{
		fmt.Sprintf(`campaign_messages{channel="sms",status="sent"} %d`, sms.Sent), `campaign_messages{channel="sms",status="skipped"} 1`,
		fmt.Sprintf(`campaign_messages{channel="email",status="sent"} %d`, email.Sent), `campaign_messages{channel="email",status="failed"} 1`,
		`campaign_messages{channel="sms",status="pending"} 0`, `campaign_channel_paused_seconds{channel="sms"} 0`,
		`campaign_llm_calls_total{step="content",result="ok"} 1`, `campaign_llm_tokens_total{step="content",direction="output"} 0`,
	} {
		if !strings.Contains(numbers, "\n"+line+"\n") {
			t.Errorf("/metrics içinde yok: %s\n%s", line, numbers)
		}
	}

	// Kabul edilen adresler gönderilmiş görünenlerin aynısıdır ve her birine tek mesaj gitmiştir.
	rows, _ := pool.Query(t.Context(), `SELECT channel || ' ' || destination FROM messages WHERE status = 'sent'`)
	sent, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, to := range sent {
		if n := len(p.accepted[to]); n != 1 {
			t.Errorf("%s: %d mesaj kabul edildi", to, n)
		}
	}
	if len(p.accepted) != len(sent) {
		t.Errorf("%d adres kabul edildi, %d gönderilmiş görünüyor", len(p.accepted), len(sent))
	}
	if mock.Stats()["email"].Duplicates == 0 {
		t.Error("bağlantısı kopan email aynı anahtarla yeniden gönderilmedi")
	}
	t.Logf("%d mesaj, %.1f saniye", approved.Messages, time.Since(began).Seconds())
}

// work worker'ı çalıştırır. stop kapanma sinyali verip yoldaki isteklerin bitmesini bekler.
func work(t *testing.T, pool *pgxpool.Pool, url string) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { worker.Run(ctx, pool, url); close(done) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

func call(t *testing.T, method, url string, body any) string {
	t.Helper()
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("%s %s: durum %d, hata %v: %s", method, url, res.StatusCode, err, answer)
	}
	return string(answer)
}

func parse[T any](t *testing.T, data string) (v T) {
	t.Helper()
	if err := json.Unmarshal([]byte(data), &v); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return v
}

func execute(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, where string) (n int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM messages WHERE `+where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
