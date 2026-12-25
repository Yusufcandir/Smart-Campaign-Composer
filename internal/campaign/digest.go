package campaign

import (
	"crypto/sha256"
	"encoding/binary"
	"io"
	"strconv"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// outgoing bir kişiye bir kanaldan gidecek mesajdır.
type outgoing struct {
	userID      int64
	channel     string
	destination string
	subject     string // SMS'te boş
	body        string
}

// reachable açık kanallardan en az biriyle ulaşılabilen kişilerdir. Kapalı kanalın adresini siler.
func (v *version) reachable(recipients []segment.Recipient) []segment.Recipient {
	var reachable []segment.Recipient
	for _, r := range recipients {
		if !v.smsEnabled {
			r.Phone = nil
		}
		if !v.emailEnabled {
			r.Email = nil
		}
		if r.Phone != nil || r.Email != nil {
			reachable = append(reachable, r)
		}
	}
	return reachable
}

// outgoing versiyonun bu alıcılara göndereceği mesajlardır: alıcı sırasıyla, önce SMS sonra email.
func (v *version) outgoing(recipients []segment.Recipient) []outgoing {
	var all []outgoing
	for _, r := range v.reachable(recipients) {
		if r.Phone != nil {
			all = append(all, outgoing{r.UserID, "sms", *r.Phone, "", message.Render(v.sms, r.FirstName)})
		}
		if r.Email != nil {
			all = append(all, outgoing{r.UserID, "email", *r.Email,
				message.Render(v.emailSubject, r.FirstName), message.Render(v.emailBody, r.FirstName)})
		}
	}
	return all
}

// digest mesajların SHA-256 özetidir. Her alandan önce uzunluğu yazılır; yoksa "ab"+"c" ile
// "a"+"bc" aynı özeti verirdi.
func digest(messages []outgoing) []byte {
	h := sha256.New()
	for _, m := range messages {
		for _, field := range []string{strconv.FormatInt(m.userID, 10), m.channel, m.destination, m.subject, m.body} {
			h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(field))))
			io.WriteString(h, field)
		}
	}
	return h.Sum(nil)
}
