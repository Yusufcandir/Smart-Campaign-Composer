package message

import "strings"

// Limit bir alanın gerçek kitledeki uzunluk sınırıdır. Yalnızca sayı içerir,
// bu yüzden modele ve tarayıcıya isim vermeden söylenebilir.
type Limit struct {
	Max  int `json:"limit"`        // isim yerleştirildikten sonraki sınır, UTF-16 birimi
	Name int `json:"longest_name"` // kitlede görünen en uzun isim; isim görmeyen kişi varsa yedek hitap da dahil
}

// Limit sınırı bu isimlere göre hesaplar.
func (f Field) Limit(firstNames []string) Limit {
	limit := Limit{Max: f.limit}
	for _, firstName := range firstNames {
		name, _ := displayName(firstName)
		limit.Name = max(limit.Name, Length(name))
	}
	return limit
}

// Rest değişken uses kez geçtiğinde isim dışındaki metne kalan karakterdir.
func (l Limit) Rest(uses int) int { return max(0, l.Max-uses*l.Name) }

// Excess şablonun en uzun isimle sınırı kaç karakter aştığını söyler; aşmıyorsa 0.
func (l Limit) Excess(template string) int {
	return max(0, Length(strings.ReplaceAll(template, variable, ""))+Uses(template)*l.Name-l.Max)
}

// Uses değişkenin şablonda kaç kez geçtiğidir.
func Uses(template string) int { return strings.Count(template, variable) }
