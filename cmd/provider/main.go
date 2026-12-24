// Command provider sahte SMS/email provider'ıdır.
package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/provider"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/service"
)

func main() {
	if err := run(); err != nil {
		slog.Error("provider stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := service.SignalContext()
	defer stop()

	rates, err := provider.RatesFromEnv(os.Getenv)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	provider.New(provider.Random(rates)).Register(mux)
	mux.HandleFunc("GET /healthz", service.Health(func(context.Context) error { return nil }))

	ln, err := net.Listen("tcp", ":8080")
	if err != nil {
		return err
	}
	return service.Serve(ctx, ln, mux)
}
