// Command eval gerçek Claude'u hazır brief'lerle ölçer ve rapor yazar. Ücretlidir; key ister.
package main

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/db"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/eval"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/seed"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/service"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Eval durdu:", err)
		os.Exit(1)
	}
}

func run() error {
	slog.SetLogLoggerLevel(slog.LevelWarn) // başarılı çağrıların satırları ilerlemeyi boğmasın
	ctx, stop := service.SignalContext()
	defer stop()

	config, key, err := eval.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	if err := seed.Run(ctx, pool, eval.AsOf); err != nil {
		return err
	}

	client := llm.NewClaude(key, config.Model).WithEffort(config.SegmentEffort, config.ContentEffort)
	path, err := eval.Run(ctx, pool, client, config, os.Stdout)
	if path != "" {
		fmt.Println("Rapor:", strings.TrimPrefix(path, "/")) // container yolu, proje klasöründeki yolla aynı adlıdır
	}
	return err
}
