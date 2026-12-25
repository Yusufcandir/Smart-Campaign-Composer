// Package service bütün binary'lerin ortak ihtiyacını tutar: health check,
// HTTP sunucusu ve düzgün kapanma.
package service

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
)

// Health, check başarılıysa 200, değilse 503 döner.
// Hata yanıta değil log'a yazılır; bağlantı bilgisi dışarı sızmaz. Docker birkaç saniyede bir
// sorduğu için süren hata yalnızca ilk görüldüğünde yazılır.
func Health(check func(context.Context) error) http.HandlerFunc {
	var failing atomic.Bool
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		if err := check(ctx); err != nil {
			if !failing.Swap(true) {
				slog.Error("health check failed", "error", err)
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"status":"unavailable"}`))
			return
		}
		failing.Store(false)
		w.Write([]byte(`{"status":"ok"}`))
	}
}

// SignalContext, Docker süreci durdurmak istediğinde iptal olur.
func SignalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
}

// Serve, ctx iptal olana kadar çalışır, sonra açık isteklerin bitmesini bekler.
func Serve(ctx context.Context, ln net.Listener, handler http.Handler) error {
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	slog.Info("listening", "addr", ln.Addr().String())

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// Compose'daki stop_grace_period (10 saniye) dolunca container zorla kapatılır.
	stopCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := srv.Shutdown(stopCtx); err != nil {
		return err
	}
	if err := <-failed; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
