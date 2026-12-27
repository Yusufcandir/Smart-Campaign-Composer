package campaign

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type statusResponse struct {
	Finished bool            `json:"finished"` // gönderilecek mesaj kalmadı
	Channels []channelStatus `json:"channels"` // yalnızca mesajı olan kanallar
}

// channelStatus kampanyanın bir kanaldaki mesajlarıdır. Her mesaj yediden yalnızca birinde sayılır.
type channelStatus struct {
	Channel   string `json:"channel"`
	Total     int    `json:"total"`
	Waiting   int    `json:"waiting"`  // hiç alınmadı
	Sending   int    `json:"sending"`  // bir worker'ın elinde
	Retrying  int    `json:"retrying"` // alındı, sonuç çıkmadı, yeniden denenecek
	Sent      int    `json:"sent"`
	Failed    int    `json:"failed"`    // kesin gitmedi
	Uncertain int    `json:"uncertain"` // gitmiş olabilir
	Skipped   int    `json:"skipped"`   // izin geri çekildi

	PausedSeconds    *int `json:"paused_seconds"`     // kanal durmuyorsa null
	NextRetrySeconds *int `json:"next_retry_seconds"` // yeniden denenecek mesaj yoksa null, sırası geldiyse 0
}

var errNotApproved = &requestError{http.StatusConflict, errorResponse{Code: "not_approved",
	Message: "Kampanya onaylanmadığı için gönderim durumu yok."}}

// Status GET /api/campaigns/{id}/status isteğine kanal başına mesaj sayılarını döner.
func Status(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			fail(w, errNotFound)
			return
		}
		s, err := sendingStatus(r.Context(), pool, id)
		if err != nil {
			fail(w, err)
			return
		}
		respond(w, http.StatusOK, s)
	}
}

func sendingStatus(ctx context.Context, db querier, id int64) (*statusResponse, error) {
	var approved bool
	err := db.QueryRow(ctx, `SELECT approved_at IS NOT NULL FROM campaigns WHERE id = $1`, id).Scan(&approved)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	if !approved {
		return nil, errNotApproved
	}
	// Denenmiş mesajı claim_no gösterir: 429 ve kurulamayan bağlantı attempts'i geri verir.
	// Süreler veritabanının saatiyle hesaplanır, paused_until'i de o yazar.
	rows, _ := db.Query(ctx, `
		SELECT ch.channel, count(*),
			count(*) FILTER (WHERE m.status = 'pending' AND m.claim_no = 0),
			count(*) FILTER (WHERE m.status = 'sending'),
			count(*) FILTER (WHERE m.status = 'pending' AND m.claim_no > 0),
			count(*) FILTER (WHERE m.status = 'sent'),
			count(*) FILTER (WHERE m.status = 'failed'),
			count(*) FILTER (WHERE m.status = 'uncertain'),
			count(*) FILTER (WHERE m.status = 'skipped'),
			CASE WHEN ch.paused_until > now() THEN ceil(extract(epoch FROM ch.paused_until - now()))::int END,
			ceil(extract(epoch FROM min(GREATEST(m.next_attempt_at - now(), '0'))
				FILTER (WHERE m.status = 'pending' AND m.claim_no > 0)))::int
		FROM messages m JOIN channels ch ON ch.channel = m.channel
		WHERE m.campaign_id = $1
		GROUP BY ch.channel, ch.paused_until ORDER BY ch.channel DESC`, id)
	channels, err := pgx.CollectRows(rows, pgx.RowToStructByPos[channelStatus])
	if err != nil {
		return nil, err
	}
	s := &statusResponse{true, channels}
	for _, c := range channels {
		if c.Waiting+c.Sending+c.Retrying > 0 {
			s.Finished = false
		}
	}
	return s, nil
}
