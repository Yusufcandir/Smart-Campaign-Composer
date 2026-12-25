// Package segment LLM'in ürettiği kitle kuralını doğrular, okunur cümleye çevirir
// ve sabit bir SQL sorgusuyla alıcıları bulur.
package segment

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxDays            = 365
	maxTL              = 1_000_000
	maxUnsupported     = 10
	maxUnsupportedText = 200
)

// Rule doğrulanmış kuraldır. Koşullar "ve" ile bağlanır, nil olan koşul yoktur.
type Rule struct {
	Cities     *Cities     `json:"cities"`
	Cart       *Cart       `json:"cart"`
	Purchase   *Purchase   `json:"purchase"`
	TotalSpend *TotalSpend `json:"total_spend"`
}

// Cities listedeki şehirleri dahil eder (include) veya hariç tutar (exclude).
type Cities struct {
	Mode  string   `json:"mode"`
	Names []string `json:"names"`
}

// Cart son Days günde sepete ürün eklenip eklenmediğidir. Days nil ise bütün geçmiş.
type Cart struct {
	Added bool `json:"added"`
	Days  *int `json:"days"`
}

// Purchase son Days günde alışveriş yapılıp yapılmadığıdır. Days nil ise bütün geçmiş.
type Purchase struct {
	Made bool `json:"made"`
	Days *int `json:"days"`
}

// TotalSpend bütün geçmişteki toplam alışveriştir. En az bir alışveriş ister.
type TotalSpend struct {
	MinTL *int `json:"min_tl"`
	MaxTL *int `json:"max_tl"`
}

// Everyone kuralın hiç koşulu olmadığını söyler.
func (r Rule) Everyone() bool { return r == Rule{} }

// UnsupportedError brief'te desteklenmeyen istekler olduğunu söyler: kitle koşulu veya
// gönderim zamanı.
// Modele geri sorulmaz, pazarlamacıya gösterilir.
type UnsupportedError struct{ Conditions []string }

func (e *UnsupportedError) Error() string {
	return "Bu istekler desteklenmiyor: " + strings.Join(e.Conditions, "; ") + ". " +
		"Brief'i düzenleyip yeniden deneyin. Kullanılabilen kitle koşulları: şehir, " +
		"sepete ekleme, alışveriş ve toplam harcama. Bölge yerine şehirleri tek tek yazabilirsiniz."
}

// Parse LLM çıktısını doğrular. ignored modelin kitleyle ilgisiz saydığı isteklerdir;
// üretimi durdurmaz ama model yanılmış olabileceği için pazarlamacıya gösterilir.
//
// Hata varsa kural her zaman nil'dir; boş bir Rule "bütün kullanıcılar" demek olduğu
// için hatayla birlikte dönmez. *UnsupportedError dışındaki hatalar çıktının geçersiz
// olduğunu anlatır ve modele geri verilebilir.
func Parse(data []byte) (_ *Rule, ignored []string, _ error) {
	top, err := object(data, "çıktı", "segment", "unsupported")
	if err != nil {
		return nil, nil, err
	}
	items, err := value[[]json.RawMessage](top, "unsupported")
	if err != nil {
		return nil, nil, err
	}
	if len(items) > maxUnsupported {
		return nil, nil, fmt.Errorf("unsupported en fazla %d istek içerebilir", maxUnsupported)
	}
	unsupported, ignored := []string{}, []string{}
	for _, item := range items {
		kind, text, err := parseUnsupported(item)
		if err != nil {
			return nil, nil, err
		}
		if kind == "content" {
			ignored = append(ignored, text)
		} else {
			unsupported = append(unsupported, text)
		}
	}

	fields, err := object(top["segment"], "segment", "cities", "cart", "purchase", "total_spend")
	if err != nil {
		return nil, nil, err
	}
	var rule Rule
	if !isNull(fields["cities"]) {
		var unknown []string
		if rule.Cities, unknown, err = parseCities(fields["cities"]); err != nil {
			return nil, nil, err
		}
		// Bilinmeyen şehir modele geri sorulmaz: model "Kadıköy"ü "İstanbul" yapıp
		// kitleyi sessizce büyütebilir.
		for _, name := range unknown {
			unsupported = append(unsupported, name+" (il listesinde yok)")
		}
	}
	if !isNull(fields["cart"]) {
		cart := &Cart{}
		if cart.Added, cart.Days, err = parseActivity(fields["cart"], "cart", "added"); err != nil {
			return nil, nil, err
		}
		rule.Cart = cart
	}
	if !isNull(fields["purchase"]) {
		purchase := &Purchase{}
		if purchase.Made, purchase.Days, err = parseActivity(fields["purchase"], "purchase", "made"); err != nil {
			return nil, nil, err
		}
		rule.Purchase = purchase
	}
	if !isNull(fields["total_spend"]) {
		if rule.TotalSpend, err = parseSpend(fields["total_spend"]); err != nil {
			return nil, nil, err
		}
	}
	if len(unsupported) > 0 {
		return nil, nil, &UnsupportedError{unsupported}
	}
	return &rule, ignored, nil
}

// check koşulu olup içi boş kalan kuralı reddeder. SQL'de boş koşul "koşul yok" demektir,
// yani böyle bir kural bütün kullanıcıları seçerdi.
func (r *Rule) check() error {
	switch {
	case r == nil:
		return errors.New("segment kuralı yok")
	case r.Cities != nil && len(r.Cities.Names) == 0:
		return errors.New("şehir koşulu var ama şehir listesi boş")
	case r.Cities != nil && r.Cities.Mode != "include" && r.Cities.Mode != "exclude":
		return fmt.Errorf("bilinmeyen şehir koşulu: %q", r.Cities.Mode)
	case r.TotalSpend != nil && r.TotalSpend.MinTL == nil && r.TotalSpend.MaxTL == nil:
		return errors.New("harcama koşulu var ama sınırı yok")
	}
	return nil
}

func parseUnsupported(data json.RawMessage) (kind, text string, err error) {
	fields, err := object(data, "unsupported öğesi", "kind", "text")
	if err != nil {
		return "", "", err
	}
	if kind, err = value[string](fields, "kind"); err != nil {
		return "", "", err
	}
	if kind != "audience" && kind != "send_time" && kind != "content" {
		return "", "", errors.New("unsupported içindeki kind audience, send_time veya content olmalı")
	}
	if text, err = value[string](fields, "text"); err != nil {
		return "", "", err
	}
	return kind, text, checkText("unsupported", text)
}

func parseCities(data json.RawMessage) (cities *Cities, unknown []string, err error) {
	fields, err := object(data, "cities", "mode", "names")
	if err != nil {
		return nil, nil, err
	}
	cities = &Cities{}
	if cities.Mode, err = value[string](fields, "mode"); err != nil {
		return nil, nil, err
	}
	if cities.Mode != "include" && cities.Mode != "exclude" {
		return nil, nil, fmt.Errorf("cities.mode include veya exclude olmalı")
	}
	names, err := value[[]string](fields, "names")
	if err != nil {
		return nil, nil, err
	}
	if len(names) == 0 || len(names) > len(provinces) {
		return nil, nil, fmt.Errorf("cities.names 1-%d şehir içermeli", len(provinces))
	}
	for _, name := range names {
		if err := checkText("cities.names", name); err != nil {
			return nil, nil, err
		}
		province, ok := findProvince(name)
		switch {
		case !ok:
			unknown = append(unknown, name)
		case !slices.Contains(cities.Names, province):
			cities.Names = append(cities.Names, province)
		}
	}
	return cities, unknown, nil
}

func parseActivity(data json.RawMessage, name, flag string) (happened bool, days *int, err error) {
	fields, err := object(data, name, flag, "days")
	if err != nil {
		return false, nil, err
	}
	if happened, err = value[bool](fields, flag); err != nil {
		return false, nil, err
	}
	days, err = optionalInt(fields, "days", maxDays)
	return happened, days, err
}

func parseSpend(data json.RawMessage) (*TotalSpend, error) {
	fields, err := object(data, "total_spend", "min_tl", "max_tl")
	if err != nil {
		return nil, err
	}
	spend := &TotalSpend{}
	if spend.MinTL, err = optionalInt(fields, "min_tl", maxTL); err != nil {
		return nil, err
	}
	if spend.MaxTL, err = optionalInt(fields, "max_tl", maxTL); err != nil {
		return nil, err
	}
	if spend.MinTL == nil && spend.MaxTL == nil {
		return nil, errors.New("total_spend için min_tl veya max_tl gerekli; koşul yoksa total_spend null olmalı")
	}
	if spend.MinTL != nil && spend.MaxTL != nil && *spend.MinTL > *spend.MaxTL {
		return nil, errors.New("min_tl, max_tl değerinden büyük olamaz")
	}
	return spend, nil
}

// object alanların tam olarak keys olmasını ister. encoding/json eksik alanı null ile
// karıştırır ve büyük-küçük harfi yok sayar; "days" unutulursa "son 30 gün" sessizce
// "hiç" anlamına gelirdi.
func object(data json.RawMessage, name string, keys ...string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("%s geçerli bir JSON nesnesi olmalı", name)
	}
	for _, key := range keys {
		if _, ok := fields[key]; !ok {
			return nil, fmt.Errorf("%s içinde %s alanı eksik", name, key)
		}
	}
	for key := range fields {
		if !slices.Contains(keys, key) {
			return nil, fmt.Errorf("%s içinde bilinmeyen alan: %q", name, key)
		}
	}
	return fields, nil
}

func value[T any](fields map[string]json.RawMessage, key string) (T, error) {
	var v T
	if isNull(fields[key]) || json.Unmarshal(fields[key], &v) != nil {
		return v, fmt.Errorf("%s alanının tipi yanlış", key)
	}
	return v, nil
}

func optionalInt(fields map[string]json.RawMessage, key string, limit int) (*int, error) {
	if isNull(fields[key]) {
		return nil, nil
	}
	v, err := value[int](fields, key)
	if err != nil || v < 1 || v > limit {
		return nil, fmt.Errorf("%s null veya 1-%d arası tam sayı olmalı", key, limit)
	}
	return &v, nil
}

func checkText(name, text string) error {
	// PostgreSQL NUL içeren metni kaydedemez.
	if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > maxUnsupportedText || strings.ContainsRune(text, 0) {
		return fmt.Errorf("%s içindeki her metin 1-%d karakter olmalı ve NUL içermemeli", name, maxUnsupportedText)
	}
	return nil
}

func isNull(data json.RawMessage) bool { return string(data) == "null" }
