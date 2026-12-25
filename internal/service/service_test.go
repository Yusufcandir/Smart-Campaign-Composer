package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func getHealth(check func(context.Context) error) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	Health(check)(rec, httptest.NewRequest("GET", "/healthz", nil))
	return rec
}

func TestHealthOK(t *testing.T) {
	rec := getHealth(func(context.Context) error { return nil })
	if rec.Code != http.StatusOK {
		t.Fatalf("durum = %d, beklenen 200", rec.Code)
	}
}

func TestHealthFailureHidesDetails(t *testing.T) {
	rec := getHealth(func(context.Context) error { return errors.New("password=gizli") })
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("durum = %d, beklenen 503", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "gizli") {
		t.Fatalf("hata ayrıntısı yanıta sızdı: %s", rec.Body)
	}
}

// Süren hata her soruda değil, başladığında bir kez yazılır.
func TestHealthLogsFailureOnce(t *testing.T) {
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(old)
	var err error
	h := Health(func(context.Context) error { return err })
	for _, err = range []error{io.EOF, io.EOF, io.EOF, nil, io.EOF, io.EOF} {
		h(httptest.NewRecorder(), httptest.NewRequest("GET", "/healthz", nil))
	}
	if n := strings.Count(out.String(), "health check failed"); n != 2 {
		t.Errorf("%d satır yazıldı, beklenen 2", n)
	}
}

// Gerçek PostgreSQL'e karşı: açıkken 200, bağlantı kapanınca 503.
func TestHealthWithPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL yok; testleri `make test` ile çalıştır")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if rec := getHealth(pool.Ping); rec.Code != http.StatusOK {
		t.Fatalf("veritabanı açıkken durum = %d, beklenen 200", rec.Code)
	}
	pool.Close()
	if rec := getHealth(pool.Ping); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("veritabanı kapalıyken durum = %d, beklenen 503", rec.Code)
	}
}

// Durdurma sinyali geldiğinde yarım kalan istek kesilmemeli.
func TestServeFinishesOpenRequestOnStop(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	started, release := make(chan struct{}), make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		io.WriteString(w, "bitti")
	})

	served := make(chan error, 1)
	go func() { served <- Serve(ctx, ln, handler) }()

	body := make(chan string, 1)
	go func() {
		res, err := http.Get("http://" + ln.Addr().String())
		if err != nil {
			body <- err.Error()
			return
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		body <- string(b)
	}()

	<-started
	stop()
	select {
	case err := <-served:
		t.Fatalf("Serve açık istek bitmeden döndü: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)

	if got := <-body; got != "bitti" {
		t.Fatalf("yanıt = %q, beklenen \"bitti\"", got)
	}
	if err := <-served; err != nil {
		t.Fatalf("Serve hata döndü: %v", err)
	}
}
