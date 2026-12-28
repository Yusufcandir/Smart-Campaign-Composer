// Package eval gerçek Claude'un brief'leri ne kadar doğru anladığını ölçer. Uygulamanın kendi
// üretim kodunu çalıştırır, sonucu elle yazılmış beklentiyle karşılaştırır.
package eval

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

//go:embed briefs.json
var briefsJSON []byte

// Brief bir istek ve elle yazılmış beklenen sonucudur: ya Rule ya Stop doludur.
type Brief struct {
	ID    string        `json:"id"`
	Brief string        `json:"brief"`
	Rule  *segment.Rule `json:"rule"` // yazılmayan koşul yoktur, {} bütün kullanıcılardır
	Stop  []string      `json:"stop"` // üretim durmalı; desteklenmeyen isteklerin türleri
	// WarningOK metinle ilgisiz bir istek içerdiği için uyarının gereksiz sayılmadığını söyler.
	WarningOK bool `json:"warning_ok"`
	OfferTL   int  `json:"offer_tl"` // teklifin tutarı, metinlerde geçmelidir; yoksa 0
}

// limitsSpend uygulamanın bu brief'te kitle tutarını metinde aradığını söyler. Tutar teklifin de
// koşuluysa aranmaz.
func (b Brief) limitsSpend() bool {
	return b.Rule != nil && b.Rule.SpendIn(b.Brief, b.Rule.Describe()) != nil
}

// aimsAtCart beklenen kitlenin sepetine ürün ekleyenler olduğunu söyler; metin sepetten söz etmelidir.
func (b Brief) aimsAtCart() bool { return b.Rule != nil && b.Rule.Cart != nil && b.Rule.Cart.Added }

// Briefs listeyi okur. Bozuk bir beklenti ücretli çağrılardan önce hata verir.
func Briefs() ([]Brief, error) {
	dec := json.NewDecoder(bytes.NewReader(briefsJSON))
	dec.DisallowUnknownFields()
	var briefs []Brief
	if err := dec.Decode(&briefs); err != nil {
		return nil, fmt.Errorf("briefs.json: %w", err)
	}
	seen := map[string]bool{}
	for _, b := range briefs {
		if b.ID == "" || b.Brief == "" || seen[b.ID] || (b.Rule == nil) == (len(b.Stop) == 0) {
			return nil, fmt.Errorf("briefs.json: %q eksik, tekrar ediyor veya hem rule hem stop içeriyor", b.ID)
		}
		seen[b.ID] = true
		if b.OfferTL != 0 && (b.Rule == nil || !slices.Contains(message.Amounts(b.Brief), float64(b.OfferTL))) {
			return nil, fmt.Errorf("briefs.json: %s: offer_tl brief'te geçmiyor veya rule yok", b.ID)
		}
		if b.Rule != nil {
			// Uygulamanın kabul etmeyeceği bir kural beklenemez.
			output, _ := json.Marshal(map[string]any{"segment": b.Rule, "unsupported": []string{}})
			if _, _, err := segment.Parse(output); err != nil {
				return nil, fmt.Errorf("briefs.json: %s: %w", b.ID, err)
			}
		}
		for _, kind := range b.Stop {
			if kind != "audience" && kind != "send_time" {
				return nil, fmt.Errorf("briefs.json: %s: bilinmeyen tür %q", b.ID, kind)
			}
		}
	}
	return briefs, nil
}

// pick virgülle ayrılmış id'leri seçer; boşsa hepsi.
func pick(briefs []Brief, ids string) ([]Brief, error) {
	if strings.TrimSpace(ids) == "" {
		return briefs, nil
	}
	var picked []Brief
	for id := range strings.SplitSeq(ids, ",") {
		i := slices.IndexFunc(briefs, func(b Brief) bool { return b.ID == strings.TrimSpace(id) })
		if i < 0 {
			return nil, fmt.Errorf("EVAL_BRIEFS: %q adında brief yok", strings.TrimSpace(id))
		}
		picked = append(picked, briefs[i])
	}
	return picked, nil
}

func (b Brief) expected() string {
	if b.Rule != nil {
		return b.Rule.Describe()
	}
	return "Durmalı: " + strings.Join(b.Stop, ", ")
}
