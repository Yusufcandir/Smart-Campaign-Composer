package segment

import (
	"slices"
	"testing"
)

func TestSpendIn(t *testing.T) {
	low, high := 1000, 2500
	between := Rule{TotalSpend: &TotalSpend{MinTL: &low, MaxTL: &high}}
	tests := []struct {
		name, brief, text string
		rule              Rule
		want              []string
	}{
		{"alt sınır", "1.000 TL üzeri harcayanlara", "1000 TL üzeri alışverişte", Rule{TotalSpend: &TotalSpend{MinTL: &low}}, []string{"1.000 TL"}},
		{"üst sınır", "en fazla 2.500 TL harcayanlara", "2,5 bin TL'ye kadar", Rule{TotalSpend: &TotalSpend{MaxTL: &high}}, []string{"2.500 TL"}},
		{"aralığın iki ucu", "1.000 ile 2.500 TL arası harcayanlara", "1.000-2.500 TL", between, []string{"1.000 TL", "2.500 TL"}},
		{"iki uç aynı", "tam 1.000 TL harcayanlara", "1.000 TL", Rule{TotalSpend: &TotalSpend{MinTL: &low, MaxTL: &low}}, []string{"1.000 TL"}},
		{"bir uç teklifin de koşulu", "1.000 ile 2.500 TL arası harcayanlara 2.500 TL üzeri alışverişte", "1.000 TL, 2.500 TL", between, []string{"1.000 TL"}},
		{"brief'te yazıyla", "bin lira üzeri harcayanlara", "1.000 TL üzeri", Rule{TotalSpend: &TotalSpend{MinTL: &low}}, []string{"1.000 TL"}},
		{"başka tutar", "1.000 TL harcayanlara 500 TL hediye", "500 TL hediye, 11.000 TL", Rule{TotalSpend: &TotalSpend{MinTL: &low}}, nil},
		{"harcama koşulu yok", "herkese 1.000 TL hediye", "1.000 TL hediye", Rule{}, nil},
	}
	for _, tt := range tests {
		if got := tt.rule.SpendIn(tt.brief, tt.text); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, beklenen %q", tt.name, got, tt.want)
		}
	}
}
