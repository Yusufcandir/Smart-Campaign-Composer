package message

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	digits = `\d+(?:[.,]\d+)?`
	number = `(` + digits + `)`
)

// Bitişik yazımlar önce aranır, yoksa "30% 100 TL" içinde %100 bulunurdu.
var ratePatterns = []*regexp.Regexp{
	regexp.MustCompile(`%` + number),
	regexp.MustCompile(number + `%`),
	regexp.MustCompile(`%[\s\p{Z}]+` + number),
	regexp.MustCompile(number + `[\s\p{Z}]+%`),
	regexp.MustCompile(`yüzde[\s\p{Z}]+` + number),
}

var (
	tens  = []string{"on", "yirmi", "otuz", "kırk", "elli", "altmış", "yetmiş", "seksen", "doksan", "yüz"}
	units = []string{"bir", "iki", "üç", "dört", "beş", "altı", "yedi", "sekiz", "dokuz"}

	// "bir" yalnızca tek başına sayılır: "yüzde on birlikte" 11 değildir.
	wordRate = regexp.MustCompile(`yüzde[\s\p{Z}]+(?:(` + strings.Join(tens, "|") + `)[\s\p{Z}]*)?` +
		`(?:(` + strings.Join(units[1:], "|") + `)|(bir)(?:[^\p{L}]|$))?`)
)

// Rates metindeki yüzde oranlarını "30" veya "12.5" biçiminde döner.
func Rates(text string) []string {
	text = strings.ToLowerSpecial(unicode.TurkishCase, text)
	lower := text
	var found []string
	add := func(value float64) {
		rate := strconv.FormatFloat(value, 'f', -1, 64)
		if !slices.Contains(found, rate) {
			found = append(found, rate)
		}
	}
	for _, pattern := range ratePatterns {
		for _, match := range pattern.FindAllStringSubmatch(text, -1) {
			value, err := strconv.ParseFloat(strings.Replace(match[1], ",", ".", 1), 64)
			if err == nil || errors.Is(err, strconv.ErrRange) {
				add(value)
			}
		}
		text = pattern.ReplaceAllString(text, " ")
	}
	for _, match := range wordRate.FindAllStringSubmatch(text, -1) {
		if value := parseAmount(match[1] + match[2] + match[3]); value > 0 {
			add(value)
		}
	}
	// Yüzde işareti olan ucu yukarıda bulundu, burada öbür uç eklenir.
	addEnd := func(amount string) {
		if value := parseAmount(amount); value > 0 && value <= 100 {
			add(value)
		}
	}
	for _, pattern := range rangeEnds {
		for _, m := range pattern.FindAllStringSubmatchIndex(lower, -1) {
			if isRange(lower[m[2]:m[3]], lower[m[1]:]) {
				addEnd(lower[m[4]:m[5]])
			}
		}
	}
	for _, m := range rangeStarts.FindAllStringSubmatchIndex(lower, -1) {
		if isRange(lower[m[4]:m[5]], lower[m[1]:]) {
			addEnd(lower[m[2]:m[3]])
		}
	}
	return found
}

// Differences brief ile metin arasındaki oran ve bağlantı farklarını uyarı olarak döner. Brief'teki
// her yüzde indirim olmayabilir, pazarlamacı da metne yenisini ekleyebilir; bu yüzden hata değildir.
// where uyarıdaki yerdir: "SMS metninde".
func Differences(brief, where, text string) []string {
	var warnings []string
	allowed, found := Rates(brief), Rates(text)
	for _, rate := range allowed {
		if !slices.Contains(found, rate) {
			warnings = append(warnings, "Brief'teki %"+rate+" oranı "+where+" yok.")
		}
	}
	for _, rate := range found {
		if !slices.Contains(allowed, rate) {
			warnings = append(warnings, "Brief'te olmayan %"+rate+" oranı "+where+" var.")
		}
	}
	links := Links(brief)
	for _, link := range Links(text) {
		if !slices.Contains(links, link) {
			warnings = append(warnings, "Brief'te olmayan bağlantı "+where+" var: "+link)
		}
	}
	return warnings
}

// parseAmount "12,5" veya "otuz beş" gibi bir sayıyı okur. Okuyamazsa 0 döner.
func parseAmount(amount string) float64 {
	if value, err := strconv.ParseFloat(strings.Replace(amount, ",", ".", 1), 64); err == nil {
		return value
	}
	amount = strings.Join(strings.Fields(amount), "")
	value := 0
	for i, ten := range tens {
		if rest, ok := strings.CutPrefix(amount, ten); ok {
			value, amount = 10*(i+1), rest
			break
		}
	}
	return float64(value + slices.Index(units, amount) + 1)
}

const (
	rangeWord = `([\s\p{Z}]*[-‐‑–—−~][\s\p{Z}]*|[\s\p{Z}]+il[ea][\s\p{Z}]+|['’]?[dt][ae]n[\s\p{Z}]+)`
	suffix    = `(?:y?[ae]|[dt][ae]n?|l[ıiuü]k|[ıiuü]n)?(?:[^\p{L}]|$)` // "liralık", "saatte", "elliye"
)

var (
	tensWord = `(?:` + strings.Join(tens, "|") + `)`
	unitWord = `(?:` + strings.Join(units, "|") + `)`

	// Yüzde işareti solda: "%30-50", "30%-50", "yüzde otuz ile elli arası".
	rangeEnds = []*regexp.Regexp{
		regexp.MustCompile(`(?:%[\s\p{Z}]*` + digits + `|\d[\s\p{Z}]*%|yüzde[\s\p{Z}]+` + digits + `)` +
			rangeWord + number),
		regexp.MustCompile(`yüzde[\s\p{Z}]+(?:` + tensWord + `(?:[\s\p{Z}]*` + unitWord + `)?|` + unitWord + `)` +
			rangeWord + `(` + tensWord + `(?:[\s\p{Z}]*` + unitWord + `)?)`),
	}
	// Yüzde işareti sağda: "30-50%", "30 ile %50 arası". Tarih ve saat parçası sayılmaz.
	rangeStarts = regexp.MustCompile(`(?:^|[^\p{L}\d.,:])` + number + rangeWord + `(?:%[\s\p{Z}]*` + digits + `|` +
		digits + `[\s\p{Z}]*%)`)

	// "%30 - 100 TL üzeri", "%30 - 2 gün" ve "%30 - 18:00" içindeki ikinci sayı oran değildir.
	notRate = regexp.MustCompile(`^(?:[.,:]?\d|[\s\p{Z}]*(?:[₺$€]|(?:tl|try|lira|kuruş|dolar|euro|gün|saat|dakika|hafta|ay)` +
		suffix + `))`)
	monthName = regexp.MustCompile(`^[\s\p{Z}]+(?:ocak|şubat|mart|nisan|mayıs|haziran|temmuz|ağustos|eylül|ekim|kasım|aralık)`)
	wholeWord = regexp.MustCompile(`^['’]|^` + suffix)
	between   = regexp.MustCompile(`^[^\s\p{Z}]*[\s\p{Z}]*(?:aras|aralı)`)
	toSuffix  = regexp.MustCompile(`^['’]?y?[ae](?:[^\p{L}]|$)`)
)

// isRange iki sayı arasındaki yazımın ve sonrasının bir oran aralığı olduğunu söyler.
func isRange(word, after string) bool {
	trimmed := strings.TrimSpace(word)
	switch {
	case notRate.MatchString(after):
		return false
	case trimmed == "ile": // "%30 ile 50 yeni ürün" aralık değildir
		return between.MatchString(after)
	case strings.HasSuffix(trimmed, "n"): // "%30'dan 50'ye"
		return toSuffix.MatchString(after)
	case trimmed != word && monthName.MatchString(after): // "%30 - 31 Aralık'a kadar"
		return false
	}
	return wholeWord.MatchString(after) // "otuz - online" içindeki "on" sayı değildir
}
