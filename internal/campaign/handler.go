package campaign

import (
	"context"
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
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields,omitempty"` // geçersiz alan ve sorunu
	}
)

// Get GET /api/campaigns/{id} isteğine son versiyonu ve bugünkü kitledeki önizlemesini döner.
func Get(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			fail(w, errNotFound)
			return
		}
		c, err := read(r.Context(), pool, id)
		if err != nil {
			fail(w, err)
			return
		}
		respond(w, http.StatusOK, c)
	}
}

func read(ctx context.Context, pool *pgxpool.Pool, id int64) (*campaignResponse, error) {
	v, err := latest(ctx, pool, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	recipients, err := segment.Audience(ctx, pool, v.rule, v.asOf)
	if err != nil {
		return nil, err
	}
	return v.response(recipients)
}

// response versiyonu ve bu alıcılardaki önizlemesini döner.
func (v *version) response(recipients []segment.Recipient) (*campaignResponse, error) {
	p, err := v.preview(recipients)
	if err != nil {
		return nil, err
	}
	return &campaignResponse{v.campaignID, v.brief, versionResponse{
		v.id, v.no, v.asOf.UTC(), v.recipients,
		smsResponse{v.smsEnabled, v.sms}, emailResponse{v.emailEnabled, v.emailSubject, v.emailBody}}, p}, nil
}

// requestError pazarlamacıya olduğu gibi gösterilebilen hatadır.
type requestError struct {
	status int
	errorResponse
}

func (e *requestError) Error() string { return e.Code }

var errNotFound = &requestError{http.StatusNotFound, errorResponse{Code: "not_found", Message: "Kampanya bulunamadı."}}

func fail(w http.ResponseWriter, err error) {
	var known *requestError
	if errors.As(err, &known) {
		respond(w, known.status, known.errorResponse)
		return
	}
	slog.Error("campaign request failed", "error", ErrorKind(err))
	respond(w, http.StatusInternalServerError, errorResponse{Code: "internal", Message: "İşlem tamamlanamadı. Yeniden deneyin."})
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
