package campaign

import (
	"math"
	"net/http"
	"strconv"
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

type listResponse struct {
	Campaigns []listedCampaign `json:"campaigns"`
	More      bool             `json:"more"` // daha eskisi var
}

const listSize = 20

var errListFormat = &requestError{http.StatusBadRequest, errorResponse{Code: "bad_request",
	Message: "before 1 veya daha büyük bir kampanya numarası olmalı."}}

// List GET /api/campaigns isteğine en yeni 20 kampanyayı, ?before=21 varsa ondan eski 20 kampanyayı yeniden
// eskiye döner. Sayfa numarası olsaydı araya giren yeni veya silinen kampanya satırları kaydırırdı.
func List(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		before := int64(math.MaxInt64)
		if q := r.URL.Query(); q.Has("before") {
			var err error
			if before, err = strconv.ParseInt(q.Get("before"), 10, 64); err != nil || before < 1 {
				fail(w, errListFormat)
				return
			}
		}
		// queued kampanya sayfasındaki "Sırada" ile aynı kuraldır: her mesaj /status'taki waiting'dedir.
		rows, _ := pool.Query(r.Context(), `
			SELECT c.id, c.brief, c.created_at,
				CASE WHEN c.approved_at IS NULL THEN 'draft'
					WHEN m.open = 0 THEN 'finished'
					WHEN m.waiting = m.total THEN 'queued'
					ELSE 'sending' END,
				m.problems
			FROM (SELECT * FROM campaigns WHERE id < $1 ORDER BY id DESC LIMIT $2) c
			CROSS JOIN LATERAL (
				SELECT count(*) AS total,
					count(*) FILTER (WHERE status IN ('pending', 'sending')) AS open,
					count(*) FILTER (WHERE status = 'pending' AND claim_no = 0) AS waiting,
					count(*) FILTER (WHERE status IN ('failed', 'uncertain', 'skipped')) AS problems
				FROM messages WHERE campaign_id = c.id) m
			ORDER BY c.id DESC`, before, listSize+1) // bir fazlası daha eskisi olduğunu gösterir
		campaigns, err := pgx.CollectRows(rows, pgx.RowToStructByPos[listedCampaign])
		if err != nil {
			fail(w, err)
			return
		}
		more := len(campaigns) > listSize
		respond(w, http.StatusOK, listResponse{campaigns[:min(len(campaigns), listSize)], more})
	}
}
