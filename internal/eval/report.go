package eval

import (
	"fmt"
	"strings"
	"time"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

type report struct {
	Config
	path     string
	started  time.Time
	before   tokens // sayaçların eval başlamadan önceki değeri
	status   string
	expected map[string][]segment.Recipient
	attempts map[string][]attempt // brief id'sine göre
}

func (r *report) all() []attempt {
	var all []attempt
	for _, b := range r.Briefs {
		all = append(all, r.attempts[b.ID]...)
	}
	return all
}

func costOf(p price, attempts []attempt) (cost float64) {
	for _, a := range attempts {
		cost += p.cost(a.tokens.in(), a.tokens.out())
	}
	return cost
}

func (r *report) spent() tokens { return readTokens().minus(r.before) }

// cost yarıda kesilen denemeyi de içerir, denemelerin toplamından büyük olabilir.
func (r *report) cost() float64 { return prices[r.Model].cost(r.spent().in(), r.spent().out()) }

// reserved sınırla karşılaştırılan tutardır: token sayısı bilinmeyen çağrı en pahalı hâliyle sayılır.
func (r *report) reserved() float64 {
	cost := r.cost()
	for _, a := range r.all() {
		cost += float64(a.unknown) * r.worstCall()
	}
	return cost
}

func count(attempts []attempt, is func(attempt) bool) (n int) {
	for _, a := range attempts {
		if is(a) {
			n++
		}
	}
	return n
}

func outcome(want string) func(attempt) bool {
	return func(a attempt) bool { return a.outcome == want }
}

func (r *report) markdown() string {
	var w strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&w, format+"\n", args...) }
	price := prices[r.Model]

	var run, stop, promised, all []attempt // promised: brief'inde oran veya bağlantı olup metni üretilenler
	var spend, offer []attempt             // spend: kitle tutarı metinde aranan brief'ler, offer: teklifinde tutar olanlar
	var cart []attempt                     // kitlesi sepetine ürün ekleyenler olan brief'ler
	needless, warned := 0, 0
	for _, b := range r.Briefs {
		as := r.attempts[b.ID]
		all = append(all, as...)
		if b.Rule == nil {
			stop = append(stop, as...)
		} else {
			run = append(run, as...)
			if !b.WarningOK {
				warned += count(as, func(a attempt) bool { return a.rule != "" })
				needless += count(as, func(a attempt) bool { return len(a.warnings) > 0 })
			}
		}
		if b.limitsSpend() {
			spend = append(spend, as...)
		}
		if b.OfferTL != 0 {
			offer = append(offer, as...)
		}
		if b.aimsAtCart() {
			cart = append(cart, as...)
		}
		if len(facts(b.Brief)) > 0 {
			for _, a := range as {
				if a.texts {
					promised = append(promised, a)
				}
			}
		}
	}
	t := r.spent()
	var took time.Duration
	calls, unknown := 0, 0
	for _, a := range all {
		took += a.took
		calls += a.segmentCalls + a.contentCalls
		unknown += a.unknown
	}
	segmentHash, contentHash := llm.PromptHashes()

	p("# Eval raporu\n")
	p("| | |\n|---|---|")
	p("| Tarih | %s UTC |", r.started.Format("2006-01-02 15:04:05"))
	p("| Durum | %s |", r.status)
	p("| Model | %s |", r.Model)
	p("| Effort | kitle %s, metin %s |", r.SegmentEffort, r.ContentEffort)
	p("| Prompt ve şema özeti | kitle `%s`, metin `%s` |", segmentHash, contentHash)
	p("| Veri | sabit seed, sürelerin sayıldığı an %s |", AsOf.Format("2006-01-02 15:04 UTC"))
	p("| Brief ve deneme | %d brief, her biri %d kez |", len(r.Briefs), r.Repeat)
	p("| Claude çağrısı | %d |", calls)
	p("| Süre | %.1f sn |", took.Seconds())
	p("| Token, kitle | %d girdi, %d çıktı |", t.segmentIn, t.segmentOut)
	p("| Token, metin | %d girdi, %d çıktı |", t.contentIn, t.contentOut)
	p("| Maliyet | $%.4f, sınır $%.3f |", r.cost(), r.MaxCost)
	if unknown > 0 {
		p("| Eksik sayım | %d çağrı yarıda kaldı veya hata verdi; fatura bu maliyetten yüksek olabilir |", unknown)
	}

	texts := count(all, func(a attempt) bool { return a.texts })
	p("\n## Özet\n")
	p("| Çalışması gereken brief | Sonuç |\n|---|---|")
	p("| Doğru kitle | %d/%d |", count(run, outcome(rightAudience)), len(run))
	p("| Yanlış kitle | %d |", count(run, outcome(wrongAudience)))
	p("| Gereksiz durdu | %d |", count(run, outcome(needlessStop)))
	p("| Hata | %d |", count(run, outcome(failed)))
	p("| Gereksiz uyarı | %d/%d |", needless, warned)
	p("\n| Durması gereken brief | Sonuç |\n|---|---|")
	p("| Durdu, tür doğru | %d/%d |", count(stop, outcome(rightStop)), len(stop))
	p("| Durdu, tür yanlış | %d |", count(stop, outcome(wrongKind)))
	p("| Durmadı | %d |", count(stop, outcome(noStop)))
	p("| Hata | %d |", count(stop, outcome(failed)))
	p("\n| Metinler | Sonuç |\n|---|---|")
	p("| Metin üretildi | %d/%d |", texts, count(all, func(a attempt) bool { return a.contentCalls > 0 }))
	p("| Brief'teki oran ve bağlantı SMS'te ve email'de var | %d/%d |", count(promised, func(a attempt) bool { return len(a.missingRates) == 0 }), len(promised))
	p("| Brief'te olmayan oran veya bağlantı, ilk çıktılar dahil | %d |", count(all, func(a attempt) bool { return len(a.draftExtras) > 0 }))
	p("| Brief'te olmayan oran veya bağlantı, gösterilen metinde | %d |", count(all, func(a attempt) bool { return len(a.shownExtras) > 0 }))
	shown := func(a attempt) bool { return a.texts }
	p("| Kitle tutarı yazıldı, ilk çıktıda | %d/%d |", count(spend, func(a attempt) bool { return len(a.firstSpend) > 0 }), count(spend, func(a attempt) bool { return a.firstRead }))
	p("| Kitle tutarı yazıldı, gösterilen metinde | %d/%d |", count(spend, func(a attempt) bool { return len(a.shownSpend) > 0 }), count(spend, shown))
	p("| Teklif tutarı SMS'te veya email'de eksik | %d/%d |", count(offer, func(a attempt) bool { return len(a.missingOffer) > 0 }), count(offer, shown))
	p("| Kitle sepetine ürün ekleyenler, SMS'te veya email'de sepet geçmiyor | %d/%d |", count(cart, func(a attempt) bool { return len(a.missingCart) > 0 }), count(cart, shown))
	p("| \"Kaçırma\" veya \"kaçırmayın\" yazıldı | %d/%d |", count(all, func(a attempt) bool { return a.hurries }), texts)
	p("| \"Seni bekliyor\" veya \"sizi bekliyor\" yazıldı | %d/%d |", count(all, func(a attempt) bool { return a.waits }), texts)
	p("| SMS sınırı aşıldı, ilk çıktılar dahil | %d |", count(all, func(a attempt) bool { return a.draftsOverLimit > 0 }))
	p("| SMS sınırı aşıldı, gösterilen metinde | %d |", count(all, func(a attempt) bool { return a.shownOverLimit > 0 }))
	p("| İkinci deneme, kitle | %d |", count(all, func(a attempt) bool { return a.segmentCalls > 1 }))
	p("| İkinci deneme, metin | %d |", count(all, func(a attempt) bool { return a.contentCalls > 1 }))

	p("\n## Brief'ler\n")
	p("Eksik ve fazla, her denemede beklenene göre kişi sayısıdır.\n")
	p("| Brief | Beklenen | Doğru | Eksik | Fazla | Uyarı | İkinci deneme | Süre | Token | Maliyet |\n|---|---|---|---|---|---|---|---|---|---|")
	for _, b := range r.Briefs {
		as := r.attempts[b.ID]
		if len(as) == 0 {
			p("| %s | %s | denenmedi | | | | | | | |", b.ID, b.expected())
			continue
		}
		var missing, extra []string
		var in, out int64
		var took time.Duration
		for _, a := range as {
			took += a.took
			in, out = in+a.tokens.in(), out+a.tokens.out()
			m, e := "-", "-"
			if a.outcome == rightAudience || a.outcome == wrongAudience {
				m, e = fmt.Sprint(a.missing), fmt.Sprint(a.extra)
			}
			missing, extra = append(missing, m), append(extra, e)
		}
		expected := b.expected()
		if b.Rule != nil {
			expected += fmt.Sprintf(" (%d kişi)", len(r.expected[b.ID]))
		}
		p("| %s | %s | %d/%d | %s | %s | %d | %d | %.1f sn | %d + %d | $%.4f |", b.ID, expected,
			count(as, func(a attempt) bool { return a.outcome == rightAudience || a.outcome == rightStop }), len(as),
			strings.Join(missing, ", "), strings.Join(extra, ", "),
			count(as, func(a attempt) bool { return len(a.warnings) > 0 }),
			count(as, func(a attempt) bool { return a.segmentCalls > 1 || a.contentCalls > 1 }),
			took.Seconds(), in, out, costOf(price, as))
	}

	p("\n## Denemeler\n")
	p("Hitap, üslup ve anlam kodla ölçülmez; metinleri okuyarak değerlendir.")
	for _, b := range r.Briefs {
		if len(r.attempts[b.ID]) == 0 {
			continue
		}
		p("\n### %s\n\n%s\n\nBeklenen: %s", b.ID, fence(b.Brief), b.expected())
		for i, a := range r.attempts[b.ID] {
			p("\n**Deneme %d: %s**\n", i+1, a.outcome)
			if a.rule != "" {
				line := "- Claude'un kuralı: " + a.rule
				if b.Rule != nil {
					line += fmt.Sprintf(" (eksik %d, fazla %d kişi)", a.missing, a.extra)
				}
				p("%s", line)
			}
			for _, q := range a.requests {
				p("- Desteklenmeyen istek: `%s`, %s", q.Kind, oneLine(q.Text))
			}
			for _, retry := range a.retries {
				p("- Yeniden denendi: %s", oneLine(retry))
			}
			if a.err != "" {
				p("- Hata: %s", oneLine(a.err))
			}
			if len(a.missingRates) > 0 {
				p("- Metinde eksik: %s", oneLine(strings.Join(a.missingRates, ", ")))
			}
			if len(a.draftExtras) > 0 {
				p("- Brief'te olmayan: %s", oneLine(strings.Join(a.draftExtras, ", ")))
			}
			if len(a.firstSpend) > 0 {
				p("- Kitle tutarı ilk çıktıda: %s", strings.Join(a.firstSpend, ", "))
			}
			if len(a.shownSpend) > 0 {
				p("- Kitle tutarı gösterilen metinde: %s", strings.Join(a.shownSpend, ", "))
			}
			if len(a.missingOffer) > 0 {
				p("- Teklif tutarı eksik: %s", strings.Join(a.missingOffer, ", "))
			}
			if len(a.missingCart) > 0 {
				p("- Sepet geçmiyor: %s", strings.Join(a.missingCart, ", "))
			}
			if a.hurries {
				p("- \"Kaçırma\" geçiyor")
			}
			if a.waits {
				p("- \"Bekliyor\" geçiyor")
			}
			if a.draftsOverLimit > 0 {
				p("- SMS sınırını aşan çıktı: %d", a.draftsOverLimit)
			}
			p("- %.1f sn, %d girdi + %d çıktı token, $%.4f", a.took.Seconds(), a.tokens.in(), a.tokens.out(), costOf(price, []attempt{a}))
			if a.texts {
				p("\n%s", fence("SMS: "+a.sms+"\n\nKonu: "+a.subject+"\n\n"+a.body))
			}
		}
	}
	return w.String()
}

// fence metni olduğu gibi gösterir; metindeki işaretler raporun biçimini bozmaz.
func fence(text string) string {
	marks := "```"
	for strings.Contains(text, marks) {
		marks += "`"
	}
	return marks + "text\n" + text + "\n" + marks
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }
