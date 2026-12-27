package message

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	space = `[\s\p{Z}]`
	// "4.000", "4000", "4 000", "4.000,50", "2,5 bin", "4 bin 500"
	amount = `(\d{1,3}(?:[.,\p{Z}]\d{3})+|\d+)(?:[.,](\d{1,2}))?(?:` + space + `*(b[iı]n)(?:` + space + `+(\d{1,3}))?)?`
)

// amountPattern para birimi olmayan sayıyı da bulur, Amounts onu atar. Aralıkta para birimi
// yalnızca bir uçta yazılabilir: "1.000 ile 2.500 TL".
var amountPattern = regexp.MustCompile(`(?:^|[^\d.,]|[^\d][.,])(₺` + space + `*)?(?:` + amount + rangeWord + `)?` + amount +
	`(` + space + `*(?:₺|tl|try|(?:türk` + space + `+)?l[iı]ra))?`)

// Amounts metindeki TL tutarlarını geçtikleri sırayla döner; tekrar eden tutar tekrar eder.
// shortcut: yazıyla tutar ("dört bin lira") tanınmaz, model böyle yazmaya başlarsa eklenir.
func Amounts(text string) []float64 {
	text = strings.ToLowerSpecial(unicode.TurkishCase, text)
	for _, pattern := range ratePatterns { // yoksa "%40 500 TL" 40.500 TL okunurdu
		text = pattern.ReplaceAllString(text, " | ")
	}
	var found []float64
	for _, m := range amountPattern.FindAllStringSubmatch(text, -1) {
		if m[1] == "" && m[11] == "" {
			continue
		}
		first, second := m[2:6], m[7:11]
		if first[0] != "" {
			// "1-2 bin TL" iki ucu da bindir, "500 ile 2 bin TL" değildir.
			if first[2] == "" && second[2] != "" && readAmount(first) < readAmount(second)/1000 {
				first[2] = second[2]
			}
			found = append(found, readAmount(first))
		}
		found = append(found, readAmount(second))
	}
	return found
}

// readAmount amount'un dört parçasını okur: tam kısım, kuruş, "bin" ve binden sonraki sayı.
func readAmount(parts []string) float64 {
	whole := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, parts[0])
	value, _ := strconv.ParseFloat(whole+"."+parts[1], 64)
	if parts[2] != "" {
		rest, _ := strconv.ParseFloat(parts[3], 64) // yoksa 0
		value = value*1000 + rest
	}
	return value
}
