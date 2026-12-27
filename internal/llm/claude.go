package llm

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/metrics"
)

// DefaultModel LLM_MODEL verilmediğinde kullanılır.
const DefaultModel = string(anthropic.ModelClaudeHaiku5_5)

// MaxTokens tek çağrının çıktı sınırıdır, düşünme de dahildir.
const MaxTokens = 8192

// Uygulamanın kullandığı effort ayarları. Eval başka bir değeri WithEffort ile dener.
const (
	SegmentEffort = string(anthropic.OutputConfigEffortHigh)
	ContentEffort = string(anthropic.OutputConfigEffortMedium)
)

var (
	//go:embed prompts/segment.txt
	segmentPrompt string
	//go:embed prompts/content.txt
	contentPrompt string
	//go:embed prompts/segment.json
	segmentSchemaJSON []byte
	//go:embed prompts/content.json
	contentSchemaJSON []byte

	segmentSchema = mustSchema(segmentSchemaJSON)
	contentSchema = mustSchema(contentSchemaJSON)
)

// Tokens Claude'un bildirdiği tokenları sayar; düşünme output'un içindedir. Mock saymaz.
var Tokens = metrics.New("counter", "campaign_llm_tokens_total", "Tokens reported by Claude by step and direction.",
	metrics.Label{Name: "step", Values: []string{"segment", "content"}},
	metrics.Label{Name: "direction", Values: []string{"input", "output"}})

// Claude gerçek Claude API istemcisidir.
type Claude struct {
	client                       anthropic.Client
	model                        string
	segmentEffort, contentEffort string
}

// NewClaude istemciyi kurar, istek atmaz. SDK'nın ortam değişkenlerini kendi okuması
// kapalıdır; adres ve kimlik fark edilmeden değişemez.
func NewClaude(key, model string, opts ...option.RequestOption) *Claude {
	return &Claude{
		client: anthropic.NewClient(append([]option.RequestOption{
			option.WithoutEnvironmentDefaults(),
			option.WithAPIKey(key),
			option.WithMaxRetries(0), // yeniden denemeyi çağıran yönetir
		}, opts...)...),
		model:         model,
		segmentEffort: SegmentEffort,
		contentEffort: ContentEffort,
	}
}

// WithEffort effort ayarları değiştirilmiş bir kopya döner.
func (c Claude) WithEffort(segment, content string) *Claude {
	c.segmentEffort, c.contentEffort = segment, content
	return &c
}

// PromptHashes iki çağrının system prompt'unun ve şemasının özetidir; hangi metnin ölçüldüğünü belli eder.
func PromptHashes() (segment, content string) {
	hash := func(prompt string, schema []byte) string {
		sum := sha256.Sum256(append([]byte(prompt+"\x00"), schema...))
		return hex.EncodeToString(sum[:6])
	}
	return hash(segmentPrompt, segmentSchemaJSON), hash(contentPrompt, contentSchemaJSON)
}

// input user mesajıdır. Brief system prompt'a girmez, JSON değeri olarak gider.
type input struct {
	Brief    string  `json:"brief"`
	Audience string  `json:"audience,omitempty"`
	Limits   *limits `json:"limits,omitempty"`
	Previous string  `json:"previous_output,omitempty"`
	Problem  string  `json:"problem,omitempty"`
}

type limits struct {
	SMS          limit `json:"sms"`
	EmailSubject limit `json:"email_subject"`
}

type limit struct {
	Max  int `json:"max"`
	Name int `json:"name"`
}

func (c *Claude) Segment(ctx context.Context, req Request) (string, error) {
	return c.call(ctx, "segment", c.segmentEffort, segmentPrompt, segmentSchema,
		input{Brief: req.Brief, Previous: req.Previous, Problem: req.Problem}, func(string) {})
}

func (c *Claude) Content(ctx context.Context, req Request, onChunk func(string)) (string, error) {
	toLimit := func(l message.Limit) limit { return limit{l.Max, l.Name} }
	return c.call(ctx, "content", c.contentEffort, contentPrompt, contentSchema,
		input{Brief: req.Brief, Audience: req.Audience, Previous: req.Previous, Problem: req.Problem,
			Limits: &limits{toLimit(req.SMS), toLimit(req.EmailSubject)}}, onChunk)
}

// call tek istek atar, metni parça parça onChunk'a verir ve çağrıyı loglar. Logda brief,
// çıktı ve API'nin hata metni yoktur; hata metni isteğin bir parçasını içerebilir.
func (c *Claude) call(ctx context.Context, name, effort string,
	system string, schema map[string]any, in input, onChunk func(string)) (string, error) {
	var user bytes.Buffer
	enc := json.NewEncoder(&user)
	enc.SetEscapeHTML(false) // yoksa brief'teki bağlantının & işareti \u0026 olurdu
	if err := enc.Encode(in); err != nil {
		return "", err
	}

	start := time.Now()
	var res *http.Response
	stream := c.client.Messages.NewStreaming(ctx, anthropic.MessageNewParams{
		Model:     anthropic.Model(c.model),
		MaxTokens: MaxTokens,
		System:    []anthropic.TextBlockParam{{Text: system}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(user.String()))},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffort(effort),
			Format: anthropic.JSONOutputFormatParam{Schema: schema},
		},
	}, option.WithResponseInto(&res))
	defer stream.Close()

	var (
		text                          strings.Builder
		stop                          anthropic.StopReason
		inTokens, outTokens, thinking int64
	)
	for stream.Next() {
		switch event := stream.Current().AsAny().(type) {
		case anthropic.MessageStartEvent:
			inTokens, outTokens = event.Message.Usage.InputTokens, event.Message.Usage.OutputTokens
		case anthropic.ContentBlockDeltaEvent: // düşünme parçaları metin değildir, atlanır
			if delta, ok := event.Delta.AsAny().(anthropic.TextDelta); ok {
				text.WriteString(delta.Text)
				onChunk(delta.Text)
			}
		case anthropic.MessageDeltaEvent: // sayılar o ana kadarki toplamdır
			stop = event.Delta.StopReason
			inTokens, outTokens = max(inTokens, event.Usage.InputTokens), event.Usage.OutputTokens
			thinking = event.Usage.OutputTokensDetails.ThinkingTokens
		}
	}

	// Hata veren ve yarıda kopan çağrının bilinen tokenları da faturadadır.
	Tokens.Add(inTokens, name, "input")
	Tokens.Add(outTokens, name, "output")

	attrs := []slog.Attr{slog.String("call", name), slog.String("model", c.model),
		slog.Int64("ms", time.Since(start).Milliseconds()), slog.Int64("input_tokens", inTokens),
		slog.Int64("output_tokens", outTokens), slog.Int64("thinking_tokens", thinking),
		slog.String("stop_reason", string(stop))}
	if res != nil {
		attrs = append(attrs, slog.String("request_id", res.Header.Get("request-id")))
	}
	level := slog.LevelInfo
	kind, err := result(stream.Err(), stop)
	if err != nil {
		level = slog.LevelWarn
		attrs = append(attrs, slog.String("error", kind))
		if api := (*anthropic.Error)(nil); errors.As(stream.Err(), &api) {
			attrs = append(attrs, slog.Int("status", api.StatusCode), slog.String("error_code", string(api.ErrorCode())))
		}
	}
	slog.LogAttrs(context.WithoutCancel(ctx), level, "llm call", attrs...)
	if err != nil {
		return "", err
	}
	return text.String(), nil
}

// result stream'in sonucunu bu paketin hatalarına çevirir. kind loga yazılan türdür.
func result(err error, stop anthropic.StopReason) (kind string, _ error) {
	var api *anthropic.Error
	switch {
	case errors.As(err, &api):
		return classify(api)
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", context.DeadlineExceeded
	case errors.Is(err, context.Canceled):
		return "canceled", context.Canceled
	case err != nil:
		return "connection", errors.New("claude bağlantısı kurulamadı veya koptu")
	case stop == anthropic.StopReasonRefusal:
		return "refusal", ErrRefused
	case stop != anthropic.StopReasonEndTurn:
		// Bağlantı erken ama düzgün kapanırsa SDK hata vermez, stop boş kalır.
		return "incomplete", errors.New("claude yanıtı tamamlanmadı")
	}
	return "", nil
}

// classify önce hata koduna ve tipine bakar: aylık harcama sınırı da 429'dur, stream
// içindeki hatada ise HTTP kodu 200'dür.
func classify(api *anthropic.Error) (kind string, _ error) {
	kind = string(api.Type())
	if kind == "" {
		kind = "http"
	}
	if api.ErrorCode() == anthropic.ErrorCodeEnforcedSpendLimitReached {
		return kind, ErrPermanent
	}
	switch api.Type() {
	case anthropic.ErrorTypeRateLimitError, anthropic.ErrorTypeOverloadedError:
		return kind, &BusyError{retryAfter(api.Response)}
	case anthropic.ErrorTypeAPIError, anthropic.ErrorTypeTimeoutError:
		return kind, errors.New("claude geçici hata verdi")
	case anthropic.ErrorTypeInvalidRequestError, anthropic.ErrorTypeAuthenticationError,
		anthropic.ErrorTypeBillingError, anthropic.ErrorTypePermissionError, anthropic.ErrorTypeNotFoundError:
		return kind, ErrPermanent
	}
	switch { // tip yok veya yeni
	case api.StatusCode == http.StatusTooManyRequests, api.StatusCode == 529:
		return kind, &BusyError{retryAfter(api.Response)}
	case api.StatusCode >= 400 && api.StatusCode < 500:
		return kind, ErrPermanent
	}
	return kind, errors.New("claude geçici hata verdi")
}

// retryAfter saniye değerini okur; yoksa veya geçersizse 0.
func retryAfter(res *http.Response) time.Duration {
	if res == nil {
		return 0
	}
	seconds, err := strconv.Atoi(res.Header.Get("retry-after"))
	if err != nil || seconds < 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// mustSchema alanları ham JSON olarak tutar. Model alanları şemadaki sırayla yazar;
// Go map'i sırayı bozar, email SMS'ten önce akardı.
func mustSchema(data []byte) map[string]any {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		panic(fmt.Sprintf("llm şeması bozuk: %v", err))
	}
	schema := make(map[string]any, len(fields))
	for name, value := range fields {
		schema[name] = value
	}
	return schema
}
