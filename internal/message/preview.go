package message

import "fmt"

// Preview bir şablonun gerçek kitledeki sonucudur.
type Preview struct {
	OverLimit int    // sınırı aşan kişi sayısı; 0 değilse kampanya onaylanamaz
	Longest   string // en uzun metin

	Fallback        int    // yedek hitap gören kişi sayısı
	FallbackExample string // yedek hitaplı metin, Fallback 0 ise boş

	// Yalnızca SMS için hesaplanır.
	MaxParts   int
	TotalParts int
}

// Preview şablonu bütün isimlerle dener. Şablon geçersizse sonuç dönmez.
func (f Field) Preview(template string, firstNames []string) (*Preview, error) {
	if err := f.Validate(template); err != nil {
		return nil, err
	}
	p := &Preview{}
	// Şablonda değişken yoksa kimse yedek hitap görmez.
	usesName := Render(template, "") != template
	for _, firstName := range firstNames {
		text := Render(template, firstName)
		if Length(text) > Length(p.Longest) {
			p.Longest = text
		}
		if Length(text) > f.limit {
			p.OverLimit++
		}
		if _, fallback := displayName(firstName); fallback && usesName {
			p.Fallback++
			p.FallbackExample = text
		}
		if f == SMS {
			parts := Parts(text)
			p.MaxParts = max(p.MaxParts, parts)
			p.TotalParts += parts
		}
	}
	return p, nil
}

// TooLong sınırın kaç kişide aşıldığını pazarlamacıya anlatır.
func (f Field) TooLong(p *Preview) string {
	return fmt.Sprintf("%s %d kişide %d karakter sınırını aşıyor, en uzunu %d karakter. Onaydan önce kısaltılmalı.",
		f.name, p.OverLimit, f.limit, Length(p.Longest))
}
