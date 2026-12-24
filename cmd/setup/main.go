// Command setup şemayı ve sahte kullanıcıları kurup çıkar. Tekrar çalıştırmak güvenlidir.
package main

import (
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/db"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/seed"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/service"
)

func main() {
	if err := run(); err != nil {
		slog.Error("setup failed", "error", err)
		os.Exit(1)
	}
	slog.Info("setup done")
}

func run() error {
	ctx, stop := service.SignalContext()
	defer stop()

	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	return seed.Run(ctx, pool, time.Now())
}
