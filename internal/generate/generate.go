// Package generate brief'ten kitleyi ve mesaj içeriğini üretir, ilerlemeyi olay olarak bildirir.
package generate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/campaign"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/metrics"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// Sayfa 90 saniye olay gelmezse vazgeçer (web/src/api.ts). En uzun sessizlik reset'ten sonradır:
// maxBusyWait + contentTimeout + saveTimeout = 75 saniye. Bunlar uzarsa orası da uzamalı.
const (
	maxAttempts    = 2
	segmentTimeout = 30 * time.Second
	contentTimeout = 60 * time.Second
	saveTimeout    = 5 * time.Second

	// 429 ve 529'dan sonraki bekleme. SDK'nın kendi beklemesi retry ile birlikte kapalıdır.
	busyWait    = 2 * time.Second  // retry-after yoksa
	maxBusyWait = 10 * time.Second // retry-after bundan uzunsa beklenmez, hata gösterilir
)

// Calls LLM denemelerini sonucuna göre sayar. Hata türleri kind'ın attempt'ten çıkabilen değerleridir.
var Calls = metrics.New("counter", "campaign_llm_calls_total", "LLM attempts by step and result.",
	metrics.Label{Name: "step", Values: []string{"segment", "content"}},
	metrics.Label{Name: "result", Values: []string{"ok", "invalid_output", "unsupported", "unknown_brief", "busy",
		"refused", "permanent", "timeout", "canceled", "other"}})

// Generator iki LLM çağrısını, doğrulamayı ve yeniden denemeyi yürütür.
type Generator struct {
	Client   llm.Client
	Model    string // ekranda gösterilen ad
	Audience func(ctx context.Context, rule *segment.Rule, asOf time.Time) ([]segment.Recipient, error)
	Save     func(context.Context, campaign.Draft) (campaignID, versionID int64, err error)
}

// Tarayıcıya giden olayların verileri.
type (
	startEvent struct {
		Model string `json:"model"`
	}
	segmentEvent struct {
		Description     string   `json:"description"`
		Everyone        bool     `json:"everyone"`
		Recipients      int      `json:"recipients"`
		SMSRecipients   int      `json:"sms_recipients"`
		EmailRecipients int      `json:"email_recipients"`
		Warnings        []string `json:"warnings"`
	}
	textEvent struct {
		Field string `json:"field"`
		Text  string `json:"text"`
	}
	resetEvent struct {
		Reason  string `json:"reason"`
		Problem string `json:"problem"` // yalnızca sebep, eval raporu yazar
		Note    string `json:"note"`    // metin yeniden yazıldıysa sonuçta gösterilen, geçmiş zamanlı sebep
	}
	contentEvent struct {
		CampaignID   int64    `json:"campaign_id"`
		VersionID    int64    `json:"version_id"`
		SMS          string   `json:"sms"`
		EmailSubject string   `json:"email_subject"`
		EmailBody    string   `json:"email_body"`
		Warnings     []string `json:"warnings"`
	}
	errorEvent struct {
		Message  string        `json:"message"`
		Examples []llm.Example `json:"examples,omitempty"`
	}
)

// userError metni olduğu gibi pazarlamacıya gösterilebilen hatadır.
type userError string

func (e userError) Error() string { return string(e) }

const (
	errShutdown = userError("Sunucu kapanıyor. Biraz sonra yeniden deneyin.")
	errNobody   = userError("Bu kurala uyan ve SMS veya email ile ulaşılabilen kimse yok, bu yüzden metin üretilmedi. Brief'i değiştirip yeniden deneyin.")
	errAudience = userError("Kitle hesaplanamadı. Yeniden deneyin.")
	errSave     = userError("Kampanya kaydedilemedi. Brief'i yeniden gönderin.")
)

// invalidError çıktının kurallara uymadığını söyler. Metni modele geri verilir.
type invalidError struct {
	problem string
	fixable bool // metin yine de gösterilebilir: tek sorun uzunluk veya kitle tutarı
}

func (e *invalidError) Error() string { return e.problem }

// Run üretimi baştan sona yürütür. Son olay her zaman content veya error'dur.
func (g *Generator) Run(ctx context.Context, brief string, emit func(event string, data any)) {
	emit("start", startEvent{g.Model})
	if err := g.run(ctx, brief, emit); err != nil {
		slog.Warn("generation failed", "error", kind(err))
		emit("error", describe(err))
	}
}

func (g *Generator) run(ctx context.Context, brief string, emit func(string, any)) error {
	var (
		rule    *segment.Rule
		ignored []string
	)
	err := attempt(ctx, "segment", segmentTimeout, emit, llm.Request{Brief: brief}, g.Client.Segment,
		func(output string) (err error) {
			rule, ignored, err = segment.Parse([]byte(output))
			var unsupported *segment.UnsupportedError
			if err != nil && !errors.As(err, &unsupported) {
				return &invalidError{problem: err.Error()}
			}
			return err
		})
	if err != nil {
		return err
	}

	asOf := campaign.Now()
	recipients, err := g.Audience(ctx, rule, asOf)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err != nil {
		slog.Error("audience query failed", "error", err)
		return errAudience
	}
	var smsNames, emailNames []string
	for _, r := range recipients {
		if r.Phone != nil {
			smsNames = append(smsNames, r.FirstName)
		}
		if r.Email != nil {
			emailNames = append(emailNames, r.FirstName)
		}
	}
	warnings := []string{}
	for _, text := range ignored {
		warnings = append(warnings, fmt.Sprintf("Kitle seçiminde kullanılmadı: \"%s\". Bu bir kitle koşuluysa brief'i düzenleyip yeniden deneyin.", text))
	}
	emit("segment", segmentEvent{rule.Describe(), rule.Everyone(),
		len(recipients), len(smsNames), len(emailNames), warnings})
	if len(recipients) == 0 {
		return errNobody
	}

	content, err := g.content(ctx, rule, brief, smsNames, emailNames, emit)
	if err != nil {
		return err
	}

	// Metin eldeyken gelen kapanma kaydı engellemez; sayfa kapandıysa sahipsiz taslak bırakılmaz.
	if ctx.Err() != nil && !errors.Is(context.Cause(ctx), errShutdown) {
		return context.Cause(ctx)
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	content.CampaignID, content.VersionID, err = g.Save(saveCtx, campaign.Draft{
		Brief: brief, Rule: rule, SegmentWarnings: warnings, AsOf: asOf, Recipients: recipients,
		SMS: content.SMS, EmailSubject: content.EmailSubject, EmailBody: content.EmailBody,
	})
	if err != nil {
		slog.Error("campaign save failed", "error", campaign.ErrorKind(err))
		return errSave
	}
	emit("content", content)
	return nil
}

func (g *Generator) content(ctx context.Context, rule *segment.Rule, brief string,
	smsNames, emailNames []string, emit func(string, any)) (*contentEvent, error) {
	req := llm.Request{
		Brief:        brief,
		Audience:     rule.Describe(),
		SMS:          message.SMS.Limit(smsNames),
		EmailSubject: message.EmailSubject.Limit(emailNames),
	}
	call := func(ctx context.Context, req llm.Request) (string, error) {
		d := draft{emit: func(field, text string) { emit("text", textEvent{field, text}) }}
		return g.Client.Content(ctx, req, d.write)
	}

	// Tek sorunu uzunluk veya kitle tutarı olan metin elle düzeltilebilir, bu yüzden saklanır.
	// Önce tutarı yazmayan seçilir: uzunluk onayı zaten engeller, yanlış koşul gözden kaçabilir.
	var (
		best       *contentEvent
		bestSpend  bool
		bestExcess int
	)
	err := attempt(ctx, "content", contentTimeout, emit, req, call, func(output string) error {
		content, spend, err := parseContent(rule, brief, output)
		if err != nil {
			return err
		}
		excess, problem := checkLength(content, req, smsNames, emailNames)
		hasSpend := spend != ""
		if best == nil || bestSpend && !hasSpend || bestSpend == hasSpend && excess <= bestExcess {
			best, bestSpend, bestExcess = content, hasSpend, excess
		}
		if hasSpend && excess > 0 {
			problem = spend + ". " + problem
		} else if hasSpend {
			problem = spend
		}
		if problem != "" {
			return &invalidError{problem: problem, fixable: true}
		}
		return nil
	})
	if best == nil {
		return nil, err
	}
	var invalid *invalidError
	if err != nil && !(errors.As(err, &invalid) && invalid.fixable) {
		slog.Warn("second attempt failed, keeping first text", "error", kind(err))
		best.Warnings = append(best.Warnings, "Metin düzeltilemedi: ikinci deneme başarısız oldu, ilk metin gösteriliyor.")
	}
	return best, nil
}

// attempt çağrıyı en fazla iki kez dener. check çıktıyı doğrular; *invalidError dönerse
// çıktı ve nedeni ikinci denemede modele verilir.
func attempt(ctx context.Context, step string, timeout time.Duration, emit func(string, any), req llm.Request,
	call func(context.Context, llm.Request) (string, error), check func(output string) error) error {
	for n := 1; ; n++ {
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		output, err := call(callCtx, req)
		cancel()
		if err == nil {
			err = check(output)
		}
		if err == nil {
			Calls.Add(1, step, "ok")
			return nil
		}
		// İptalden önce: yarıda kalan deneme de sayılır.
		Calls.Add(1, step, kind(err))
		if ctx.Err() != nil { // sayfa kapandı veya sunucu kapanıyor
			return context.Cause(ctx)
		}
		wait, retry := retryAfter(err)
		if n == maxAttempts || !retry {
			return err
		}

		slog.Warn("llm attempt failed, retrying", "error", kind(err), "wait", wait)
		reason, problem := "Yanıt tamamlanamadı, yeniden deneniyor.", "İlk yanıt tamamlanamadı."
		note := problem
		var invalid *invalidError
		if errors.As(err, &invalid) {
			req.Previous, req.Problem = output, invalid.problem
			problem = invalid.problem
			reason = "Çıktı kurallara uymadı, yeniden yazılıyor: " + problem
			note = "İlk metinde sorun vardı. " + past.Replace(problem) + "."
		} else if wait > 0 {
			problem = "LLM yoğundu."
			note = problem
			reason = fmt.Sprintf("LLM şu an yoğun, %d saniye sonra yeniden denenecek.", seconds(wait))
		}
		emit("reset", resetEvent{reason, problem, note})

		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(wait):
		}
	}
}

// retryAfter hatanın yeniden denenip denenmeyeceğini ve önce ne kadar bekleneceğini söyler.
func retryAfter(err error) (wait time.Duration, retry bool) {
	var (
		unknown     *llm.UnknownBriefError
		unsupported *segment.UnsupportedError
		busy        *llm.BusyError
	)
	switch {
	case errors.Is(err, llm.ErrPermanent), errors.Is(err, llm.ErrRefused),
		errors.As(err, &unknown), errors.As(err, &unsupported):
		return 0, false
	case errors.As(err, &busy):
		if busy.RetryAfter <= 0 {
			return busyWait, true
		}
		return busy.RetryAfter, busy.RetryAfter <= maxBusyWait
	}
	return 0, true
}

// describe hatayı pazarlamacıya gösterilecek metne çevirir.
func describe(err error) errorEvent {
	var (
		user        userError
		invalid     *invalidError
		unknown     *llm.UnknownBriefError
		unsupported *segment.UnsupportedError
		busy        *llm.BusyError
	)
	switch {
	case errors.As(err, &user):
		return errorEvent{Message: user.Error()}
	case errors.As(err, &unsupported):
		return errorEvent{Message: unsupported.Error()}
	case errors.As(err, &unknown):
		return errorEvent{Message: unknown.Error(), Examples: unknown.Examples}
	case errors.As(err, &invalid):
		return errorEvent{Message: "Model iki denemede de kurallara uyan bir çıktı üretemedi: " + invalid.problem}
	case errors.As(err, &busy):
		if busy.RetryAfter > 0 {
			return errorEvent{Message: fmt.Sprintf("LLM şu an yoğun. %d saniye sonra yeniden deneyin.", seconds(busy.RetryAfter))}
		}
		return errorEvent{Message: "LLM şu an yoğun. Biraz sonra yeniden deneyin."}
	case errors.Is(err, llm.ErrRefused):
		return errorEvent{Message: "Model bu brief için yanıt vermeyi reddetti. Brief'i değiştirip yeniden deneyin."}
	case errors.Is(err, llm.ErrPermanent):
		return errorEvent{Message: "LLM isteği kabul edilmedi. API key'i, model adını, bakiyeyi ve harcama sınırını kontrol edin."}
	case errors.Is(err, context.DeadlineExceeded):
		return errorEvent{Message: "LLM zamanında yanıt vermedi. Yeniden deneyin."}
	}
	return errorEvent{Message: "LLM yanıtı alınamadı veya yarıda kesildi. Yeniden deneyin."}
}

// kind hatanın loga yazılan türüdür. Metni yazılmaz, brief'ten veya çıktıdan parça içerebilir.
func kind(err error) string {
	var (
		invalid     *invalidError
		unknown     *llm.UnknownBriefError
		unsupported *segment.UnsupportedError
		busy        *llm.BusyError
	)
	switch {
	case errors.Is(err, errShutdown):
		return "shutdown"
	case errors.Is(err, errNobody):
		return "empty_audience"
	case errors.Is(err, errAudience):
		return "audience_query"
	case errors.Is(err, errSave):
		return "save"
	case errors.As(err, &unsupported):
		return "unsupported"
	case errors.As(err, &unknown):
		return "unknown_brief"
	case errors.As(err, &invalid):
		return "invalid_output"
	case errors.As(err, &busy):
		return "busy"
	case errors.Is(err, llm.ErrRefused):
		return "refused"
	case errors.Is(err, llm.ErrPermanent):
		return "permanent"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	return "other"
}

func seconds(d time.Duration) int { return int(math.Ceil(d.Seconds())) }
