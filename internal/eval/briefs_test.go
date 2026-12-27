package eval

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/seed"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// Beklenen her koşul kitleyi değiştirmelidir. Yoksa Claude onu atlasa da sonuç doğru sayılırdı.
func TestEveryExpectedConditionMatters(t *testing.T) {
	pool := dbtest.New(t)
	if err := seed.Run(t.Context(), pool, AsOf); err != nil {
		t.Fatal(err)
	}
	briefs, err := Briefs()
	if err != nil {
		t.Fatal(err)
	}
	audience := func(rule segment.Rule) []segment.Recipient {
		people, err := segment.Audience(t.Context(), pool, &rule, AsOf)
		if err != nil {
			t.Fatal(err)
		}
		return people
	}
	for _, b := range briefs {
		if b.Rule == nil {
			t.Logf("%-18s %s", b.ID, b.expected())
			continue
		}
		all := audience(*b.Rule)
		t.Logf("%-18s %s: %d kişi", b.ID, b.expected(), len(all))
		if len(all) == 0 {
			t.Errorf("%s kimseyi seçmiyor", b.ID)
		}
		without := map[string]func(*segment.Rule) bool{
			"şehir":     func(r *segment.Rule) bool { had := r.Cities != nil; r.Cities = nil; return had },
			"sepet":     func(r *segment.Rule) bool { had := r.Cart != nil; r.Cart = nil; return had },
			"alışveriş": func(r *segment.Rule) bool { had := r.Purchase != nil; r.Purchase = nil; return had },
			"harcama":   func(r *segment.Rule) bool { had := r.TotalSpend != nil; r.TotalSpend = nil; return had },
		}
		for name, remove := range without {
			rule := *b.Rule
			if !remove(&rule) {
				continue
			}
			if missing, extra := difference(all, audience(rule)); missing+extra == 0 {
				t.Errorf("%s: %s koşulu kitleyi değiştirmiyor", b.ID, name)
			}
		}
	}
}

// Prompt'taki örneği sormak ezberi ölçerdi.
func TestBriefsAreNotPromptExamples(t *testing.T) {
	briefs, err := Briefs()
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"segment", "content"} {
		prompt, err := os.ReadFile("../llm/prompts/" + file + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(string(prompt), -1) {
			for _, b := range briefs {
				// Kısa alıntılar "geçen ay" gibi genel sözlerdir.
				if len([]rune(m[1])) > 15 && strings.Contains(b.Brief, strings.TrimSuffix(m[1], ".")) {
					t.Errorf("%s prompt'taki örneği içeriyor: %q", b.ID, m[1])
				}
			}
		}
	}
}

func TestPick(t *testing.T) {
	briefs, err := Briefs()
	if err != nil {
		t.Fatal(err)
	}
	if all, err := pick(briefs, " "); err != nil || len(all) != len(briefs) {
		t.Errorf("boş seçim: %d, %v", len(all), err)
	}
	if two, err := pick(briefs, "bolge, case"); err != nil || len(two) != 2 || two[0].ID != "bolge" || two[1].ID != "case" {
		t.Errorf("iki brief: %+v, %v", two, err)
	}
	if _, err := pick(briefs, "case,yok"); err == nil {
		t.Error("bilinmeyen id kabul edildi")
	}
}
