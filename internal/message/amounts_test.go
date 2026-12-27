package message

import (
	"slices"
	"testing"
)

func TestAmounts(t *testing.T) {
	tests := []struct {
		text string
		want []float64
	}{
		{"4.000 TL", []float64{4000}},
		{"4000 TL", []float64{4000}},
		{"4 000 TL", []float64{4000}},
		{"4\u00a0000\u00a0TL", []float64{4000}},
		{"4,000 TL", []float64{4000}},
		{"4.000,00 TL", []float64{4000}},
		{"4.000,50 TL", []float64{4000.5}},
		{"4000TL", []float64{4000}},
		{"4 bin TL", []float64{4000}},
		{"4 BİN TL", []float64{4000}},
		{"2,5 bin lira", []float64{2500}},
		{"4 bin 500 TL", []float64{4500}},
		{"₺4.000", []float64{4000}},
		{"4.000 ₺", []float64{4000}},
		{"4.000 TRY", []float64{4000}},
		{"4.000 Türk lirası", []float64{4000}},
		{"4.000 LİRA", []float64{4000}},
		{"4.000 TL'lik, 750 TL'yi, 500 liralık", []float64{4000, 750, 500}},
		{"Müjde.4.000 TL", []float64{4000}},
		{"4.000 TL ve 4000 TL", []float64{4000, 4000}},
		{"1.250.000 TL", []float64{1250000}},
		{"14.000 TL", []float64{14000}},
		{"1.000 ile 2.500 TL arası", []float64{1000, 2500}},
		{"1.000-2.500 TL", []float64{1000, 2500}},
		{"1.000'den 2.500 TL'ye", []float64{1000, 2500}},
		{"1.000 TL ile 2.500 TL", []float64{1000, 2500}},
		{"₺1.000-2.500", []float64{1000, 2500}},
		{"1-2 bin TL", []float64{1000, 2000}},
		{"500 ile 2 bin TL", []float64{500, 2000}},
		{"%40 500 TL", []float64{500}},
		{"yüzde 40, 500 TL", []float64{500}},
		{"4000 ürün, 4 bin kişi, %40, 31.12.2026, 0850 400 40 00", nil},
		{"1234.000 TL", nil},
		{"dört bin lira", nil}, // bilinen eksik
		{"", nil},
	}
	for _, tt := range tests {
		if got := Amounts(tt.text); !slices.Equal(got, tt.want) {
			t.Errorf("%q: %v, beklenen %v", tt.text, got, tt.want)
		}
	}
}
