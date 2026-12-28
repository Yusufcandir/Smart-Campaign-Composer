package campaign

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errDeleteApproved = &requestError{http.StatusConflict, errorResponse{Code: "already_approved",
	Message: "Onaylanmış kampanya silinemez."}}

// Delete DELETE /api/campaigns/{id} isteğiyle onaylanmamış kampanyayı bütün versiyonlarıyla siler.
func Delete(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			fail(w, errNotFound)
			return
		}
		if err := remove(r.Context(), pool, id); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// remove onay ve düzenlemeyle aynı kilidi alır; kilitte bekleyen istek silinen kampanyayı bulamaz, 404 alır.
func remove(ctx context.Context, pool *pgxpool.Pool, id int64) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		approvedVersion, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if approvedVersion != nil {
			return errDeleteApproved
		}
		if _, err := tx.Exec(ctx, `DELETE FROM campaign_versions WHERE campaign_id = $1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM campaigns WHERE id = $1`, id)
		return err
	})
}
