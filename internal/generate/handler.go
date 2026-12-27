package generate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// Veritabanındaki campaigns_brief_length sınırıyla aynıdır.
	maxBrief = 2000
	// Her karakteri \uXXXX\uXXXX olarak yazılmış en uzun brief de sığar.
	maxBody = 32 << 10
)

// Okumayı bırakan tarayıcı üretimi ve kapanmayı bundan uzun bekletemez. Testler kısaltır.
var writeTimeout = 5 * time.Second

// Handler POST /api/generate isteğini olay akışı (SSE) olarak yanıtlar. Üretim, tarayıcı
// bağlantıyı kapatınca veya app iptal olunca durur. http.Server.Shutdown açık istekleri
// iptal etmez; app dinlenmeseydi kapanma, stream bitene kadar beklerdi.
func Handler(app context.Context, g *Generator) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		brief, err := readBrief(w, r)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			// Kampanya adreslerinin hatalarıyla aynı biçim.
			json.NewEncoder(w).Encode(struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}{"bad_request", err.Error()})
			return
		}

		ctx, cancel := context.WithCancelCause(r.Context())
		defer cancel(nil)
		defer context.AfterFunc(app, func() { cancel(errShutdown) })()

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		rc := http.NewResponseController(w)
		var failed error
		g.Run(ctx, brief, func(event string, data any) {
			if failed != nil {
				return
			}
			if failed = writeEvent(w, rc, event, data); failed != nil {
				slog.Info("browser stopped reading", "error", failed)
				cancel(failed)
			}
		})
	}
}

func writeEvent(w io.Writer, rc *http.ResponseController, event string, data any) error {
	payload, err := json.Marshal(data) // satır sonlarını \n olarak yazar, olay bölünmez
	if err != nil {
		return err
	}
	if err := rc.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, payload); err != nil {
		return err
	}
	return rc.Flush()
}

func readBrief(w http.ResponseWriter, r *http.Request) (string, error) {
	tooLong := fmt.Errorf("Brief en fazla %d karakter olabilir.", maxBrief)
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		return "", tooLong
	}
	if err != nil {
		return "", errors.New("İstek okunamadı.")
	}
	if !utf8.Valid(body) { // yoksa Türkçe harfler sessizce bozulurdu
		return "", errors.New("İstek UTF-8 olmalı.")
	}
	var req struct {
		Brief string `json:"brief"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return "", errors.New(`İstek {"brief": "..."} biçiminde JSON olmalı.`)
	}
	brief := strings.TrimSpace(req.Brief)
	switch {
	case brief == "":
		return "", errors.New("Brief boş olamaz.")
	case strings.ContainsRune(brief, 0): // PostgreSQL kaydedemez
		return "", errors.New("Brief geçersiz karakter içeriyor.")
	case utf8.RuneCountInString(brief) > maxBrief:
		return "", tooLong
	}
	return brief, nil
}
