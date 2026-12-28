package generate

import (
	"errors"
	"strings"
	"testing"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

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
			c, _, _, err := parseContent(&segment.Rule{}, brief, tt.output)
			if tt.want == "" {
				if err != nil || c == nil {
					t.Fatalf("hata = %v", err)
				}
				return
			}
			var invalid *invalidError
			if c != nil || !errors.As(err, &invalid) || invalid.fixable || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("içerik = %v, hata = %v, beklenen %q", c, err, tt.want)
			}
		})
	}
}

func TestParseContentReportsEveryProblem(t *testing.T) {
	_, _, _, err := parseContent(&segment.Rule{}, "duyur", `{"sms": "%50 {{x}}", "email_subject": "a", "email_body": "kotu.com"}`)
	for _, want := range []string{"{{x}}", "%50", "kotu.com"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("hata %q içermeli: %v", want, err)
		}
	}
}

func TestMissingRateIsOnlyAWarning(t *testing.T) {
	c, _, _, err := parseContent(&segment.Rule{}, "%30 indirim, stokların %80'i bitti", validContent)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) != 2 || !strings.Contains(c.Warnings[0], "%80") {
		t.Errorf("uyarılar = %q", c.Warnings)
	}
}
