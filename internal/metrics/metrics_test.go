package metrics

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func sample() *Metric {
	return New("counter", "x_total", "Help.", Label{"channel", []string{"sms", "email"}}, Label{"result", []string{"ok", "bad"}})
}

func get(collect func(context.Context) ([]*Metric, error)) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	Handler(collect)(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec
}

func TestEveryValueIsWritten(t *testing.T) {
	m, one := sample(), New("gauge", "y", "One label.", Label{"channel", []string{"sms"}})
	m.Add(2, "email", "ok")
	m.Add(3, "email", "ok")
	rec := get(func(context.Context) ([]*Metric, error) { return []*Metric{m, one}, nil })
	want := `# HELP x_total Help.
# TYPE x_total counter
x_total{channel="sms",result="ok"} 0
x_total{channel="sms",result="bad"} 0
x_total{channel="email",result="ok"} 5
x_total{channel="email",result="bad"} 0
# HELP y One label.
# TYPE y gauge
y{channel="sms"} 0
`
	if rec.Code != 200 || rec.Body.String() != want || rec.Header().Get("Content-Type") != "text/plain; version=0.0.4; charset=utf-8" {
		t.Errorf("durum %d, %v:\n%s", rec.Code, rec.Header(), rec.Body)
	}
}

// Listede olmayan değer ne cevaba ne loga girer.
func TestUnknownValueIsNotWritten(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)
	m := sample()
	m.Add(1, "sms", "ali@example.com")
	body := get(func(context.Context) ([]*Metric, error) { return []*Metric{m}, nil }).Body.String()
	if strings.Contains(body+log.String(), "example.com") || strings.Contains(body, " 1\n") || !strings.Contains(log.String(), "x_total") {
		t.Errorf("cevap:\n%s\nlog: %s", body, &log)
	}
}

func TestConcurrentAdds(t *testing.T) {
	m := sample()
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 200 {
				m.Add(1, "sms", "ok")
				m.Add(2, "email", "bad")
			}
			get(func(context.Context) ([]*Metric, error) { return []*Metric{m}, nil })
		})
	}
	wg.Wait()
	if a, b := m.Value("sms", "ok"), m.Value("email", "bad"); a != 10_000 || b != 20_000 {
		t.Errorf("%d ve %d", a, b)
	}
}

func TestErrorHidesNumbersAndDetails(t *testing.T) {
	rec := get(func(context.Context) ([]*Metric, error) { return []*Metric{sample()}, errors.New("password=gizli") })
	if rec.Code != 503 || rec.Body.String() != "metrics unavailable\n" {
		t.Errorf("durum %d: %s", rec.Code, rec.Body)
	}
}

func TestReadHasTimeLimit(t *testing.T) {
	get(func(ctx context.Context) ([]*Metric, error) {
		if end, ok := ctx.Deadline(); !ok || time.Until(end) > 5*time.Second {
			t.Errorf("süre sınırı %v, %t", time.Until(end), ok)
		}
		return nil, nil
	})
}
