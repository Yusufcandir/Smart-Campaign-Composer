// Command provider sahte SMS/email provider'ı olacak. Şimdilik yalnızca sağlık durumunu bildirir.
package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"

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

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", service.Health(func(context.Context) error { return nil }))

	ln, err := net.Listen("tcp", ":8080")
	if err != nil {
		return err
	}
	return service.Serve(ctx, ln, mux)
}
