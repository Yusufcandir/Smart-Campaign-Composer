package generate

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestRates(t *testing.T) {
	for text, want := range map[string][]string{
		"%30 indirim, 30% off, yüzde 30, yüzde otuz": {"30"},
		"% 30 indirim":                    {"30"},
		"30 % indirim":                    {"30"},
		"%30'a varan":                     {"30"},
		"YÜZDE KIRK BEŞ ve Yüzde Yirmi":   {"45", "20"},
		"yüzde yirmibeşlik, yüzde altmış": {"25", "60"},
		"yüzde altı":                      {"6"},
		"yüzde otuza varan":               {"30"},
		"yüzde on birlikte":               {"10"},
		"yüzde on bir indirim":            {"11"},
		"yüzde yüz":                       {"100"},
		"%12,5 ve %12.5 ve %30,0":         {"12.5", "30"},
		"30% 100 TL":                      {"30"},
		"2 %30":                           {"30"},
		"yüzde\u00a030":                   {"30"},
		"bu yüzden on kişi, yüzde, 30 gün, son 2 saat": nil,
	} {
		if got := rates(text); !slices.Equal(got, want) {
			t.Errorf("rates(%q) = %q, beklenen %q", text, got, want)
		}
	}
}

// Aralığın yalnızca bir ucunda yüzde işareti olabilir, iki ucu da orandır.
func TestRatesFindsBothEndsOfRange(t *testing.T) {
	for text, want := range map[string][]string{
		"%30-50 indirim":               {"30", "50"},
		"%30 – 50 indirim":             {"30", "50"},
		"%30-50'ye varan":              {"30", "50"},
		"%30-50'lik indirim":           {"30", "50"},
		"%30-50lik indirim":            {"30", "50"},
		"%30-50 Kasım indirimi":        {"30", "50"},
		"%30 - 31 Aralık'a kadar":      {"30"},
		"%30-50 arası, 2 gün":          {"30", "50"},
		"%30-50.":                      {"30", "50"},
		"%30 ile 50 arası":             {"30", "50"},
		"%30 ila 50 indirim":           {"30", "50"},
		"%30'dan 50'ye varan":          {"30", "50"},
		"30-50% indirim":               {"50", "30"},
		"30 ile 50% arasında":          {"50", "30"},
		"30 ile %50 arası":             {"50", "30"},
		"30%-50 indirim":               {"30", "50"},
		"%30-%50":                      {"30", "50"},
		"%12,5-20":                     {"12.5", "20"},
		"yüzde 30-50":                  {"30", "50"},
		"Yüzde otuz ile elli arası":    {"30", "50"},
		"yüzde otuz beş-kırk":          {"35", "40"},
		"yüzde otuzdan elliye varan":   {"30", "50"},
		"%30 - 100 TL üzeri":           {"30"},
		"%30-100TL üzeri":              {"30"},
		"%30 - 100 liralık alışverişe": {"30"},
		"%30 - 1.000.000 TL":           {"30"},
		"%30 - 2 gün kaldı":            {"30"},
		"%30 - 18:00'e kadar":          {"30"},
		"%30 ile 50 yeni ürün":         {"30"},
		"%30 - 500 puan":               {"30"},
		"yüzde otuz - online mağazada": {"30"},
		"31.12.2026-%50":               {"50"},
		"100 TL - %50, 2 ürün - 30%":   {"50", "30"},
	} {
		if got := rates(text); !slices.Equal(got, want) {
			t.Errorf("rates(%q) = %q, beklenen %q", text, got, want)
		}
	}
}

func TestLinks(t *testing.T) {
	for text, want := range map[string][]string{
		"https://www.Ornek.com/Yaz?a=B.":     {"ornek.com/Yaz?a=B"},
		"HTTPS://WWW.ORNEK.COM/yaz":          {"ornek.com/yaz"},
		"Ornek.com/Yaz?u=https://B.com/C":    {"ornek.com/Yaz?u=https://B.com/C"},
		"Ornek.com?Kod=A":                    {"ornek.com?Kod=A"},
		"bit.ly/Ab3X bit.ly/ab3x":            {"bit.ly/Ab3X", "bit.ly/ab3x"},
		"ornek.com'a gel":                    {"ornek.com"},
		"bit.ly/abc, ornek.com.tr!":          {"bit.ly/abc", "ornek.com.tr"},
		"http://10.0.0.1/x":                  {"10.0.0.1/x"},
		"Kaçırma.Hemen gel.Merhaba 5.000 TL": nil,
	} {
		if got := links(text); !slices.Equal(got, want) {
			t.Errorf("links(%q) = %q, beklenen %q", text, got, want)
		}
	}
}

const validContent = `{"sms": "Merhaba {{first_name}}, %30 indirim!", "email_subject": "%30 indirim", "email_body": "Yüzde otuz indirim."}`

func TestParseContent(t *testing.T) {
	const brief = "İstanbul'a %30 indirim duyur: ornek.com/yaz"
	with := func(old, new string) string { return strings.Replace(validContent, old, new, 1) }
	tests := []struct{ name, output, want string }{
		{"geçerli", validContent, ""},
		{"brief'teki bağlantı", with("indirim!", "https://ornek.com/yaz"), ""},
		{"JSON değil", "Merhaba", "JSON nesnesi"},
		{"yarım", validContent[:40], "JSON nesnesi"},
		{"fazla metin", validContent + "x", "JSON nesnesi"},
		{"alan eksik", `{"sms": "%30", "email_subject": "a"}`, "JSON nesnesi"},
		{"alan adı farklı", with(`"sms"`, `"SMS"`), "sms alanı eksik"},
		{"alan null", with(`"Yüzde otuz indirim."`, "null"), "email_body alanı eksik"},
		{"alan sayı", with(`"Yüzde otuz indirim."`, "5"), "JSON nesnesi"},
		{"boş metin", with("Yüzde otuz indirim.", " "), "Email gövdesi boş olamaz"},
		{"bilinmeyen değişken", with("first_name", "city"), "bilinmeyen alan"},
		{"uydurma oran", with("Yüzde otuz", "Yüzde elli"), "Brief'te olmayan oran: %50"},
		{"uydurma bağlantı", with("indirim!", "kotu.com"), "Brief'te olmayan bağlantı: kotu.com"},
		{"brief'te olmayan aralık ucu", with("%30 indirim!", "%30-50 indirim!"), "Brief'te olmayan oran: %50"},
		{"yolun harf büyüklüğü farklı", with("indirim!", "ornek.com/Yaz"), "ornek.com/Yaz"},
		{"alan adının harf büyüklüğü farklı", with("indirim!", "Ornek.COM/yaz"), ""},
		{"bağlantının farklı yolu", with("indirim!", "ornek.com/kis"), "ornek.com/kis"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := parseContent(brief, tt.output)
			if tt.want == "" {
				if err != nil || c == nil {
					t.Fatalf("hata = %v", err)
				}
				return
			}
			var invalid *invalidError
			if c != nil || !errors.As(err, &invalid) || invalid.tooLong || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("içerik = %v, hata = %v, beklenen %q", c, err, tt.want)
			}
		})
	}
}

func TestParseContentReportsEveryProblem(t *testing.T) {
	_, err := parseContent("duyur", `{"sms": "%50 {{x}}", "email_subject": "a", "email_body": "kotu.com"}`)
	for _, want := range []string{"{{x}}", "%50", "kotu.com"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("hata %q içermeli: %v", want, err)
		}
	}
}

func TestMissingRateIsOnlyAWarning(t *testing.T) {
	c, err := parseContent("%30 indirim, stokların %80'i bitti", validContent)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) != 2 || !strings.Contains(c.Warnings[0], "%80") {
		t.Errorf("uyarılar = %q", c.Warnings)
	}
}
