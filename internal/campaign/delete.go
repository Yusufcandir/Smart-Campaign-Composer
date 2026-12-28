package campaign

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	errDeleteFormat = &requestError{http.StatusBadRequest, errorResponse{Code: "bad_request",
		Message: "Adres, görülen versiyonu ?version_id=1 biçiminde taşımalı."}}
	errDeleteApproved = &requestError{http.StatusConflict, errorResponse{Code: "already_approved",
		Message: "Onaylanmış kampanya silinemez."}}
	errDeleteStale = &requestError{http.StatusConflict, errorResponse{Code: "stale_version",
		Message: "Kampanyanın daha yeni bir versiyonu var, kampanya silinmedi. Son versiyonu görüp yeniden silin."}}
)

// Delete DELETE /api/campaigns/{id}?version_id=1 isteğiyle onaylanmamış kampanyayı bütün versiyonlarıyla
// siler. version_id son versiyon değilse silmez, pazarlamacı görmediği versiyonu silmemelidir.
func Delete(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			fail(w, errNotFound)
			return
		}
		versionID, err := strconv.ParseInt(r.URL.Query().Get("version_id"), 10, 64)
		if err != nil || versionID < 1 {
			fail(w, errDeleteFormat)
			return
		}
		if err := remove(r.Context(), pool, id, versionID); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// remove onay ve düzenlemeyle aynı kilidi alır; kilitte bekleyen istek silinen kampanyayı bulamaz, 404 alır.
func remove(ctx context.Context, pool *pgxpool.Pool, id, versionID int64) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		approvedVersion, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if approvedVersion != nil {
			return errDeleteApproved
		}
		v, err := latest(ctx, tx, id)
		if err != nil {
			return err
		}
		if v.id != versionID {
			return errDeleteStale
		}
		if _, err := tx.Exec(ctx, `DELETE FROM campaign_versions WHERE campaign_id = $1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM campaigns WHERE id = $1`, id)
		return err
	})
}
