package campaign

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type listedCampaign struct {
	ID        int64     `json:"id"`
	Brief     string    `json:"brief"`
	CreatedAt time.Time `json:"created_at"`
	Status    string    `json:"status"`   // draft, queued, sending, finished
	Problems  int       `json:"problems"` // başarısız, belirsiz ve izni geri çekilen
}

// List GET /api/campaigns isteğine son 5 kampanyayı yeniden eskiye döner.
func List(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// queued kampanya sayfasındaki "Sırada" ile aynı kuraldır: her mesaj /status'taki waiting'dedir.
		rows, _ := pool.Query(r.Context(), `
			SELECT c.id, c.brief, c.created_at,
				CASE WHEN c.approved_at IS NULL THEN 'draft'
					WHEN m.open = 0 THEN 'finished'
					WHEN m.waiting = m.total THEN 'queued'
					ELSE 'sending' END,
				m.problems
			FROM (SELECT * FROM campaigns ORDER BY id DESC LIMIT 5) c
			CROSS JOIN LATERAL (
				SELECT count(*) AS total,
					count(*) FILTER (WHERE status IN ('pending', 'sending')) AS open,
					count(*) FILTER (WHERE status = 'pending' AND claim_no = 0) AS waiting,
					count(*) FILTER (WHERE status IN ('failed', 'uncertain', 'skipped')) AS problems
				FROM messages WHERE campaign_id = c.id) m
			ORDER BY c.id DESC`)
		campaigns, err := pgx.CollectRows(rows, pgx.RowToStructByPos[listedCampaign])
		if err != nil {
			fail(w, err)
			return
		}
		respond(w, http.StatusOK, map[string][]listedCampaign{"campaigns": campaigns})
	}
}
