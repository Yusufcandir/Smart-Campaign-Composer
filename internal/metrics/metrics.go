// Package metrics sayıları Prometheus'un metin biçiminde verir.
package metrics

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// readTimeout Prometheus'un varsayılan 10 saniyelik sınırından kısadır.
const readTimeout = 5 * time.Second

// Label bir etiketin adı ve alabileceği bütün değerlerdir. Değerler kodda sabittir; istekten,
// brief'ten veya hatadan gelen bir metin buraya konmaz.
type Label struct {
	Name   string
	Values []string
}

// Metric etiket değerlerinin her birleşimi için bir sayı tutar. Hepsi baştan 0'dır ve hep yazılır.
type Metric struct {
	name, kind, help string
	series           []*series
	byValues         map[string]*series // kurulduktan sonra değişmez, yalnızca sayılar değişir
}

type series struct {
	labels, values string
	n              atomic.Int64
}

func New(kind, name, help string, labels ...Label) *Metric {
	m := &Metric{name, kind, help, []*series{{}}, map[string]*series{}}
	for _, l := range labels {
		var all []*series
		for _, s := range m.series {
			for _, v := range l.Values {
				all = append(all, &series{labels: fmt.Sprintf("%s,%s=%q", s.labels, l.Name, v), values: s.values + "," + v})
			}
		}
		m.series = all
	}
	for _, s := range m.series {
		m.byValues[s.values] = s
	}
	return m
}

// Add aynı anda birden çok yerden çağrılabilir. values etiketlerin sırasındadır.
func (m *Metric) Add(n int64, values ...string) {
	if s := m.byValues[","+strings.Join(values, ",")]; s != nil {
		s.n.Add(n)
		return
	}
	slog.Error("metric label is not in the list", "metric", m.name) // kod hatası
}

// Value tek bir sayıyı okur.
func (m *Metric) Value(values ...string) int64 {
	return m.byValues[","+strings.Join(values, ",")].n.Load()
}

func (m *Metric) write(w io.Writer) {
	fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", m.name, m.help, m.name, m.kind)
	for _, s := range m.series {
		fmt.Fprintf(w, "%s{%s} %d\n", m.name, s.labels[1:], s.n.Load())
	}
}

// Handler GET /metrics isteğini yanıtlar. collect hata verirse 503 döner ve hiçbir sayı yazılmaz:
// eksik bir sayı 0 sanılabilirdi.
func Handler(collect func(context.Context) ([]*Metric, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
		defer cancel()
		all, err := collect(ctx)
		if err != nil {
			slog.Error("metrics failed", "error", err)
			http.Error(w, "metrics unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		for _, m := range all {
			m.write(w)
		}
	}
}
