package segment

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Describe kuralı pazarlamacıya gösterilecek cümleye çevirir. Cümle LLM'den değil
// kuraldan üretilir, bu yüzden çalışan sorguyla aynı şeyi söyler.
func (r Rule) Describe() string {
	if r.Everyone() {
		return "Bütün kullanıcılar"
	}
	var parts []string
	if r.Cities != nil {
		condition := join(r.Cities.Names, "veya") + " olan"
		if r.Cities.Mode == "exclude" {
			condition = join(r.Cities.Names, "ve") + " dışında olan"
			if len(r.Cities.Names) == 1 {
				condition = r.Cities.Names[0] + " olmayan"
			}
		}
		parts = append(parts, "şehri "+condition)
	}
	if r.Cart != nil {
		parts = append(parts, activity(r.Cart.Added, r.Cart.Days,
			"sepetine ürün ekleyen", "sepetine ürün eklemeyen",
			"bugüne kadar sepetine ürün eklemiş olan", "sepetine hiç ürün eklememiş olan"))
	}
	if r.Purchase != nil {
		parts = append(parts, activity(r.Purchase.Made, r.Purchase.Days,
			"alışveriş yapan", "alışveriş yapmayan",
			"bugüne kadar alışveriş yapmış olan", "hiç alışveriş yapmamış olan"))
	}
	if s := r.TotalSpend; s != nil {
		var amount string
		switch {
		case s.MaxTL == nil:
			amount = "en az " + formatTL(*s.MinTL)
		case s.MinTL == nil:
			amount = "en fazla " + formatTL(*s.MaxTL)
		default:
			amount = formatTL(*s.MinTL) + " ile " + formatTL(*s.MaxTL) + " arasında"
		}
		parts = append(parts, "en az bir alışverişi olup toplam harcaması "+amount+" olan")
	}
	sentence := join(parts, "ve") + " kullanıcılar"
	first, size := utf8.DecodeRuneInString(sentence)
	return string(unicode.ToUpper(first)) + sentence[size:]
}

func activity(happened bool, days *int, yes, no, ever, never string) string {
	switch {
	case days == nil && happened:
		return ever
	case days == nil:
		return never
	case happened:
		return fmt.Sprintf("son %d günde %s", *days, yes)
	default:
		return fmt.Sprintf("son %d günde %s", *days, no)
	}
}

// join son öğeyi bağlaçla ekler: "a, b veya c".
func join(items []string, conjunction string) string {
	last := len(items) - 1
	if last == 0 {
		return items[0]
	}
	return strings.Join(items[:last], ", ") + " " + conjunction + " " + items[last]
}

// formatTL binlik ayırıcı ekler: 1.000 TL.
func formatTL(amount int) string {
	s := strconv.Itoa(amount)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s + " TL"
}
