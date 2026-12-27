// Command worker onaylanan mesajları kuyruktan alıp provider'a gönderir; sağlık durumunu ve gönderim sayaçlarını bildirir.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/metrics"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/service"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/worker"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := service.SignalContext()
	defer stop()

	provider, err := providerURL(os.Getenv("PROVIDER_URL"))
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close() // en son: yoldaki mesajların sonucu yazılmış olmalı

	ln, err := net.Listen("tcp", ":8080")
	if err != nil {
		return err
	}

	var sending sync.WaitGroup
	sending.Go(func() { worker.Run(ctx, pool, provider) })
	err = service.Serve(ctx, ln, addresses(pool.Ping))
	stop() // Serve hatayla döndüyse gönderim de dursun
	sending.Wait()
	return err
}

func addresses(ping func(context.Context) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", service.Health(ping))
	mux.HandleFunc("GET /metrics", metrics.Handler(func(context.Context) ([]*metrics.Metric, error) {
		return []*metrics.Metric{worker.Attempts}, nil
	}))
	return mux
}

// providerURL yanlış ayarı açılışta yakalar; yoksa bütün mesajlar bir saat denenip düşerdi.
func providerURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("PROVIDER_URL http(s)://adres biçiminde olmalı")
	}
	return strings.TrimRight(raw, "/"), nil
}
