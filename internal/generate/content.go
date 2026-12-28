package generate

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// Modelin döndürdüğü JSON'un alanları.
var contentFields = []string{"sms", "email_subject", "email_body"}

// Modele söylenen sorun şimdiki zamandadır. Sayfa onu metin düzeldikten sonra gösterir, orada geçmiş zaman olur.
const (
	spendFound = "Kitle koşulundaki tutar metinde geçiyor: "
	spendRule  = ". Bu tutar mesajın kime gideceğini anlatır, teklifin koşulu değildir ve metne yazılmamalı"
	cartFound  = "Brief'te sepet geçmediği halde metinde geçiyor"
	cartRule   = ". Metin müşterinin sepetinden söz etmemeli"
	tooLong    = " karakter uzun. Sınır "
)

var past = strings.NewReplacer(
	spendFound, "Kitle koşulundaki tutar metinde geçiyordu: ", spendRule, "",
	cartFound, "Brief'te sepet geçmediği halde metinde geçiyordu", cartRule, "",
	tooLong, " karakter uzundu. Sınır ")

// parseContent uzunluk dışındaki bütün kuralları denetler. Tek yeniden deneme olduğu için
// modele ilk sorun değil hepsi birden söylenir. spend metne yazılan kitle tutarı, cart
// gereksiz yere anılan sepettir; tek sorun bunlarsa içerik de döner.
func parseContent(rule *segment.Rule, brief, output string) (c *contentEvent, spend, cart string, err error) {
	var fields map[string]*string
	if err := json.Unmarshal([]byte(output), &fields); err != nil || len(fields) != len(contentFields) {
		return nil, "", "", &invalidError{problem: "Çıktı yalnızca sms, email_subject ve email_body metinlerinden oluşan bir JSON nesnesi olmalı"}
	}
	for _, name := range contentFields {
		if fields[name] == nil {
			return nil, "", "", &invalidError{problem: name + " alanı eksik veya metin değil"}
		}
	}
	c = &contentEvent{SMS: *fields["sms"], EmailSubject: *fields["email_subject"],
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
	allowedRates, allowedLinks := message.Rates(brief), message.Links(brief)
	for _, rate := range message.Rates(all) {
		if !slices.Contains(allowedRates, rate) {
			problems = append(problems, "Brief'te olmayan oran: %"+rate)
		}
	}
	for _, link := range message.Links(all) {
		if !slices.Contains(allowedLinks, link) {
			problems = append(problems, "Brief'te olmayan bağlantı: "+link)
		}
	}
	if amounts := rule.SpendIn(brief, all); amounts != nil {
		spend = spendFound + strings.Join(amounts, ", ") + spendRule
	}
	if rule.CartIn(brief, all) {
		cart = cartFound + cartRule
	}
	if problems != nil {
		return nil, "", "", &invalidError{problem: joinProblems(append(problems, spend, cart)...)}
	}

	c.Warnings = append(c.Warnings, message.Differences(brief, "SMS metninde", c.SMS)...)
	c.Warnings = append(c.Warnings, rule.TextWarnings(brief, "SMS metninde", c.SMS)...)
	c.Warnings = append(c.Warnings, message.Differences(brief, "email'de", email)...)
	c.Warnings = append(c.Warnings, rule.TextWarnings(brief, "email'de", email)...)
	return c, spend, cart, nil
}

// joinProblems boş olmayan sorunları tek metinde birleştirir.
func joinProblems(problems ...string) string {
	return strings.Join(slices.DeleteFunc(problems, func(p string) bool { return p == "" }), ". ")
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
		text := fmt.Sprintf("%s %d"+tooLong+"%d karakter", name, over, limit.Max)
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
			c.Warnings = append(c.Warnings, field.TooLong(p))
		}
	}
	check("SMS metni", c.SMS, message.SMS, req.SMS, smsNames)
	check("Email konusu", c.EmailSubject, message.EmailSubject, req.EmailSubject, emailNames)
	check("Email gövdesi", c.EmailBody, message.EmailBody, message.EmailBody.Limit(emailNames), emailNames)
	return excess, strings.Join(problems, ". ")
}
