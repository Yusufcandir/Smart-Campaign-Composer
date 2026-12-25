package campaign

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

type (
	campaignResponse struct {
		ID      int64           `json:"id"`
		Brief   string          `json:"brief"`
		Version versionResponse `json:"version"`
		Preview *preview        `json:"preview"`
	}
	versionResponse struct {
		ID         int64         `json:"id"`
		No         int           `json:"no"`
		AsOf       time.Time     `json:"as_of"`
		Recipients int           `json:"recipients"` // kaydedildiği andaki kişi sayısı
		SMS        smsResponse   `json:"sms"`
		Email      emailResponse `json:"email"`
	}
	smsResponse struct {
		Enabled bool   `json:"enabled"`
		Body    string `json:"body"`
	}
	emailResponse struct {
		Enabled bool   `json:"enabled"`
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}
	errorResponse struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
)

// Get GET /api/campaigns/{id} isteğine son versiyonu ve bugünkü kitledeki önizlemesini döner.
func Get(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			notFound(w)
			return
		}
		v, err := latest(r.Context(), pool, id)
		if errors.Is(err, pgx.ErrNoRows) {
			notFound(w)
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
		recipients, err := segment.Audience(r.Context(), pool, v.rule, v.asOf)
		if err != nil {
			internalError(w, err)
			return
		}
		p, err := v.preview(recipients)
		if err != nil {
			internalError(w, err)
			return
		}
		respond(w, http.StatusOK, campaignResponse{v.campaignID, v.brief, versionResponse{
			v.id, v.no, v.asOf.UTC(), v.recipients,
			smsResponse{v.smsEnabled, v.sms}, emailResponse{v.emailEnabled, v.emailSubject, v.emailBody}}, p})
	}
}

func notFound(w http.ResponseWriter) {
	respond(w, http.StatusNotFound, errorResponse{"not_found", "Kampanya bulunamadı."})
}

func internalError(w http.ResponseWriter, err error) {
	slog.Error("campaign request failed", "error", ErrorKind(err))
	respond(w, http.StatusInternalServerError, errorResponse{"internal", "Kampanya okunamadı. Yeniden deneyin."})
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
