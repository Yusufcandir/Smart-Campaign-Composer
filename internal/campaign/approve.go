package campaign

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// sendWindow dolunca gitmemiş mesaj artık gönderilmez.
const sendWindow = time.Hour

type approvalResponse struct {
	CampaignID int64     `json:"campaign_id"`
	VersionID  int64     `json:"version_id"`
	ApprovedAt time.Time `json:"approved_at"`
	Messages   int       `json:"messages"`
}

var (
	errApproveFormat = &requestError{http.StatusBadRequest, errorResponse{Code: "bad_request",
		Message: `İstek {"version_id": 1} biçiminde JSON olmalı, başka alan eklenemez.`}}
	errApproveStale = &requestError{http.StatusConflict, errorResponse{Code: "stale_version",
		Message: "Bu, kampanyanın son versiyonu değil. Son versiyonun önizlemesini açıp onu onaylayın."}}
	errOtherApproved = &requestError{http.StatusConflict, errorResponse{Code: "already_approved",
		Message: "Kampanya başka bir versiyonla onaylanmış."}}
)

// Approve POST /api/campaigns/{id}/approve isteğiyle görülen versiyonu onaylar ve mesajlarını
// kuyruğa yazar. Aynı istek tekrarlanırsa ilk sonucu döner.
func Approve(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			fail(w, errNotFound)
			return
		}
		var req struct {
			VersionID *int64 `json:"version_id"`
		}
		if err := readJSON(w, r, &req, errApproveFormat); err != nil {
			fail(w, err)
			return
		}
		if req.VersionID == nil {
			fail(w, errApproveFormat)
			return
		}
		approved, err := approve(r.Context(), pool, id, *req.VersionID)
		if err != nil {
			fail(w, err)
			return
		}
		respond(w, http.StatusOK, approved)
	}
}

func approve(ctx context.Context, pool *pgxpool.Pool, id, versionID int64) (approved *approvalResponse, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		approvedVersion, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if approvedVersion != nil {
			if *approvedVersion != versionID {
				return errOtherApproved
			}
			approved, err = approval(ctx, tx, id)
			return err
		}
		v, err := latest(ctx, tx, id)
		if err != nil {
			return err
		}
		if v.id != versionID {
			return errApproveStale
		}
		recipients, err := segment.Audience(ctx, tx, v.rule, v.asOf)
		if err != nil {
			return err
		}
		p, err := v.preview(recipients)
		if err != nil {
			return err
		}
		if !p.Current {
			return &requestError{http.StatusConflict, errorResponse{Code: "audience_changed", Recipients: &p.Recipients,
				Message: fmt.Sprintf("Kitle önizlemeden sonra değişti, bugün %d kişi. Önizlemeyi yenileyip yeniden onaylayın.", p.Recipients)}}
		}
		if !p.Approvable {
			return &requestError{http.StatusUnprocessableEntity, errorResponse{Code: "not_approvable", Blockers: p.Blockers,
				Message: "Kampanya bu hâliyle onaylanamaz."}}
		}
		if err := v.enqueue(ctx, tx, v.outgoing(recipients)); err != nil {
			return err
		}
		approved, err = approval(ctx, tx, id)
		return err
	})
	return approved, err
}

// enqueue kampanyayı onaylar ve mesajlarını yazar.
func (v *version) enqueue(ctx context.Context, tx pgx.Tx, messages []outgoing) error {
	var approvedAt time.Time
	// now() transaction'ın başıdır; kilit beklendiyse versiyonun kaydından bile önce olabilir.
	err := tx.QueryRow(ctx, `UPDATE campaigns SET approved_version_id = $1, approved_at = clock_timestamp()
		WHERE id = $2 RETURNING approved_at`, v.id, v.campaignID).Scan(&approvedAt)
	if err != nil {
		return err
	}
	_, err = tx.CopyFrom(ctx, pgx.Identifier{"messages"},
		[]string{"campaign_id", "version_id", "user_id", "channel", "destination", "subject", "body", "deadline_at"},
		pgx.CopyFromSlice(len(messages), func(i int) ([]any, error) {
			m := messages[i]
			var subject *string
			if m.channel == "email" {
				subject = &m.subject
			}
			return []any{v.campaignID, v.id, m.userID, m.channel, m.destination, subject, m.body, approvedAt.Add(sendWindow)}, nil
		}))
	return err
}

// approval kampanyanın onayıdır, onaylanmadıysa nil. Kampanya yoksa hata pgx.ErrNoRows'tur.
func approval(ctx context.Context, db querier, id int64) (*approvalResponse, error) {
	var versionID *int64
	var approvedAt *time.Time
	var messages int
	err := db.QueryRow(ctx, `SELECT approved_version_id, approved_at,
			(SELECT count(*) FROM messages WHERE campaign_id = c.id)
		FROM campaigns c WHERE id = $1`, id).Scan(&versionID, &approvedAt, &messages)
	if err != nil || versionID == nil {
		return nil, err
	}
	return &approvalResponse{id, *versionID, approvedAt.UTC(), messages}, nil
}
