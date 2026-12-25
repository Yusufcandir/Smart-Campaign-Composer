package campaign

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

const maxEditBody = 64 << 10

// edit pazarlamacının değiştirebildiği her şeydir. nil olan kanal kapatılır.
type edit struct {
	base  int64
	sms   *smsEdit
	email *emailEdit
}

type (
	smsEdit struct {
		Body *string `json:"body"`
	}
	emailEdit struct {
		Subject *string `json:"subject"`
		Body    *string `json:"body"`
	}
)

var (
	errTooLarge = &requestError{http.StatusRequestEntityTooLarge, errorResponse{Code: "too_large", Message: "İstek en fazla 64 KB olabilir."}}
	errFormat   = &requestError{http.StatusBadRequest, errorResponse{Code: "bad_request",
		Message: `İstek UTF-8 ve {"base_version_id": 1, "sms": {"body": "..."}, "email": {"subject": "...", "body": "..."}} biçiminde JSON olmalı. Kapatılan kanal null yazılır, başka alan eklenemez.`}}
	errStale     = &requestError{http.StatusConflict, errorResponse{Code: "stale_version", Message: "Kampanyanın daha yeni bir versiyonu var. Onu açıp değişikliği yeniden yapın."}}
	errApproved  = &requestError{http.StatusConflict, errorResponse{Code: "already_approved", Message: "Onaylanmış kampanya değiştirilemez."}}
	errNoChannel = &requestError{http.StatusUnprocessableEntity, errorResponse{Code: "invalid_content", Message: "En az bir kanal açık olmalı."}}
)

// Edit POST /api/campaigns/{id}/versions isteğini yeni bir versiyon olarak kaydeder. Metin ve
// kanallar aynıysa da kaydeder; önizleme böyle yenilenir.
func Edit(pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			fail(w, errNotFound)
			return
		}
		e, err := readEdit(w, r)
		if err != nil {
			fail(w, err)
			return
		}
		c, err := save(r.Context(), pool, id, e)
		if err != nil {
			fail(w, err)
			return
		}
		respond(w, http.StatusCreated, c)
	}
}

func save(ctx context.Context, pool *pgxpool.Pool, id int64, e *edit) (c *campaignResponse, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var approved bool
		err := tx.QueryRow(ctx, `SELECT approved_version_id IS NOT NULL FROM campaigns WHERE id = $1 FOR UPDATE`, id).Scan(&approved)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if approved {
			return errApproved
		}
		// Ayrı sorgu şart: kilitle aynı sorguda okunsaydı kilit beklenirken eklenen versiyon görülmezdi.
		v, err := latest(ctx, tx, id)
		if err != nil {
			return err
		}
		if v.id != e.base {
			return errStale
		}
		if err := v.apply(e); err != nil {
			return err
		}
		v.no++
		v.asOf = Now()
		recipients, err := segment.Audience(ctx, tx, v.rule, v.asOf)
		if err != nil {
			return err
		}
		if err := v.insert(ctx, tx, recipients); err != nil {
			return err
		}
		c, err = v.response(recipients)
		return err
	})
	return c, err
}

// apply düzenlemeyi versiyona uygular. Kapatılan kanalın metni durur. Uzunluk burada
// denetlenmez; sınırı aşan metin kaydedilir, onayı önizleme engeller.
func (v *version) apply(e *edit) error {
	v.smsEnabled, v.emailEnabled = e.sms != nil, e.email != nil
	if !v.smsEnabled && !v.emailEnabled {
		return errNoChannel
	}
	invalid := map[string]string{}
	check := func(name string, field message.Field, text string) {
		if err := field.Validate(text); err != nil {
			invalid[name] = err.Error()
		}
	}
	if e.sms != nil {
		v.sms = *e.sms.Body
		check("sms.body", message.SMS, v.sms)
	}
	if e.email != nil {
		v.emailSubject, v.emailBody = *e.email.Subject, *e.email.Body
		check("email.subject", message.EmailSubject, v.emailSubject)
		check("email.body", message.EmailBody, v.emailBody)
	}
	if len(invalid) > 0 {
		return &requestError{http.StatusUnprocessableEntity,
			errorResponse{"invalid_content", "Metin kaydedilmedi, düzeltilmesi gereken alanlar var.", invalid}}
	}
	return nil
}

func readEdit(w http.ResponseWriter, r *http.Request) (*edit, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEditBody))
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		return nil, errTooLarge
	}
	if err != nil || !utf8.Valid(body) { // yoksa Türkçe harfler sessizce bozulurdu
		return nil, errFormat
	}
	// RawMessage alanın hiç yazılmamasını null'dan ayırır: yazılmayan alan boş kalır ve aşağıda
	// JSON sayılmaz. Unutulan kanal sessizce kapanmamalı.
	var req struct {
		BaseVersionID *int64          `json:"base_version_id"`
		SMS           json.RawMessage `json:"sms"`
		Email         json.RawMessage `json:"email"`
	}
	if strict(body, &req) != nil || req.BaseVersionID == nil {
		return nil, errFormat
	}
	e := edit{base: *req.BaseVersionID}
	if strict(req.SMS, &e.sms) != nil || strict(req.Email, &e.email) != nil ||
		e.sms != nil && e.sms.Body == nil || e.email != nil && (e.email.Subject == nil || e.email.Body == nil) {
		return nil, errFormat
	}
	return &e, nil
}

// strict tek bir JSON değeri okur, bilinmeyen alanı reddeder.
func strict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("JSON'dan sonra fazla veri var")
	}
	return nil
}
