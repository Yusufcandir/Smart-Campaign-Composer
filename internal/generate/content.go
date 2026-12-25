package generate

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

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
	if problems != nil {
		return nil, &invalidError{problem: strings.Join(problems, ". ")}
	}

	// Brief'teki her yüzde indirim olmayabilir, bu yüzden eksik oran yalnızca uyarıdır.
	for _, rate := range allowedRates {
		if !slices.Contains(message.Rates(c.SMS), rate) {
			c.Warnings = append(c.Warnings, "Brief'teki %"+rate+" oranı SMS metninde yok.")
		}
		if !slices.Contains(message.Rates(email), rate) {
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
