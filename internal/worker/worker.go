package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/campaign"
)

const (
	pollDelay    = 50 * time.Millisecond // iki alma arasında; boş kuyrukta da, dolu slotta da aynı
	errorDelay   = time.Second           // veritabanı hatasından sonra
	cleanupDelay = time.Second
	logDelay     = 30 * time.Second // aynı hata için iki satır arası
)

// Run ctx iptal olana kadar kuyruktaki mesajları gönderir. Sonra yeni mesaj almaz, başlamış
// denemelerin bitip slotlarının boşalmasını bekler. En kötü durumda sendTimeout+finishTimeout,
// yani 8 saniye sürer. pool ancak Run döndükten sonra kapatılmalıdır.
func Run(ctx context.Context, pool *pgxpool.Pool, providerURL string) {
	q, c, errs := NewQueue(pool), NewClient(providerURL), &errorLog{}
	defer c.transport.CloseIdleConnections()
	var wg sync.WaitGroup
	defer wg.Wait()

	wg.Go(func() {
		for ctx.Err() == nil {
			if err := q.Cleanup(ctx); err != nil {
				errs.add("cleanup", campaign.ErrorKind(err))
			}
			sleep(ctx, cleanupDelay)
		}
	})
	for _, channel := range []string{"sms", "email"} {
		wg.Go(func() {
			for ctx.Err() == nil {
				deliveries, err := q.Claim(ctx, channel)
				for _, d := range deliveries {
					wg.Go(func() {
						r := Result{Outcome: Unsent, Error: "shutdown"}
						if ctx.Err() == nil {
							if r = c.Send(d); r.Outcome != Sent {
								errs.add("send", r.Error)
							}
							if r.RetryAfterError != "" {
								errs.add("retry_after", r.RetryAfterError)
							}
						}
						if err := q.Finish(ctx, d, r); err != nil {
							errs.add("finish", campaign.ErrorKind(err))
						}
					})
				}
				if err != nil {
					errs.add("claim", campaign.ErrorKind(err))
					sleep(ctx, errorDelay)
					continue
				}
				sleep(ctx, pollDelay)
			}
		})
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// errorLog sürekli yinelenen hatayı 30 saniyede bir satıra indirir. Yalnızca hatanın türü yazılır.
type errorLog struct {
	mu   sync.Mutex
	seen map[[2]string]*repeated
}

type repeated struct {
	count  int // son satırdan beri
	logged time.Time
}

func (l *errorLog) add(step, kind string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.seen == nil {
		l.seen = map[[2]string]*repeated{}
	}
	key := [2]string{step, kind}
	r := l.seen[key]
	if r == nil {
		r = &repeated{}
		l.seen[key] = r
	}
	r.count++
	if !r.logged.IsZero() && time.Since(r.logged) < logDelay {
		return
	}
	slog.Warn("worker error", "step", step, "error", kind, "count", r.count)
	r.count, r.logged = 0, time.Now()
}
