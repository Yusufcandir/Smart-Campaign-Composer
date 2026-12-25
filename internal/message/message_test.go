package message

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/seed"
)

var allFields = []Field{SMS, EmailSubject, EmailBody}

func TestRenderName(t *testing.T) {
	name50, name51 := strings.Repeat("ş", 50), strings.Repeat("ş", 51)
	for name, want := range map[string]string{
		"Ali":              "Ali",
		"  Ayşe \t  Nur\n": "Ayşe Nur",
		"Ali\a\r\nBcc: x":  "Ali Bcc: x", // isim konuya satır sonu sokamaz
		"Abdurrahman Muhammed Selahaddin Alparslan": "Abdurrahman Muhammed Selahaddin Alparslan",
		name50:           name50,
		name51:           "Değerli Müşterimiz",
		"":               "Değerli Müşterimiz",
		"   ":            "Değerli Müşterimiz",
		"\u200b":         "Değerli Müşterimiz", // görünmeyen karakter
		"{{first_name}}": "{{first_name}}",     // isim yeniden işlenmez
	} {
		if got := Render("Merhaba {{first_name}}, hoş geldin", name); got != "Merhaba "+want+", hoş geldin" {
			t.Errorf("isim %q: %q", name, got)
		}
	}
}

// Email düz metindir: HTML işlenmez ve değiştirilmez.
func TestHTMLStaysText(t *testing.T) {
	if got := Render("<b>Merhaba</b> {{first_name}} & ailesi", "<i>Ali</i>"); got != "<b>Merhaba</b> <i>Ali</i> & ailesi" {
		t.Errorf("metin değişti: %q", got)
	}
}

func TestValidateAccepts(t *testing.T) {
	for _, template := range []string{
		"Merhaba {{first_name}}, sepetin seni bekliyor",
		"{{first_name}}",
		"Fırsat senin {{first_name}}!",
		"{{first_name}} için %20 indirim",
		"{{first_name}} {{first_name}}",
		"İsimsiz mesaj, Türkiye'de geçerli",
	} {
		for _, f := range allFields {
			if err := f.Validate(template); err != nil {
				t.Errorf("%s, %q: %v", f.name, template, err)
			}
		}
	}
	for _, f := range []Field{SMS, EmailBody} {
		if err := f.Validate("Merhaba {{first_name}},\n\nSepetin seni bekliyor."); err != nil {
			t.Errorf("%s satır sonu içerebilmeli: %v", f.name, err)
		}
	}
}

func TestValidateRejects(t *testing.T) {
	tests := []struct{ name, template, want string }{
		{"boş", "", "boş olamaz"},
		{"yalnızca boşluk", " \t\n ", "boş olamaz"},
		{"görünmeyen karakter", "\u200b", "boş olamaz"},

		{"bilinmeyen alan", "Merhaba {{last_name}}, {{ad}}", "bilinmeyen alan: {{last_name}}, {{ad}}. Kullanılabilen tek alan {{first_name}}"},
		{"boşluklu alan", "Merhaba {{ first_name }}", "bilinmeyen alan"},
		{"büyük harfli alan", "Merhaba {{First_Name}}", "bilinmeyen alan"},
		{"tek parantez", "Merhaba {first_name}", "süslü parantez"},
		{"eksik parantez", "Merhaba {{first_name}", "süslü parantez"},
		{"fazla parantez", "Merhaba {{{first_name}}}", "süslü parantez"},

		{"düz kesme işareti", "{{first_name}}'e özel", "ek getirilemez"},
		{"kıvrık kesme işareti", "{{first_name}}’e özel", "ek getirilemez"},
		{"ters kesme işareti", "{{first_name}}‘e özel", "ek getirilemez"},
		{"grave", "{{first_name}}`e özel", "ek getirilemez"},
		{"akut", "{{first_name}}´e özel", "ek getirilemez"},
		{"bitişik harf", "{{first_name}}ciğim merhaba", "ek getirilemez"},
		{"bitişik Türkçe harf", "{{first_name}}ı bekliyoruz", "ek getirilemez"},
		{"bitişik rakam", "{{first_name}}1", "ek getirilemez"},
		{"ikinci değişkende ek", "{{first_name}}, bu {{first_name}}'e özel", "ek getirilemez"},
	}
	for _, tt := range tests {
		for _, f := range allFields {
			p, err := f.Preview(tt.template, []string{"Ali"})
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.HasPrefix(err.Error(), f.name) {
				t.Errorf("%s, %s: hata = %v, beklenen %q", f.name, tt.name, err, tt.want)
			}
			if p != nil {
				t.Errorf("%s, %s: hatayla birlikte sonuç döndü", f.name, tt.name)
			}
		}
	}
}

func TestSubjectIsOneLine(t *testing.T) {
	for _, char := range []string{"\n", "\r\n", "\t", "\x00", "\x7f", "\u0085", "\u2028", "\u2029"} {
		err := EmailSubject.Validate("Merhaba" + char + "Bcc: x@example.com")
		if err == nil || !strings.Contains(err.Error(), "kontrol karakteri") {
			t.Errorf("%q: hata = %v", char, err)
		}
	}
}

// PostgreSQL metinde NUL kabul etmez; hata kayıt sırasında değil burada çıkmalı.
func TestBodiesRejectControlCharacters(t *testing.T) {
	for _, f := range []Field{SMS, EmailBody} {
		for _, char := range []string{"\x00", "\a", "\v", "\f", "\x1b", "\x7f", "\u0085"} {
			err := f.Validate("Merhaba" + char + "sepetin seni bekliyor")
			if err == nil || !strings.Contains(err.Error(), "kontrol karakteri") {
				t.Errorf("%s, %q: hata = %v", f.name, char, err)
			}
		}
		if err := f.Validate("Merhaba\r\n\tSepetin\nseni bekliyor"); err != nil {
			t.Errorf("%s satır sonu ve sekme içerebilmeli: %v", f.name, err)
		}
	}
}

func TestLimitsApplyAfterName(t *testing.T) {
	for _, tt := range []struct {
		field     Field
		fixed     int // isim dışındaki metin
		overLimit int
	}{
		{SMS, 157, 0}, // Ali ile tam 160
		{SMS, 158, 1},
		{EmailSubject, 77, 0}, // Ali ile tam 80
		{EmailSubject, 78, 1},
		{EmailBody, 9997, 0}, // Ali ile tam 10.000
		{EmailBody, 9998, 1},
	} {
		template := "{{first_name}}" + strings.Repeat(" ş", tt.fixed/2) + strings.Repeat("!", tt.fixed%2)
		p, err := tt.field.Preview(template, []string{"Ali", "Al"})
		if err != nil {
			t.Fatal(err)
		}
		if p.OverLimit != tt.overLimit || Length(p.Longest) != tt.fixed+3 || !strings.HasPrefix(p.Longest, "Ali") {
			t.Errorf("%s %d+3: aşan %d, en uzun %d karakter", tt.field.name, tt.fixed, p.OverLimit, Length(p.Longest))
		}
	}
	// Yedek hitap da sınıra girer: 143 + 18 = 161.
	p, err := SMS.Preview("{{first_name}} "+strings.Repeat("a", 142), []string{"Ali", ""})
	if err != nil || p.OverLimit != 1 {
		t.Errorf("yedek hitapla aşan = %+v, %v; beklenen 1", p, err)
	}
}

func TestFallbackIsReported(t *testing.T) {
	names := []string{"Ayşe", "", "   ", strings.Repeat("a", 51), "Ali"}
	p, err := SMS.Preview("Sayın {{first_name}} Hanım, merhaba", names)
	if err != nil {
		t.Fatal(err)
	}
	if p.Fallback != 3 || p.FallbackExample != "Sayın Değerli Müşterimiz Hanım, merhaba" {
		t.Errorf("yedek hitap = %d, örnek %q", p.Fallback, p.FallbackExample)
	}

	for template, names := range map[string][]string{
		"Merhaba {{first_name}}": {"Ayşe", "Ali"},
		"İsimsiz mesaj":          {"", "Ali"},
	} {
		p, err := SMS.Preview(template, names)
		if err != nil || p.Fallback != 0 || p.FallbackExample != "" {
			t.Errorf("%q yedek hitap kullanmamalı: %+v, %v", template, p, err)
		}
	}
}

func TestLength(t *testing.T) {
	for text, want := range map[string]int{"şğıİçö": 6, "€₺": 2, "😀": 2} {
		if got := Length(text); got != want {
			t.Errorf("%q = %d, beklenen %d", text, got, want)
		}
	}
}

func TestParts(t *testing.T) {
	a, s := func(n int) string { return strings.Repeat("a", n) }, func(n int) string { return strings.Repeat("ş", n) }
	tests := []struct {
		name, text string
		want       int
	}{
		{"GSM 160", a(160), 1},
		{"GSM 161", a(161), 2},
		{"GSM 306", a(306), 2},
		{"GSM 307", a(307), 3},
		{"159 ve €: 161 yer", a(159) + "€", 2},
		{"158 ve €: 160 yer", a(158) + "€", 1},
		{"€ parça sonuna sığmaz", a(152) + "€" + a(152), 3}, // 306 yer, ama ilk parçada 1 yer boş kalır
		{"UCS-2 70", s(70), 1},
		{"UCS-2 71", s(71), 2},
		{"UCS-2 134", s(134), 2},
		{"UCS-2 135", s(135), 3},
		{"emoji parça sonuna sığmaz", s(66) + "😀" + s(66), 3},
		{"tek Türkçe harf", a(99) + "ş", 2},
		{"GSM'deki Türkçe harfler", strings.Repeat("öüÖÜÇ", 32), 1},
	}
	for _, r := range "şğıİŞĞç₺’…" {
		tests = append(tests, struct {
			name, text string
			want       int
		}{"GSM'de yok: " + string(r), a(70) + string(r), 2})
	}
	for _, tt := range tests {
		if got := Parts(tt.text); got != tt.want {
			t.Errorf("%s = %d parça, beklenen %d", tt.name, got, tt.want)
		}
	}
}

// İsim tek başına kodlamayı değiştirebilir.
func TestPartsDependOnName(t *testing.T) {
	p, err := SMS.Preview("Merhaba {{first_name}}, "+strings.Repeat("a", 90), []string{"Ali", "Işıl", "Ece"})
	if err != nil || p.MaxParts != 2 || p.TotalParts != 4 {
		t.Errorf("parça = %+v, %v; beklenen en çok 2, toplam 4", p, err)
	}
}

// En uzun seed ismi 41 karakterdir (kullanıcı 3).
func TestSeedNames(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	if err := seed.Run(ctx, pool, time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	rows, _ := pool.Query(ctx, `SELECT first_name FROM users`)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	var unnamed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE trim(first_name) = ''`).Scan(&unnamed); err != nil {
		t.Fatal(err)
	}
	for fixed, overLimit := range map[int]int{119: 0, 120: 1} {
		p, err := SMS.Preview("{{first_name}} "+strings.Repeat("a", fixed-1), names)
		if err != nil {
			t.Fatal(err)
		}
		if len(names) != 3000 || p.OverLimit != overLimit || p.Fallback != unnamed || unnamed == 0 {
			t.Errorf("%d karakter, %d isim: aşan %d (beklenen %d), yedek hitap %d (beklenen %d)",
				fixed, len(names), p.OverLimit, overLimit, p.Fallback, unnamed)
		}
	}
}
