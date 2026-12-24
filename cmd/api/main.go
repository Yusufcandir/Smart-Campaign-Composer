// Command api HTTP API'sidir: brief'ten kitle ve içerik üretir, sağlık durumunu bildirir.
package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/generate"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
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

	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()

	slog.Info("llm selected", "model", llm.MockName)
	generator := &generate.Generator{
		Client: llm.Mock{Delay: 30 * time.Millisecond},
		Model:  llm.MockName,
		Audience: func(ctx context.Context, rule *segment.Rule) ([]segment.Recipient, error) {
			return segment.Audience(ctx, pool, rule, time.Now())
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", service.Health(pool.Ping))
	mux.HandleFunc("POST /api/generate", generate.Handler(ctx, generator))

	ln, err := net.Listen("tcp", ":8080")
	if err != nil {
		return err
	}
	return service.Serve(ctx, ln, mux)
}
