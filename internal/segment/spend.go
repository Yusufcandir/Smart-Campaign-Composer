package segment

import (
	"slices"
	"strings"
	"unicode"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
)

// SpendIn metinde geçen harcama sınırlarını "4.000 TL" biçiminde döner. Brief'te birden çok kez geçen
// sınır atlanır: "4.000 TL harcayanlara, 4.000 TL üzeri alışverişte" derken teklifin de koşuludur.
// "3.000 TL'yi geçenlere" için model 3001 yazabilir, bu yüzden sınır brief'te yoksa hemen dışındaki
// tutar da aranır. Varsa aranmaz: 3.000 TL harcayanlara 2.999 TL'lik ürün duyurulabilir.
func (r Rule) SpendIn(brief, text string) []string {
	if r.TotalSpend == nil {
		return nil
	}
	inBrief, inText := message.Amounts(brief), message.Amounts(text)
	var limits []int
	add := func(limit *int, step int) {
		if limit == nil {
			return
		}
		limits = append(limits, *limit)
		if !slices.Contains(inBrief, float64(*limit)) {
			limits = append(limits, *limit+step)
		}
	}
	add(r.TotalSpend.MinTL, -1)
	add(r.TotalSpend.MaxTL, 1)
	var found []string
	for _, limit := range limits {
		if !slices.Contains(inText, float64(limit)) {
			continue
		}
		uses := 0
		for _, amount := range inBrief {
			if amount == float64(limit) {
				uses++
			}
		}
		if s := formatTL(limit); uses <= 1 && !slices.Contains(found, s) {
			found = append(found, s)
		}
	}
	return found
}

// CartIn metnin sepetten söz ettiğini, ama ne kitlenin ne brief'in bunu gerektirdiğini söyler.
// "Ürünleri sepetinize ekleyin" gibi yanlış olmayan bir cümleyi de bulur.
func (r Rule) CartIn(brief, text string) bool {
	mentions := func(s string) bool {
		return strings.Contains(strings.ToLowerSpecial(unicode.TurkishCase, s), "sepet")
	}
	return (r.Cart == nil || !r.Cart.Added) && !mentions(brief) && mentions(text)
}

// TextWarnings SpendIn ve CartIn'in bulduklarını pazarlamacıya uyarı olarak yazar. where: "SMS metninde".
func (r Rule) TextWarnings(brief, where, text string) []string {
	var warnings []string
	for _, amount := range r.SpendIn(brief, text) {
		warnings = append(warnings, amount+" brief'te kitle koşulu, ama "+where+
			" geçiyor. Teklifin koşulu gibi okunabilir, onaylamadan önce kontrol edin.")
	}
	if r.CartIn(brief, text) {
		warnings = append(warnings, "Kitle ve brief sepetten söz etmiyor, ama "+where+
			" \"sepet\" geçiyor. Müşterinin sepetinde ürün olmayabilir, onaylamadan önce kontrol edin.")
	}
	return warnings
}
