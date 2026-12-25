package campaign

import (
	"bytes"
	"slices"
	"testing"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// Metinler uç uca aynı olsa da alanların sınırı farklıysa özet farklı olmalı.
func TestDigestSeparatesFields(t *testing.T) {
	tests := []struct {
		name string
		a, b []outgoing
	}{
		{"konu ve gövde", []outgoing{{1, "email", "x", "ab", "c"}}, []outgoing{{1, "email", "x", "a", "bc"}}},
		{"adres ve konu", []outgoing{{1, "email", "ab", "c", "x"}}, []outgoing{{1, "email", "a", "bc", "x"}}},
		{"kimlik ve kanal", []outgoing{{1, "2sms", "x", "", "x"}}, []outgoing{{12, "sms", "x", "", "x"}}},
		{"boş alanın yeri", []outgoing{{1, "sms", "x", "", "a"}}, []outgoing{{1, "sms", "x", "a", ""}}},
		{"iki mesaj arası", []outgoing{{1, "sms", "x", "", "a"}, {2, "sms", "x", "", "b"}}, []outgoing{{1, "sms", "x", "", "a2"}, {2, "sms", "x", "", "b"}}},
		{"eksik mesaj", []outgoing{{1, "sms", "x", "", "a"}, {2, "sms", "x", "", "b"}}, []outgoing{{1, "sms", "x", "", "a"}}},
		{"sıra", []outgoing{{1, "sms", "x", "", "a"}, {2, "sms", "x", "", "b"}}, []outgoing{{2, "sms", "x", "", "b"}, {1, "sms", "x", "", "a"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if bytes.Equal(digest(tt.a), digest(tt.b)) {
				t.Error("farklı mesajların özeti aynı")
			}
			if !bytes.Equal(digest(tt.a), digest(slices.Clone(tt.a))) {
				t.Error("aynı mesajların özeti farklı")
			}
		})
	}
}

func person(id int64, name, phone, email string) segment.Recipient {
	r := segment.Recipient{UserID: id, FirstName: name}
	if phone != "" {
		r.Phone = &phone
	}
	if email != "" {
		r.Email = &email
	}
	return r
}

// Özet yalnızca gidecek mesajlara bağlıdır.
func TestDigestFollowsWhatWouldBeSent(t *testing.T) {
	named := version{smsEnabled: true, sms: "Merhaba {{first_name}}", emailEnabled: true, emailSubject: "k", emailBody: "g"}
	plain, smsOnly := named, named
	plain.sms = "Merhaba"
	smsOnly.emailEnabled = false
	base := person(1, "Ali", "+901", "a@x")
	tests := []struct {
		name    string
		v       version
		changed segment.Recipient
		same    bool
	}{
		{"isim, metinde var", named, person(1, "Veli", "+901", "a@x"), false},
		{"isim, metinde yok", plain, person(1, "Veli", "+901", "a@x"), true},
		{"isimde görünmeyen boşluk", named, person(1, " Ali ", "+901", "a@x"), true},
		{"telefon", named, person(1, "Ali", "+902", "a@x"), false},
		{"email", named, person(1, "Ali", "+901", "b@x"), false},
		{"SMS izni gitti", named, person(1, "Ali", "", "a@x"), false},
		{"kapalı kanalın adresi", smsOnly, person(1, "Ali", "+901", "b@x"), true},
		{"kapalı kanalın izni", smsOnly, person(1, "Ali", "+901", ""), true},
		{"başka kullanıcı", named, person(2, "Ali", "+901", "a@x"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := digest(tt.v.outgoing([]segment.Recipient{base}))
			after := digest(tt.v.outgoing([]segment.Recipient{tt.changed}))
			if bytes.Equal(before, after) != tt.same {
				t.Errorf("özet aynı = %t, beklenen %t", !tt.same, tt.same)
			}
		})
	}
}
