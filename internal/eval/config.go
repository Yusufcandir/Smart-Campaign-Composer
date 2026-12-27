package eval

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
)

// Config bir ölçümün ayarlarıdır. Key burada tutulmaz, rapora giremez.
type Config struct {
	Model                        string
	SegmentEffort, ContentEffort string
	Repeat                       int
	MaxCost                      float64 // dolar
	Briefs                       []Brief
	Dir                          string // raporun yazılacağı klasör
}

// price milyon token başına dolardır.
type price struct{ in, out float64 }

// 27 Aralık 2026'daki liste fiyatları: https://platform.claude.com/docs/en/about-claude/pricing
var prices = map[string]price{
	"claude-haiku-5-5":  {0.10, 0.50},
	"claude-sonnet-5-6": {2, 10},
	"claude-opus-5-6":   {4, 20},
}

func (p price) cost(in, out int64) float64 {
	return (float64(in)*p.in + float64(out)*p.out) / 1e6
}

// Üçüncü gerçek denemenin ortalamalarıdır (docs/gercek-claude-denemeleri/deneme-3.txt).
const (
	segmentIn, segmentOut = 3297, 416
	contentIn, contentOut = 1450, 1105
)

// maxInput tek çağrının girdisi için güvenli bir üst sınırdır: en uzun prompt ve reddedilen önceki çıktı.
const maxInput = 15_000

// worstCall tek çağrının en yüksek, worstRun iki adımı da ikişer kez deneyen bir üretimin en
// yüksek maliyetidir.
func (c Config) worstCall() float64 { return prices[c.Model].cost(maxInput, llm.MaxTokens) }
func (c Config) worstRun() float64  { return 4 * c.worstCall() }

// estimate yeniden deneme olmazsa çağrı sayısı ve maliyettir.
func (c Config) estimate() (calls int, cost float64) {
	p := prices[c.Model]
	for _, b := range c.Briefs {
		calls += c.Repeat
		cost += float64(c.Repeat) * p.cost(segmentIn, segmentOut)
		if b.Rule != nil {
			calls += c.Repeat
			cost += float64(c.Repeat) * p.cost(contentIn, contentOut)
		}
	}
	return calls, cost
}

// FromEnv ayarları ortam değişkenlerinden okur. Key yoksa hata verir, mock'a geçmez.
func FromEnv(getenv func(string) string) (c Config, key string, err error) {
	get := func(name, fallback string) string {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return v
		}
		return fallback
	}
	if key = get("ANTHROPIC_API_KEY", ""); key == "" {
		return c, "", errors.New("ANTHROPIC_API_KEY yok. Eval gerçek Claude'u ölçer, mock ile çalışmaz. Key'i .env dosyasına yazıp yeniden çalıştırın")
	}
	c = Config{Model: get("LLM_MODEL", llm.DefaultModel), Dir: get("EVAL_DIR", "."),
		SegmentEffort: get("EVAL_SEGMENT_EFFORT", llm.SegmentEffort),
		ContentEffort: get("EVAL_CONTENT_EFFORT", llm.ContentEffort)}
	if _, ok := prices[c.Model]; !ok {
		return c, "", fmt.Errorf("LLM_MODEL: %q modelinin fiyatı bilinmiyor, maliyet sınırı uygulanamaz. Fiyatını internal/eval/config.go içine ekleyin", c.Model)
	}
	for name, effort := range map[string]string{"EVAL_SEGMENT_EFFORT": c.SegmentEffort, "EVAL_CONTENT_EFFORT": c.ContentEffort} {
		if !slices.Contains([]string{"low", "medium", "high"}, effort) {
			return c, "", fmt.Errorf("%s low, medium veya high olmalı", name)
		}
	}
	if c.Repeat, err = strconv.Atoi(get("EVAL_REPEAT", "1")); err != nil || c.Repeat < 1 || c.Repeat > 50 {
		return c, "", errors.New("EVAL_REPEAT 1 ile 50 arasında bir tam sayı olmalı")
	}
	if c.MaxCost, err = strconv.ParseFloat(get("EVAL_MAX_COST", "0.25"), 64); err != nil || !(c.MaxCost > 0) || math.IsInf(c.MaxCost, 0) {
		return c, "", errors.New("EVAL_MAX_COST dolar olarak pozitif bir sayı olmalı, örneğin 0.25")
	}
	if c.MaxCost < c.worstRun() {
		return c, "", fmt.Errorf("EVAL_MAX_COST en az %.3f olmalı: tek bir üretim en kötü durumda bu kadar tutabilir", c.worstRun()+0.0005)
	}
	briefs, err := Briefs()
	if err != nil {
		return c, "", err
	}
	c.Briefs, err = pick(briefs, get("EVAL_BRIEFS", ""))
	return c, key, err
}
