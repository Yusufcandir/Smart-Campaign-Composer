package message

import (
	"slices"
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
		if got := Rates(text); !slices.Equal(got, want) {
			t.Errorf("Rates(%q) = %q, beklenen %q", text, got, want)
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
		if got := Rates(text); !slices.Equal(got, want) {
			t.Errorf("Rates(%q) = %q, beklenen %q", text, got, want)
		}
	}
}
