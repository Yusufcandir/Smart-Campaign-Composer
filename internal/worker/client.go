package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	maxConns     = 200     // iki kanalın aynı anda yoldaki istekleri
	maxReplySize = 4 << 10 // provider kimliği için fazlasıyla yeter
)

// Client mesajı provider'a gönderir. Tekrar denemez, buna kuyruk karar verir.
type Client struct {
	url       string
	transport *http.Transport
}

func NewClient(url string) *Client {
	// Varsayılan 2 boş bağlantı saklar, neredeyse her istek yeni bağlantı açardı.
	return &Client{url, &http.Transport{MaxIdleConnsPerHost: maxConns, IdleConnTimeout: 90 * time.Second}}
}

// Send en fazla bir HTTP isteği çıkarır. Süresi mesaj alınırken başlamıştır; dolduysa istek çıkmaz.
func (c *Client) Send(d Delivery) Result {
	if !time.Now().Before(d.deadline) {
		return Result{Outcome: Unsent, Error: "expired"}
	}
	var connected atomic.Bool
	ctx, cancel := context.WithDeadline(context.Background(), d.deadline)
	defer cancel()
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})

	body, _ := json.Marshal(struct {
		To      string `json:"to"`
		Subject string `json:"subject,omitempty"`
		Body    string `json:"body"`
	}{d.Destination, d.Subject, d.Body})
	req, err := http.NewRequestWithContext(ctx, "POST", c.url+"/messages/"+d.Channel, bytes.NewReader(body))
	if err != nil {
		return Result{Outcome: Unreachable, Error: "invalid_url"}
	}
	// Go, Idempotency-Key taşıyan isteği yeniden kullanılan bağlantı kopunca kendisi tekrar gönderir;
	// o istek slot harcamazdı. Gövde yeniden okunamayınca göndermez.
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", d.ID)

	// http.Client'tan farklı olarak RoundTrip yönlendirmeleri takip etmez.
	res, err := c.transport.RoundTrip(req)
	switch {
	case err == nil:
	// Go'nun hata metninde adres bulunabilir, yalnızca tür döner.
	case !connected.Load():
		return Result{Outcome: Unreachable, Error: "unreachable"}
	case ctx.Err() != nil:
		return Result{Outcome: Unknown, Error: "timeout"}
	default:
		return Result{Outcome: Unknown, Error: "connection_lost"}
	}
	defer res.Body.Close()
	// Sonuna kadar okunan yanıtın bağlantısı yeniden kullanılır.
	reply, _ := io.ReadAll(io.LimitReader(res.Body, maxReplySize))
	if res.StatusCode/100 == 2 {
		return Result{Outcome: Sent, ProviderID: providerID(reply)}
	}
	r := Result{Outcome: Unknown, Error: "http_" + strconv.Itoa(res.StatusCode)}
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		r.Outcome = Throttled
	case res.StatusCode/100 == 4:
		r.Outcome = Rejected
	}
	return r
}

// providerID yanıt okunamazsa boş döner; mesaj yine de gitmiştir. PostgreSQL metinde sıfır baytı
// kabul etmez, öyle bir kimlik sonucun yazılmasını engellerdi.
func providerID(reply []byte) string {
	var body struct{ ID string }
	if json.Unmarshal(reply, &body) != nil || strings.Contains(body.ID, "\x00") {
		return ""
	}
	return body.ID
}
