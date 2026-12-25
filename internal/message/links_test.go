package message

import (
	"slices"
	"testing"
)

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
		if got := Links(text); !slices.Equal(got, want) {
			t.Errorf("Links(%q) = %q, beklenen %q", text, got, want)
		}
	}
}
