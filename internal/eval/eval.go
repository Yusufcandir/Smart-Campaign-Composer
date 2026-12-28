package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/campaign"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/generate"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// AsOf seed'in ve bütün sürelerin sayıldığı sabit andır; aynı kural hep aynı kişileri seçer.
var AsOf = time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)

// Bir denemenin sonucu. İlk üçü çalışması, sonraki üçü durması gereken brief içindir.
const (
	rightAudience = "doğru kitle"
	wrongAudience = "yanlış kitle"
	needlessStop  = "gereksiz durdu"
	rightStop     = "doğru durdu"
	wrongKind     = "durdu, tür yanlış"
	noStop        = "durmadı"
	failed        = "hata" // Claude'dan geçerli bir kural alınamadı
)

// request modelin unsupported listesindeki bir öğedir.
type request struct{ Kind, Text string }

// attempt bir brief'in tek denemesidir.
type attempt struct {
	outcome        string
	rule           string // kuralın okunur cümlesi
	missing, extra int    // beklenene göre
	requests       []request
	warnings       []string // kitle uyarıları
	retries        []string // yeniden denemelerin nedeni
	segmentCalls   int
	contentCalls   int
	err            string // kullanıcının göreceği hata

	texts                           bool // metin üretildi
	sms, subject, body              string
	missingRates                    []string // brief'te olup metinlerin birinde olmayan oran veya bağlantı
	draftExtras, shownExtras        []string // brief'te olmayan oran veya bağlantı; drafts bütün çıktılardır
	draftsOverLimit, shownOverLimit int      // SMS
	firstRead                       bool     // okunabilen bir ilk çıktı var
	firstSpend, shownSpend          []string // metne yazılan kitle tutarı
	missingOffer                    []string // teklif tutarının geçmediği metinler
	missingCart                     []string // kitle sepetine ürün ekleyenlerken sepetten söz etmeyen metinler
	hurries                         bool     // metinlerde "kaçırma" geçiyor
	waits                           bool     // metinlerde "seni bekliyor" veya "sizi bekliyor" geçiyor

	took    time.Duration
	tokens  tokens
	unknown int // token sayısı eksik olabilecek çağrı
}

type tokens struct{ segmentIn, segmentOut, contentIn, contentOut int64 }

func readTokens() tokens {
	return tokens{llm.Tokens.Value("segment", "input"), llm.Tokens.Value("segment", "output"),
		llm.Tokens.Value("content", "input"), llm.Tokens.Value("content", "output")}
}

func (t tokens) in() int64  { return t.segmentIn + t.contentIn }
func (t tokens) out() int64 { return t.segmentOut + t.contentOut }
func (t tokens) minus(u tokens) tokens {
	return tokens{t.segmentIn - u.segmentIn, t.segmentOut - u.segmentOut, t.contentIn - u.contentIn, t.contentOut - u.contentOut}
}

// recorder asıl istemciyi çağırır ve doğrulamadan önceki ham çıktıları saklar.
type recorder struct {
	llm.Client
	segments, contents []output
	unknown            int
	permanent          bool
}

type output struct {
	req  llm.Request
	text string // hata varsa boş
}

func (r *recorder) Segment(ctx context.Context, req llm.Request) (string, error) {
	text, err := r.Client.Segment(ctx, req)
	r.segments = append(r.segments, output{req, text})
	r.note(err)
	return text, err
}

func (r *recorder) Content(ctx context.Context, req llm.Request, onChunk func(string)) (string, error) {
	text, err := r.Client.Content(ctx, req, onChunk)
	r.contents = append(r.contents, output{req, text})
	r.note(err)
	return text, err
}

func (r *recorder) note(err error) {
	var busy *llm.BusyError
	switch {
	case errors.Is(err, llm.ErrPermanent):
		r.permanent = true
	case err != nil && !errors.As(err, &busy) && !errors.Is(err, llm.ErrRefused):
		r.unknown++ // yarıda kopan çağrının son çıktı sayısı gelmez
	}
}

// Run bütün brief'leri sırayla dener ve raporun yolunu döner. Rapor her denemeden sonra yeniden
// yazılır; hata veya kapanma o ana kadarki sonucu kaybettirmez.
func Run(ctx context.Context, pool *pgxpool.Pool, client llm.Client, c Config, log io.Writer) (path string, err error) {
	expected := map[string][]segment.Recipient{}
	for _, b := range c.Briefs {
		if b.Rule == nil {
			continue
		}
		if expected[b.ID], err = segment.Audience(ctx, pool, b.Rule, AsOf); err != nil {
			return "", err
		}
		if len(expected[b.ID]) == 0 { // boş kitlede üretim zaten durur
			return "", fmt.Errorf("%s: beklenen kural kimseyi seçmiyor", b.ID)
		}
	}

	calls, cost := c.estimate()
	fmt.Fprintf(log, "Model: %s, effort: kitle %s, metin %s\n", c.Model, c.SegmentEffort, c.ContentEffort)
	fmt.Fprintf(log, "%d brief x %d deneme: yaklaşık %d çağrı, yeniden denemelerle en çok %d\n",
		len(c.Briefs), c.Repeat, calls, len(c.Briefs)*c.Repeat*4)
	fmt.Fprintf(log, "Tahmini maliyet: $%.3f, sınır: $%.3f\n\n", cost, c.MaxCost)

	r := &report{Config: c, started: time.Now().UTC(), before: readTokens(), expected: expected, attempts: map[string][]attempt{}, status: "yarıda kaldı"}
	r.path = filepath.Join(c.Dir, fmt.Sprintf("%s-%s-%s-%s.md", r.started.Format("20060102-150405"), c.Model, c.SegmentEffort, c.ContentEffort))
	if err := r.write(); err != nil { // yazılamayacaksa ücretli çağrı başlamasın
		return "", err
	}

	total, done := len(c.Briefs)*c.Repeat, 0
	for n := range c.Repeat { // önce her brief bir kez: sınır erken gelirse listenin sonu hiç denenmemiş olmaz
		for _, b := range c.Briefs {
			if r.reserved()+c.worstRun() > c.MaxCost {
				r.status = fmt.Sprintf("maliyet sınırında durdu, %d denemenin %d'i yapıldı", total, done)
				fmt.Fprintf(log, "\nMaliyet sınırı: harcanan $%.4f, sıradaki deneme sınırı aşabilirdi.\n", r.cost())
				return r.path, r.write()
			}
			a, permanent, err := try(ctx, pool, client, b, expected[b.ID])
			if err != nil {
				return r.path, errors.Join(err, r.write())
			}
			done++
			r.attempts[b.ID] = append(r.attempts[b.ID], a)
			fmt.Fprintf(log, "[%d/%d] %s, deneme %d: %s (%.1f sn, toplam $%.4f)\n", done, total, b.ID, n+1, a.outcome, a.took.Seconds(), r.cost())
			if permanent {
				r.status = "Claude isteği kabul etmediği için durdu"
				return r.path, errors.Join(errors.New("claude isteği kabul etmedi: key'i, model adını, bakiyeyi ve harcama sınırını kontrol edin"), r.write())
			}
			if err := r.write(); err != nil {
				return r.path, err
			}
		}
	}
	r.status = "tamamlandı"
	fmt.Fprintf(log, "\nMaliyet: $%.4f\n", r.cost())
	return r.path, r.write()
}

// try brief'i uygulamanın kendi üretim koduyla bir kez çalıştırır. Yalnızca eval'in kendisi
// ilerleyemiyorsa err döner; Claude'un hatası sonuca yazılır.
func try(ctx context.Context, pool *pgxpool.Pool, client llm.Client, b Brief, expected []segment.Recipient) (a attempt, permanent bool, err error) {
	rec := &recorder{Client: client}
	var (
		selected []segment.Recipient
		queried  bool
		dbErr    error
	)
	g := &generate.Generator{Client: rec,
		Audience: func(ctx context.Context, rule *segment.Rule, _ time.Time) ([]segment.Recipient, error) {
			queried, a.rule = true, rule.Describe()
			selected, dbErr = segment.Audience(ctx, pool, rule, AsOf)
			return selected, dbErr
		},
		Save: func(context.Context, campaign.Draft) (int64, int64, error) { return 0, 0, nil },
	}
	before, start := readTokens(), time.Now()
	g.Run(ctx, b.Brief, func(event string, data any) { a.read(event, data) })
	a.took, a.tokens = time.Since(start), readTokens().minus(before)
	if ctx.Err() != nil {
		return a, false, errors.New("eval durduruldu")
	}
	if dbErr != nil {
		return a, false, dbErr
	}
	a.segmentCalls, a.contentCalls, a.unknown = len(rec.segments), len(rec.contents), rec.unknown

	last := rec.segments[len(rec.segments)-1].text
	var unsupported *segment.UnsupportedError
	_, _, parseErr := segment.Parse([]byte(last))
	if parseErr == nil || errors.As(parseErr, &unsupported) {
		var raw struct{ Unsupported []request }
		json.Unmarshal([]byte(last), &raw)
		a.requests = raw.Unsupported
	}
	switch {
	case queried && b.Rule == nil:
		a.outcome = noStop
	case queried:
		a.missing, a.extra = difference(expected, selected)
		a.outcome = rightAudience
		if a.missing+a.extra > 0 {
			a.outcome = wrongAudience
		}
	case unsupported == nil:
		a.outcome = failed
	case b.Rule != nil:
		a.outcome = needlessStop
	default:
		a.outcome = rightStop
		if !slices.Equal(kinds(a.requests), slices.Sorted(slices.Values(b.Stop))) {
			a.outcome = wrongKind
		}
	}
	a.checkTexts(b, rec.contents)
	return a, rec.permanent, nil
}

// read üretimin tarayıcıya giden olaylarını okur; alan adları API'nin JSON'undakilerdir.
func (a *attempt) read(event string, data any) {
	var e struct {
		Warnings     []string
		Problem      string
		Message      string
		SMS          string
		EmailSubject string `json:"email_subject"`
		EmailBody    string `json:"email_body"`
	}
	raw, _ := json.Marshal(data)
	json.Unmarshal(raw, &e)
	switch event {
	case "segment":
		a.warnings = e.Warnings
	case "reset":
		a.retries = append(a.retries, e.Problem)
	case "error":
		a.err = e.Message
	case "content":
		a.texts, a.sms, a.subject, a.body = true, e.SMS, e.EmailSubject, e.EmailBody
	}
}

// mentions stem'in metinde ekli veya büyük harfli de olsa geçtiğini söyler.
func mentions(text, stem string) bool {
	return strings.Contains(strings.ToLowerSpecial(unicode.TurkishCase, text), stem)
}

// checkTexts metinlerde kodla denetlenebilenleri sayar. Hitap ve üslup raporda elle okunur.
func (a *attempt) checkTexts(b Brief, drafts []output) {
	want := facts(b.Brief)
	for _, d := range drafts {
		var f struct {
			SMS          string
			EmailSubject string `json:"email_subject"`
			EmailBody    string `json:"email_body"`
		}
		if json.Unmarshal([]byte(d.text), &f) != nil {
			continue
		}
		all := f.SMS + "\n" + f.EmailSubject + "\n" + f.EmailBody
		if !a.firstRead && b.limitsSpend() {
			a.firstSpend = b.Rule.SpendIn(b.Brief, all)
		}
		a.firstRead = true
		a.draftExtras = append(a.draftExtras, absent(facts(all), want)...)
		if d.req.SMS.Excess(f.SMS) > 0 {
			a.draftsOverLimit++
		}
	}
	if !a.texts {
		return
	}
	email := facts(a.subject + "\n" + a.body)
	a.shownExtras = absent(append(facts(a.sms), email...), want)
	for _, fact := range absent(want, facts(a.sms)) {
		a.missingRates = append(a.missingRates, "SMS'te "+fact)
	}
	for _, fact := range absent(want, email) {
		a.missingRates = append(a.missingRates, "email'de "+fact)
	}
	if drafts[0].req.SMS.Excess(a.sms) > 0 {
		a.shownOverLimit = 1
	}
	if b.limitsSpend() {
		a.shownSpend = b.Rule.SpendIn(b.Brief, a.sms+"\n"+a.subject+"\n"+a.body)
	}
	// Sepet, "kaçırma" ve "bekliyor" yalnızca ölçümdür, uygulama bunları denetlemez.
	if b.aimsAtCart() {
		if !mentions(a.sms, "sepet") {
			a.missingCart = append(a.missingCart, "SMS'te")
		}
		if !mentions(a.subject+"\n"+a.body, "sepet") {
			a.missingCart = append(a.missingCart, "email'de")
		}
	}
	all := a.sms + "\n" + a.subject + "\n" + a.body
	a.hurries = mentions(all, "kaçırma")
	a.waits = mentions(all, "seni bekliyor") || mentions(all, "sizi bekliyor")
	if b.OfferTL != 0 {
		offer := float64(b.OfferTL)
		if !slices.Contains(message.Amounts(a.sms), offer) {
			a.missingOffer = append(a.missingOffer, fmt.Sprintf("SMS'te %d TL", b.OfferTL))
		}
		if !slices.Contains(message.Amounts(a.subject+"\n"+a.body), offer) {
			a.missingOffer = append(a.missingOffer, fmt.Sprintf("email'de %d TL", b.OfferTL))
		}
	}
}

// facts metindeki oranlar ve bağlantılardır; uygulamanın denetimiyle aynı fonksiyonlar bulur.
func facts(text string) []string {
	var all []string
	for _, rate := range message.Rates(text) {
		all = append(all, "%"+rate)
	}
	return append(all, message.Links(text)...)
}

// absent items içinde olup in içinde olmayanlardır.
func absent(items, in []string) []string {
	var out []string
	for _, item := range items {
		if !slices.Contains(in, item) && !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	return out
}

// difference beklenende olup seçilmeyen ve seçilip beklenende olmayan kişi sayısıdır.
func difference(expected, selected []segment.Recipient) (missing, extra int) {
	want := map[int64]bool{}
	for _, r := range expected {
		want[r.UserID] = true
	}
	for _, r := range selected {
		if want[r.UserID] {
			delete(want, r.UserID)
		} else {
			extra++
		}
	}
	return len(want), extra
}

// kinds durduran türlerdir; content üretimi durdurmaz.
func kinds(requests []request) []string {
	var all []string
	for _, r := range requests {
		if r.Kind != "content" && !slices.Contains(all, r.Kind) {
			all = append(all, r.Kind)
		}
	}
	slices.Sort(all)
	return all
}

func (r *report) write() error { return os.WriteFile(r.path, []byte(r.markdown()), 0o644) }
