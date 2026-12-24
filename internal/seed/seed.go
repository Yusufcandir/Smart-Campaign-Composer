// Package seed sahte kullanıcıları ve alışveriş geçmişlerini üretir.
package seed

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const userCount = 3000

const day = 24 * time.Hour

type user struct {
	name, city               string
	noEmail, noPhone         bool
	smsConsent, emailConsent bool
	carts, purchases         []time.Duration // başlangıç anından ne kadar önce
}

// edgeCases ilk kullanıcılardır; sıra numarası + 1 kullanıcı kimliğidir.
var edgeCases = []user{
	// İsim
	{name: "", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{2 * day}},
	{name: "   ", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{2 * day}},
	{name: "Abdurrahman Muhammed Selahaddin Alparslan", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{2 * day}},
	{name: "Ayşe Nur", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{2 * day}},
	{name: "Işıl", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{2 * day}},
	{name: "Çağrı", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{2 * day}},
	{name: "Ali", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{2 * day}},
	// İzin ve adres
	{name: "Deniz", city: "İstanbul", smsConsent: true, carts: []time.Duration{2 * day}},
	{name: "Ece", city: "İstanbul", emailConsent: true, carts: []time.Duration{2 * day}},
	{name: "Kerem", city: "İstanbul", carts: []time.Duration{2 * day}},
	{name: "Selin", city: "İstanbul", noPhone: true, smsConsent: true, carts: []time.Duration{2 * day}},
	{name: "Burak", city: "İstanbul", noEmail: true, emailConsent: true, carts: []time.Duration{2 * day}},
	// Sepet ve alışveriş
	{name: "Zeynep", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{3 * day}, purchases: []time.Duration{2 * day}},
	{name: "Mert", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{day}, purchases: []time.Duration{25 * day}},
	{name: "Elif", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{day}, purchases: []time.Duration{31 * day}},
	{name: "Can", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{29 * day}},
	{name: "Buse", city: "İstanbul", smsConsent: true, emailConsent: true, carts: []time.Duration{31 * day}},
	{name: "Emre", city: "İstanbul", smsConsent: true, emailConsent: true},
	// Diğer şehirler
	{name: "Gül", city: "İzmir", smsConsent: true, emailConsent: true, carts: []time.Duration{2 * day}},
	{name: "Şükrü", city: "Şanlıurfa", smsConsent: true, emailConsent: true, carts: []time.Duration{2 * day}},
}

var names = []string{
	"Ahmet", "Aylin", "Ayşe", "Barış", "Berk", "Burcu", "Cem", "Çiğdem", "Deniz", "Derya",
	"Ebru", "Ege", "Elif", "Emine", "Fatma", "Furkan", "Gamze", "Gökhan", "Hakan", "Hatice",
	"Hüseyin", "Irmak", "İbrahim", "İrem", "Kaan", "Leyla", "Mehmet", "Melis", "Mustafa", "Nazlı",
	"Oğuz", "Onur", "Ömer", "Özge", "Pınar", "Selim", "Şeyma", "Tolga", "Umut", "Yağmur",
}

// İstanbul ayrıca ağırlıklandırılır.
var otherCities = []string{
	"Ankara", "İzmir", "Bursa", "Antalya", "Adana", "Konya", "Şanlıurfa", "Gaziantep", "Eskişehir",
}

func randomUser(r *rand.Rand) user {
	u := user{
		name:         names[r.IntN(len(names))],
		city:         otherCities[r.IntN(len(otherCities))],
		noEmail:      r.IntN(100) < 3,
		noPhone:      r.IntN(100) < 3,
		smsConsent:   r.IntN(100) < 75,
		emailConsent: r.IntN(100) < 80,
	}
	if r.IntN(100) < 40 {
		u.city = "İstanbul"
	}
	if r.IntN(100) < 3 {
		u.name = ""
	}
	// from ile to gün önce arasında, dakika hassasiyetinde
	between := func(from, to int) time.Duration {
		return time.Duration(from)*day + time.Duration(r.IntN((to-from)*24*60))*time.Minute
	}
	switch p := r.IntN(100); {
	case p < 40: // sepette bıraktı, bazıları daha önce alışveriş yapmış
		u.carts = append(u.carts, between(1, 29))
		if r.IntN(100) < 30 {
			u.purchases = append(u.purchases, between(35, 365))
		}
	case p < 65: // sepete ekledi ve aldı
		cart := between(2, 29)
		u.carts = append(u.carts, cart)
		u.purchases = append(u.purchases, cart-time.Hour)
	case p < 80: // eski müşteri
		cart := between(35, 365)
		u.carts = append(u.carts, cart)
		u.purchases = append(u.purchases, cart-time.Hour)
	} // kalanların hiç hareketi yok
	return u
}

// Run seed'i yükler. Kişiler, tutarlar ve "kaç gün önce" değerleri hep aynıdır;
// tarihler start anına göre hesaplanır. Var olan kayıtlara dokunmaz, bu yüzden
// tekrar çalışınca ne satır çoğalır ne de geri çekilmiş bir izin geri gelir.
func Run(ctx context.Context, pool *pgxpool.Pool, start time.Time) error {
	r := rand.New(rand.NewPCG(2026, 1231))

	var (
		userIDs                    []int64
		firstNames, cities         []string
		emails, phones             []*string
		smsConsents, emailConsents []bool

		eventIDs, eventUsers []int64
		eventTypes           []string
		eventTimes           []time.Time
		eventAmounts         []*int64
	)
	addEvent := func(userID int64, kind string, ago time.Duration, amount *int64) {
		eventIDs = append(eventIDs, int64(len(eventIDs)+1))
		eventUsers = append(eventUsers, userID)
		eventTypes = append(eventTypes, kind)
		eventTimes = append(eventTimes, start.Add(-ago))
		eventAmounts = append(eventAmounts, amount)
	}

	for i := range userCount {
		id := int64(i + 1)
		var u user
		if i < len(edgeCases) {
			u = edgeCases[i]
		} else {
			u = randomUser(r)
		}

		// Gerçek kişiye ait olamaz: example.com ayrılmış alan adı, 000 geçersiz alan kodu.
		var email, phone *string
		if !u.noEmail {
			email = new(fmt.Sprintf("user%d@example.com", id))
		}
		if !u.noPhone {
			phone = new(fmt.Sprintf("+90000%07d", id))
		}
		userIDs = append(userIDs, id)
		firstNames = append(firstNames, u.name)
		cities = append(cities, u.city)
		emails = append(emails, email)
		phones = append(phones, phone)
		smsConsents = append(smsConsents, u.smsConsent)
		emailConsents = append(emailConsents, u.emailConsent)

		for _, ago := range u.carts {
			addEvent(id, "cart_add", ago, nil)
		}
		for _, ago := range u.purchases {
			addEvent(id, "purchase", ago, new(int64(50_00+r.IntN(4950_00)))) // 50-5000 TL
		}
	}

	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Yalnızca kimlik çakışması atlanır; başka bir çakışma seed hatasıdır ve görünmelidir.
		if _, err := tx.Exec(ctx, `
			INSERT INTO users (id, first_name, email, phone, city, sms_consent, email_consent)
			SELECT * FROM unnest($1::bigint[], $2::text[], $3::text[], $4::text[], $5::text[], $6::boolean[], $7::boolean[])
			ON CONFLICT (id) DO NOTHING`,
			userIDs, firstNames, emails, phones, cities, smsConsents, emailConsents); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO events (id, user_id, type, occurred_at, amount_kurus)
			SELECT * FROM unnest($1::bigint[], $2::bigint[], $3::text[], $4::timestamptz[], $5::bigint[])
			ON CONFLICT (id) DO NOTHING`,
			eventIDs, eventUsers, eventTypes, eventTimes, eventAmounts)
		return err
	})
}
