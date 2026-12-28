// Command api HTTP API'sidir: brief'ten kitle ve içerik üretip kampanya olarak kaydeder,
// önizlemesini, gönderim durumunu ve son kampanyaları gösterir, sağlık durumunu ve metrikleri bildirir. Arayüzün dosyalarını da o verir.
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/campaign"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/generate"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/metrics"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/service"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := service.SignalContext()
	defer stop()

	page, err := loadPage(os.DirFS(pageDir))
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()

	client, model := newLLM(os.Getenv("ANTHROPIC_API_KEY"), os.Getenv("LLM_MODEL"))
	slog.Info("llm selected", "model", model)

	ln, err := net.Listen("tcp", ":8080")
	if err != nil {
		return err
	}
	return service.Serve(ctx, ln, newAPI(ctx, pool, page, client, model))
}

// newAPI bütün adresleri gerçek veritabanına ve LLM'e bağlar. ctx iptal olunca süren üretim durur.
func newAPI(ctx context.Context, pool *pgxpool.Pool, page *page, client llm.Client, model string) http.Handler {
	generator := &generate.Generator{
		Client: client,
		Model:  model,
		Audience: func(ctx context.Context, rule *segment.Rule, asOf time.Time) ([]segment.Recipient, error) {
			return segment.Audience(ctx, pool, rule, asOf)
		},
		Save: func(ctx context.Context, d campaign.Draft) (int64, int64, error) {
			return campaign.Create(ctx, pool, d)
		},
	}
	numbers := metrics.Handler(func(ctx context.Context) ([]*metrics.Metric, error) {
		stored, err := campaign.Metrics(ctx, pool)
		return append(stored, generate.Calls, llm.Tokens), err
	})
	return routes(page, service.Health(pool.Ping), numbers, config(client, model), generate.Handler(ctx, generator),
		campaign.List(pool), campaign.Get(pool), campaign.Edit(pool), campaign.Approve(pool), campaign.Delete(pool), campaign.Status(pool))
}

// newLLM key varsa Claude'u, yoksa mock'u seçer. Seçim yalnızca burada yapılır; key
// yanlışsa hata görünür, mock'a geçilmez.
func newLLM(key, model string) (client llm.Client, name string) {
	key, model = strings.TrimSpace(key), strings.TrimSpace(model)
	if key == "" {
		return llm.Mock{Delay: 30 * time.Millisecond}, llm.MockName
	}
	if model == "" {
		model = llm.DefaultModel
	}
	return llm.NewClaude(key, model), model
}

// config sayfaya üretimden önce hangi modelin çalıştığını ve mock ise tanıdığı brief'leri söyler.
// Key buraya hiç verilmez, cevaba da giremez.
func config(client llm.Client, model string) http.HandlerFunc {
	examples := []llm.Example{}
	if _, mock := client.(llm.Mock); mock {
		examples = llm.Examples()
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(struct {
			Model    string        `json:"model"`
			Examples []llm.Example `json:"examples"`
		}{model, examples})
	}
}

// routes başka sitelerin tarayıcı üzerinden istek atmasını engeller. Giriş ekranı
// olmadığı için yoksa açık bir sayfa, pazarlamacının haberi olmadan token harcatabilirdi.
func routes(page *page, health, metrics, config, generate, listCampaigns, getCampaign, editCampaign, approveCampaign, deleteCampaign, campaignStatus http.HandlerFunc) http.Handler {
	mux := http.NewServeMux()
	page.register(mux)
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /metrics", metrics)
	mux.HandleFunc("GET /api/config", config)
	mux.HandleFunc("POST /api/generate", generate)
	mux.HandleFunc("GET /api/campaigns", listCampaigns)
	mux.HandleFunc("GET /api/campaigns/{id}", getCampaign)
	mux.HandleFunc("POST /api/campaigns/{id}/versions", editCampaign)
	mux.HandleFunc("POST /api/campaigns/{id}/approve", approveCampaign)
	mux.HandleFunc("DELETE /api/campaigns/{id}", deleteCampaign)
	mux.HandleFunc("GET /api/campaigns/{id}/status", campaignStatus)
	return http.NewCrossOriginProtection().Handler(mux)
}
