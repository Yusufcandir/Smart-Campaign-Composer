package generate

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
)

// Modelin döndürdüğü JSON'un alanları.
var contentFields = []string{"sms", "email_subject", "email_body"}

// parseContent uzunluk dışındaki bütün kuralları denetler. Tek yeniden deneme olduğu için
// modele ilk sorun değil hepsi birden söylenir.
func parseContent(brief, output string) (*contentEvent, error) {
	var fields map[string]*string
	if err := json.Unmarshal([]byte(output), &fields); err != nil || len(fields) != len(contentFields) {
		return nil, &invalidError{problem: "Çıktı yalnızca sms, email_subject ve email_body metinlerinden oluşan bir JSON nesnesi olmalı"}
	}
	for _, name := range contentFields {
		if fields[name] == nil {
			return nil, &invalidError{problem: name + " alanı eksik veya metin değil"}
		}
	}
	c := &contentEvent{SMS: *fields["sms"], EmailSubject: *fields["email_subject"],
		EmailBody: *fields["email_body"], Warnings: []string{}}

	var problems []string
	for _, err := range []error{message.SMS.Validate(c.SMS),
		message.EmailSubject.Validate(c.EmailSubject), message.EmailBody.Validate(c.EmailBody)} {
		if err != nil {
			problems = append(problems, err.Error())
		}
	}
	email := c.EmailSubject + "\n" + c.EmailBody
	all := c.SMS + "\n" + email
	allowedRates, allowedLinks := rates(brief), links(brief)
	for _, rate := range rates(all) {
		if !slices.Contains(allowedRates, rate) {
			problems = append(problems, "Brief'te olmayan oran: %"+rate)
		}
	}
	for _, link := range links(all) {
		if !slices.Contains(allowedLinks, link) {
			problems = append(problems, "Brief'te olmayan bağlantı: "+link)
		}
	}
	if problems != nil {
		return nil, &invalidError{problem: strings.Join(problems, ". ")}
	}

	// Brief'teki her yüzde indirim olmayabilir, bu yüzden eksik oran yalnızca uyarıdır.
	for _, rate := range allowedRates {
		if !slices.Contains(rates(c.SMS), rate) {
			c.Warnings = append(c.Warnings, "Brief'teki %"+rate+" oranı SMS metninde yok.")
		}
		if !slices.Contains(rates(email), rate) {
			c.Warnings = append(c.Warnings, "Brief'teki %"+rate+" oranı email'de yok.")
		}
	}
	return c, nil
}

// checkLength sınırı aşan karakter sayısını döner. Pazarlamacı için uyarıyı c'ye ekler,
// modele verilecek metinde yalnızca sayılar vardır, isim geçmez.
func checkLength(c *contentEvent, req llm.Request, smsNames, emailNames []string) (excess int, problem string) {
	var problems []string
	check := func(name, template string, field message.Field, limit message.Limit, names []string) {
		over := limit.Excess(template)
		if over == 0 || len(names) == 0 { // alıcısı olmayan kanaldan mesaj gitmez
			return
		}
		excess += over
		uses := message.Uses(template)
		text := fmt.Sprintf("%s %d karakter uzun. Sınır %d karakter", name, over, limit.Max)
		switch rest := limit.Rest(uses); {
		case uses == 0:
		case rest == 0:
			text += fmt.Sprintf("; {{first_name}} her geçtiğinde %d karakter sayılıyor, daha az kullanılmalı", limit.Name)
		default:
			text += fmt.Sprintf("; {{first_name}} %d kez geçtiği ve her biri %d karakter sayıldığı için diğer metne en fazla %d karakter kalıyor",
				uses, limit.Name, rest)
		}
		problems = append(problems, text)
		if p, err := field.Preview(template, names); err == nil {
			c.Warnings = append(c.Warnings, fmt.Sprintf("%s %d kişide %d karakter sınırını aşıyor, en uzunu %d karakter. Onaydan önce kısaltılmalı.",
				name, p.OverLimit, limit.Max, message.Length(p.Longest)))
		}
	}
	check("SMS metni", c.SMS, message.SMS, req.SMS, smsNames)
	check("Email konusu", c.EmailSubject, message.EmailSubject, req.EmailSubject, emailNames)
	return excess, strings.Join(problems, ". ")
}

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

// rates metindeki yüzde oranlarını "30" veya "12.5" biçiminde döner.
func rates(text string) []string {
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

// Telefonlar "https://" olmadan yazılan adresleri de tıklanabilir yapar. Her noktalı kelime
// adres sayılmasın diye yalnızca yaygın uzantılar aranır.
var linkPattern = regexp.MustCompile(`(?i)((?:[a-z][a-z0-9+.-]*://|www\.)[^\s'"’<>)]+|` +
	`(?:[\p{L}\p{N}-]+\.)+(?:com|net|org|info|biz|tr|io|co|app|shop|store|online|site|xyz|link|click|me|ly|gl|to|cc)` +
	`(?:[/?#:][^\s'"’<>)]*)?)(?:[^\p{L}\p{N}]|$)`)

// links metindeki bağlantıları karşılaştırılabilir biçimde döner. Yalnızca alan adında
// büyük-küçük harf fark etmez; bit.ly/Ab ile bit.ly/ab farklı yerlere gidebilir.
func links(text string) []string {
	var found []string
	for _, match := range linkPattern.FindAllStringSubmatch(text, -1) {
		link := strings.TrimRight(match[1], ".,;:!?/")
		host := 0
		if i := strings.IndexAny(link, ":/?#"); i >= 0 && strings.HasPrefix(link[i:], "://") {
			host = i + len("://")
		}
		end := len(link)
		if i := strings.IndexAny(link[host:], "/?#"); i >= 0 {
			end = host + i
		}
		link = strings.ToLower(link[:end]) + link[end:]
		link = strings.TrimPrefix(link, "https://")
		link = strings.TrimPrefix(strings.TrimPrefix(link, "http://"), "www.")
		if !slices.Contains(found, link) {
			found = append(found, link)
		}
	}
	return found
}
