package generate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/campaign"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/service"
)

func generator(client llm.Client) *Generator {
	return &Generator{Client: client, Model: "test",
		Audience: func(context.Context, *segment.Rule, time.Time) ([]segment.Recipient, error) { return people, nil },
		Save:     func(context.Context, campaign.Draft) (int64, int64, error) { return 7, 42, nil }}
}

func body(brief string) string {
	data, _ := json.Marshal(map[string]string{"brief": brief})
	return string(data)
}

func TestBadBriefIsRejectedBeforeStream(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{"boş", body(""), "boş olamaz"},
		{"yalnızca boşluk", body(" \n\t "), "boş olamaz"},
		{"alan yok", `{}`, "boş olamaz"},
		{"2001 karakter", body(strings.Repeat("ş", 2001)), "en fazla 2000"},
		{"çok büyük gövde", body(strings.Repeat("a", 1<<20)), "en fazla 2000"},
		{"JSON değil", `brief`, "JSON olmalı"},
		{"UTF-8 değil", "{\"brief\": \"\xddstanbul\"}", "UTF-8"},
		{"NUL", `{"brief": "a\u0000b"}`, "geçersiz karakter"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &script{} // çağrılırsa panikler
			rec := httptest.NewRecorder()
			Handler(t.Context(), generator(client))(rec, httptest.NewRequest("POST", "/api/generate", strings.NewReader(tt.body)))
			var got map[string]string // fazladan bir alan eklenirse de görülsün
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("yanıt JSON değil: %s", rec.Body)
			}
			if rec.Code != 400 || len(got) != 2 || got["code"] != "bad_request" || !strings.Contains(got["message"], tt.want) ||
				rec.Header().Get("Content-Type") != "application/json" {
				t.Errorf("durum = %d, yanıt = %s", rec.Code, rec.Body)
			}
		})
	}
}

// Sınırdaki brief, bütün karakterleri kaçış dizisi olarak yazılsa da kabul edilir.
func TestLongestBriefIsAccepted(t *testing.T) {
	for _, text := range []string{body(strings.Repeat("ş", 2000)), `{"brief": "` + strings.Repeat(`\ud83d\ude00`, 2000) + `"}`} {
		client := contentScript(says(strings.ReplaceAll(validContent, "%30", "")), says(strings.ReplaceAll(validContent, "%30", "")))
		if res, _ := post(t, client, text); res.StatusCode != 200 || len(client.segmentReqs) != 1 {
			t.Errorf("durum = %d, çağrı = %d", res.StatusCode, len(client.segmentReqs))
		}
	}
}

// post isteği gerçek sunucuya gönderir ve bütün yanıtı okur.
func post(t *testing.T, client llm.Client, requestBody string) (*http.Response, string) {
	t.Helper()
	server := httptest.NewServer(Handler(t.Context(), generator(client)))
	defer server.Close()
	res, err := http.Post(server.URL, "application/json", strings.NewReader(requestBody))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(data)
}

func TestStreamFormat(t *testing.T) {
	const multiline = `{"sms": "%30", "email_subject": "%30", "email_body": "%30\nevent: error\n\n"}`
	res, got := post(t, contentScript(says(multiline)), body(brief))
	if got := res.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("Content-Type = %q", got)
	}
	if !strings.HasPrefix(got, "event: start\ndata: {\"model\":\"test\"}\n\nevent: segment\n") ||
		!strings.Contains(got, `"recipients":3,"sms_recipients":2,"email_recipients":2,"warnings":[]`) ||
		!strings.Contains(got, "\nevent: content\ndata: {\"campaign_id\":7,\"version_id\":42,") || strings.Contains(got, "\nevent: error") {
		t.Errorf("yanıt:\n%s", got)
	}
}

func TestUnknownBriefSendsExampleList(t *testing.T) {
	_, all := post(t, llm.Mock{}, body("tanınmayan"))
	_, data, _ := strings.Cut(all, "event: error\ndata: ")
	var got errorEvent
	if err := json.Unmarshal([]byte(data), &got); err != nil {
		t.Fatalf("%v: %s", err, all)
	}
	if !slices.Equal(got.Examples, llm.Examples()) {
		t.Errorf("örnekler = %v", got.Examples)
	}
}

// Sayfanın testleri bu dosyaları okur; olayların biçimi değişirse burada görülür.
func TestPageReadsRealStream(t *testing.T) {
	for file, example := range map[string]int{"generate.sse": 4, "unsupported.sse": 3} {
		_, got := post(t, llm.Mock{}, body(llm.Examples()[example].Brief))
		want, err := os.ReadFile("../../web/src/testdata/" + file)
		if err != nil || got != string(want) {
			t.Errorf("web/src/testdata/%s güncel değil (%v):\n%s", file, err, got)
		}
	}
}

// serve handler'ı gerçek sunucuda çalıştırır.
func serve(t *testing.T, client llm.Client) (url string, stop func(), stopped chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	stopped = make(chan error, 1)
	go func() { stopped <- service.Serve(ctx, ln, Handler(ctx, generator(client))) }()
	return "http://" + ln.Addr().String(), cancel, stopped
}

// waiting yarım metin gönderir, sonra iptal edilene kadar bekler ve iptali bildirir.
func waiting(canceled chan<- error) reply {
	return func(ctx context.Context, onChunk func(string)) (string, error) {
		onChunk(`{"sms": "Merhaba`)
		<-ctx.Done()
		canceled <- context.Cause(ctx)
		return "", ctx.Err()
	}
}

func soon[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("3 saniyede olmadı")
		panic("unreachable")
	}
}

func readUntil(t *testing.T, r io.Reader, want string) {
	t.Helper()
	var got strings.Builder
	buf := make([]byte, 256)
	for !strings.Contains(got.String(), want) {
		n, err := r.Read(buf)
		got.Write(buf[:n])
		// Read son veriyi EOF ile birlikte dönebilir.
		if err != nil && !strings.Contains(got.String(), want) {
			t.Fatalf("%q gelmeden bitti: %v\n%s", want, err, got.String())
		}
	}
}

func TestClosingPageCancelsGeneration(t *testing.T) {
	canceled := make(chan error, 1)
	client := contentScript(waiting(canceled)) // ikinci çağrı panikler
	url, stop, stopped := serve(t, client)
	res, err := http.Post(url, "application/json", strings.NewReader(body(brief)))
	if err != nil {
		t.Fatal(err)
	}
	readUntil(t, res.Body, "Merhaba")
	res.Body.Close()
	soon(t, canceled)
	stop()
	if err := soon(t, stopped); err != nil {
		t.Error(err)
	}
	if len(client.contReqs) != 1 {
		t.Errorf("%d çağrı yapıldı", len(client.contReqs))
	}
}

func TestShutdownEndsOpenStream(t *testing.T) {
	url, stop, stopped := serve(t, contentScript(waiting(make(chan error, 1))))
	res, err := http.Post(url, "application/json", strings.NewReader(body(brief)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	readUntil(t, res.Body, "Merhaba")
	stop()
	readUntil(t, res.Body, "Sunucu kapanıyor")
	if _, err := io.ReadAll(res.Body); err != nil {
		t.Errorf("yanıt düzgün bitmedi: %v", err)
	}
	if err := soon(t, stopped); err != nil {
		t.Errorf("Serve hata döndü: %v", err)
	}
}

func shortWriteTimeout(t *testing.T, d time.Duration) {
	old := writeTimeout
	writeTimeout = d
	t.Cleanup(func() { writeTimeout = old })
}

func TestBrowserThatStopsReadingCancelsGeneration(t *testing.T) {
	shortWriteTimeout(t, 200*time.Millisecond)
	canceled := make(chan error, 1)
	flood := func(ctx context.Context, onChunk func(string)) (string, error) {
		onChunk(`{"sms": "`)
		chunk := strings.Repeat("a", 64<<10)
		for ctx.Err() == nil {
			onChunk(chunk)
		}
		canceled <- context.Cause(ctx)
		return "", ctx.Err()
	}
	url, stop, stopped := serve(t, contentScript(flood))
	conn, err := net.Dial("tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.(*net.TCPConn).SetReadBuffer(4096) // Linux varsayılanı megabaytlarca veriyi yutar
	fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n%s", len(body(brief)), body(brief))
	soon(t, canceled)
	stop()
	if err := soon(t, stopped); err != nil {
		t.Error(err)
	}
}

type brokenWriter struct{ *httptest.ResponseRecorder }

func (brokenWriter) Write([]byte) (int, error)        { return 0, io.ErrClosedPipe }
func (brokenWriter) SetWriteDeadline(time.Time) error { return nil }

func TestWriteErrorCancelsGeneration(t *testing.T) {
	canceled := make(chan error, 1)
	client := &script{segment: []reply{func(ctx context.Context, _ func(string)) (string, error) {
		<-ctx.Done()
		canceled <- context.Cause(ctx)
		return "", ctx.Err()
	}}}
	go Handler(t.Context(), generator(client))(brokenWriter{httptest.NewRecorder()},
		httptest.NewRequest("POST", "/", strings.NewReader(body(brief))))
	if err := soon(t, canceled); err != io.ErrClosedPipe {
		t.Errorf("iptal nedeni = %v", err)
	}
}

// Stream için konan yazma süresi aynı bağlantıdaki sonraki isteği bozmamalı.
func TestConnectionIsReusableAfterStream(t *testing.T) {
	shortWriteTimeout(t, 100*time.Millisecond)
	client := &script{segment: []reply{says(validSegment), says(validSegment)}, content: []reply{says(validContent), says(validContent)}}
	url, _, _ := serve(t, client)
	conn, err := net.Dial("tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for range 2 {
		// Boş gövde 400 döner ve yazma süresi koymaz, yani önceki süre kalsaydı burada yanıt gelmezdi.
		for _, request := range []struct{ body, want string }{{body(brief), "\r\n0\r\n\r\n"}, {"{}", "boş olamaz"}} {
			fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: %d\r\n\r\n%s", len(request.body), request.body)
			readUntil(t, conn, request.want)
			time.Sleep(150 * time.Millisecond)
		}
	}
}
