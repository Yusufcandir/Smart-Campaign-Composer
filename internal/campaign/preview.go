package campaign

import (
	"bytes"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

type (
	// preview versiyonun bugünkü kitledeki sonucudur.
	preview struct {
		Current    bool          `json:"current"` // kitle versiyon kaydedildiğinden beri aynı
		Approvable bool          `json:"approvable"`
		Audience   string        `json:"audience"`
		Everyone   bool          `json:"everyone"`
		Recipients int           `json:"recipients"`
		Messages   int           `json:"messages"`
		SMS        *smsPreview   `json:"sms"` // kanal kapalıysa null
		Email      *emailPreview `json:"email"`
		Examples   []example     `json:"examples"`
		Warnings   []string      `json:"warnings"`
		Blockers   []string      `json:"blockers"` // onayı engelleyen nedenler
	}
	smsPreview struct {
		Recipients int `json:"recipients"`
		Fallback   int `json:"fallback"` // yedek hitap görecek kişi
		length
		MaxParts   int `json:"max_parts"`
		TotalParts int `json:"total_parts"`
	}
	emailPreview struct {
		Recipients int    `json:"recipients"`
		Fallback   int    `json:"fallback"`
		Subject    length `json:"subject"`
		Body       length `json:"body"`
	}
	length struct {
		MaxLength int `json:"max_length"`
		OverLimit int `json:"over_limit"` // sınırı aşan kişi
	}
	example struct {
		Channel string `json:"channel"`
		Kind    string `json:"kind"` // first, longest veya fallback
		Subject string `json:"subject,omitempty"`
		Body    string `json:"body"`
	}
)

const (
	changed = "Kitle bu versiyon kaydedildikten sonra değişti. Gösterilen sayılar ve örnekler bugünkü kitleye aittir, bu versiyon onaylanamaz."
	nobody  = "Açık kanalların hiçbirinden ulaşılabilen kimse yok."
)

func (v *version) preview(recipients []segment.Recipient) (*preview, error) {
	outgoing := v.outgoing(recipients)
	p := &preview{
		Current:    bytes.Equal(digest(outgoing), v.hash),
		Audience:   v.rule.Describe(),
		Everyone:   v.rule.Everyone(),
		Recipients: len(v.reachable(recipients)),
		Messages:   len(outgoing),
		Examples:   []example{},
		Warnings:   append([]string{}, v.segmentWarnings...),
		Blockers:   []string{},
	}
	if !p.Current {
		p.Blockers = append(p.Blockers, changed)
	}
	if p.Everyone {
		p.Warnings = append(p.Warnings, "Kitle koşulu yok, bütün kullanıcılar seçildi.")
	}
	if p.Recipients == 0 {
		p.Blockers = append(p.Blockers, nobody)
	}
	check := func(field message.Field, template string, names []string) (*message.Preview, length, error) {
		result, err := field.Preview(template, names)
		if err != nil {
			return nil, length{}, err
		}
		if result.OverLimit > 0 {
			p.Blockers = append(p.Blockers, field.TooLong(result))
		}
		return result, length{message.Length(result.Longest), result.OverLimit}, nil
	}

	var smsNames, emailNames []string
	for _, r := range v.reachable(recipients) {
		if r.Phone != nil {
			smsNames = append(smsNames, r.FirstName)
		}
		if r.Email != nil {
			emailNames = append(emailNames, r.FirstName)
		}
	}
	if v.smsEnabled {
		sms, size, err := check(message.SMS, v.sms, smsNames)
		if err != nil {
			return nil, err
		}
		p.SMS = &smsPreview{len(smsNames), sms.Fallback, size, sms.MaxParts, sms.TotalParts}
		p.Warnings = append(p.Warnings, message.MissingRates(v.brief, "SMS metninde", v.sms)...)
		p.addExamples("sms", smsNames, sms.Fallback, func(name string) (string, string) {
			return "", message.Render(v.sms, name)
		}, example{Body: sms.Longest})
		if len(smsNames) == 0 && p.Recipients > 0 {
			p.Warnings = append(p.Warnings, "Bu kitlede SMS ile ulaşılabilen kimse yok, SMS gönderilmeyecek.")
		}
	}
	if v.emailEnabled {
		subject, subjectSize, err := check(message.EmailSubject, v.emailSubject, emailNames)
		if err != nil {
			return nil, err
		}
		body, bodySize, err := check(message.EmailBody, v.emailBody, emailNames)
		if err != nil {
			return nil, err
		}
		// Yedek hitap yalnızca birinde geçebilir.
		fallback := max(subject.Fallback, body.Fallback)
		p.Email = &emailPreview{len(emailNames), fallback, subjectSize, bodySize}
		p.Warnings = append(p.Warnings, message.MissingRates(v.brief, "email'de", v.emailSubject+"\n"+v.emailBody)...)
		// Konu da gövde de en uzun isimde en uzundur, yani iki metin aynı kişiye aittir.
		p.addExamples("email", emailNames, fallback, func(name string) (string, string) {
			return message.Render(v.emailSubject, name), message.Render(v.emailBody, name)
		}, example{Subject: subject.Longest, Body: body.Longest})
		if len(emailNames) == 0 && p.Recipients > 0 {
			p.Warnings = append(p.Warnings, "Bu kitlede email ile ulaşılabilen kimse yok, email gönderilmeyecek.")
		}
	}
	p.Approvable = len(p.Blockers) == 0
	return p, nil
}

// addExamples ilk alıcının metnini, en uzun metni ve varsa yedek hitaplı metni ekler.
func (p *preview) addExamples(channel string, names []string, fallback int,
	render func(name string) (subject, body string), longest example) {
	if len(names) == 0 {
		return
	}
	add := func(kind, subject, body string) {
		p.Examples = append(p.Examples, example{channel, kind, subject, body})
	}
	subject, body := render(names[0])
	add("first", subject, body)
	add("longest", longest.Subject, longest.Body)
	if fallback > 0 {
		subject, body = render("")
		add("fallback", subject, body)
	}
}
