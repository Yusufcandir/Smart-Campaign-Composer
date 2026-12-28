package segment

import (
	"slices"
	"testing"
)

func TestCartIn(t *testing.T) {
	added, notAdded := Rule{Cart: &Cart{Added: true}}, Rule{Cart: &Cart{}}
	for _, tt := range []struct {
		name, brief, text string
		rule              Rule
		want              bool
	}{
		{"ekli", "herkese indirim", "Sepetinizdeki ürünlerde indirim", Rule{}, true},
		{"büyük harf", "herkese indirim", "SEPETİNİZDE İNDİRİM", Rule{}, true},
		{"yanlış olmayan cümle de bulunur", "herkese indirim", "Ürünleri sepetinize ekleyin", Rule{}, true},
		{"sepet yok", "herkese indirim", "Ürünlerde indirim", Rule{}, false},
		{"kitle ekleyenler", "ürün ekleyenlere indirim", "Sepetinizdeki ürünler", added, false},
		{"kitle eklemeyenler", "ürün eklemeyenlere indirim", "Sepetinizdeki ürünler", notAdded, true},
		{"brief'te geçiyor", "SEPETTE %20 indirim", "Sepette %20 indirim", Rule{}, false},
	} {
		if got := tt.rule.CartIn(tt.brief, tt.text); got != tt.want {
			t.Errorf("%s: %t", tt.name, got)
		}
	}
}

func TestSpendIn(t *testing.T) {
	low, high := 1000, 2500
	above, below := 1001, 2499 // "1.000 TL'yi geçen", "2.500 TL'nin altında"
	exact, over, under := 3000, 3001, 2999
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
		{"kural 3000, teklif 2.999 TL", "3.000 TL üzeri harcayanlara 2.999 TL'lik ürünü duyur", "2.999 TL'lik ürün", Rule{TotalSpend: &TotalSpend{MinTL: &exact}}, nil},
		{"kural 3001, brief 3.000 TL", "3.000 TL'yi geçenlere", "3.000 TL üzeri alışverişte", Rule{TotalSpend: &TotalSpend{MinTL: &over}}, []string{"3.000 TL"}},
		{"üst sınır 3000, teklif 3.001 TL", "en fazla 3.000 TL harcayanlara 3.001 TL'lik ürünü duyur", "3.001 TL'lik ürün", Rule{TotalSpend: &TotalSpend{MaxTL: &exact}}, nil},
		{"üst sınır 2999, brief 3.000 TL", "3.000 TL'nin altında harcayanlara", "3.000 TL'ye kadar", Rule{TotalSpend: &TotalSpend{MaxTL: &under}}, []string{"3.000 TL"}},
		{"kuraldaki tutarın kendisi", "1.000 TL'yi geçenlere", "1.001 TL üzeri", Rule{TotalSpend: &TotalSpend{MinTL: &above}}, []string{"1.001 TL"}},
		{"bir fazla, teklifin de koşulu", "1.000 TL'yi geçenlere 1.000 TL üzeri alışverişte", "1.000 TL üzeri", Rule{TotalSpend: &TotalSpend{MinTL: &above}}, nil},
		{"bir eksik, teklifin de koşulu", "2.500 TL altı harcayanlara 2.500 TL üzeri alışverişte", "2.500 TL üzeri", Rule{TotalSpend: &TotalSpend{MaxTL: &below}}, nil},
		{"sınırların iç tarafı", "1.000 ile 2.500 TL arası harcayanlara", "1.001 TL, 2.499 TL", between, nil},
		{"harcama koşulu yok", "herkese 1.000 TL hediye", "1.000 TL hediye", Rule{}, nil},
	}
	for _, tt := range tests {
		if got := tt.rule.SpendIn(tt.brief, tt.text); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, beklenen %q", tt.name, got, tt.want)
		}
	}
}
