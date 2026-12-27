package segment

import (
	"slices"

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

// SpendWarnings SpendIn'in bulduklarını pazarlamacıya uyarı olarak yazar. where: "SMS metninde".
func (r Rule) SpendWarnings(brief, where, text string) []string {
	var warnings []string
	for _, amount := range r.SpendIn(brief, text) {
		warnings = append(warnings, amount+" brief'te kitle koşulu, ama "+where+
			" geçiyor. Teklifin koşulu gibi okunabilir, onaylamadan önce kontrol edin.")
	}
	return warnings
}
