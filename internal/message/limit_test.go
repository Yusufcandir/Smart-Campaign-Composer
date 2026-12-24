package message

import (
	"strings"
	"testing"
)

func TestLimitUsesLongestDisplayedName(t *testing.T) {
	long := strings.Repeat("a", 41)
	tests := []struct {
		name  string
		names []string
		want  int
	}{
		{"kitle boş", nil, 0},
		{"kısa isim", []string{"Ali"}, 3},
		{"yedek hitap isimden uzun", []string{"Ali", ""}, 18},
		{"uzun isim yedek hitaptan uzun", []string{"", long, "Ali"}, 41},
		{"50 karakterden uzun isim görünmez", []string{strings.Repeat("a", 51)}, 18},
		{"fazla boşluk sayılmaz", []string{"  Ali  Can "}, 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SMS.Limit(tt.names); got != (Limit{160, tt.want}) {
				t.Errorf("Limit = %+v, beklenen isim %d", got, tt.want)
			}
		})
	}
}

func TestLimitCountsEveryUseOfTheName(t *testing.T) {
	limit := Limit{Max: 160, Name: 41}
	for uses, want := range []int{160, 119, 78, 37, 0} {
		if got := limit.Rest(uses); got != want {
			t.Errorf("Rest(%d) = %d, beklenen %d", uses, got, want)
		}
	}
	// Sınır hesabı gerçek yerleştirmeyle aynı sonucu vermeli.
	names := []string{"Ali", "", strings.Repeat("ş", 41)}
	for _, text := range []string{
		variable + strings.Repeat(".", 119), variable + strings.Repeat(" ", 120),
		variable + " " + variable + strings.Repeat(".", 77), variable + " " + variable + strings.Repeat(".", 78),
		strings.Repeat("😀", 80), strings.Repeat("😀", 81),
	} {
		p, err := SMS.Preview(text, names)
		if err != nil {
			t.Fatal(err)
		}
		if want := max(0, Length(p.Longest)-160); SMS.Limit(names).Excess(text) != want {
			t.Errorf("%q: Excess = %d, beklenen %d", text, SMS.Limit(names).Excess(text), want)
		}
	}
}
