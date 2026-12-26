package llm

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

// MockName ekranda ve logda gösterilen model adıdır.
const MockName = "mock"

// Mock hazır brief'lere hazır yanıt verir. Tanımadığı brief'te varsayılan bir kitle
// seçmez; yazılanla ilgisi olmayan kişilere kampanya hazırlanmış olurdu.
type Mock struct {
	Delay time.Duration // stream parçaları arasındaki bekleme
}

type content struct {
	SMS          string `json:"sms"`
	EmailSubject string `json:"email_subject"`
	EmailBody    string `json:"email_body"`
}

type example struct {
	brief   string
	segment string
	content content
	first   *content // doluysa ilk denemede bu geçersiz içerik döner
}

var examples = []example{
	{
		brief: "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara " +
			"%30 indirim hatırlatması gönder. Samimi ama kısa olsun.",
		segment: `{"segment": {"cities": {"mode": "include", "names": ["İstanbul"]},
			"cart": {"added": true, "days": 30}, "purchase": {"made": false, "days": 30},
			"total_spend": null}, "unsupported": []}`,
		content: content{
			SMS:          "Merhaba {{first_name}}, sepetindeki ürünler seni bekliyor! Sana özel %30 indirimi kaçırma.",
			EmailSubject: "Sepetindeki ürünlerde %30 indirim",
			EmailBody: "Merhaba {{first_name}},\n\nSepetine eklediğin ürünler hâlâ seni bekliyor. " +
				"Alışverişini tamamlaman için sana özel %30 indirim hazırladık.\n\nGörüşmek üzere!",
		},
	},
	{
		brief: "Ankara ve İzmir'de toplam harcaması en az 2.000 TL olan kullanıcılara teşekkür mesajı gönder.",
		segment: `{"segment": {"cities": {"mode": "include", "names": ["Ankara", "İzmir"]},
			"cart": null, "purchase": null, "total_spend": {"min_tl": 2000, "max_tl": null}},
			"unsupported": []}`,
		content: content{
			SMS:          "Merhaba {{first_name}}, bizi tercih ettiğin için teşekkür ederiz. İyi ki varsın!",
			EmailSubject: "Teşekkür ederiz",
			EmailBody: "Merhaba {{first_name}},\n\nBugüne kadar bizi tercih ettiğin için teşekkür ederiz. " +
				"Seni aramızda görmek çok güzel.\n\nSevgiler",
		},
	},
	{
		brief: "Bütün kullanıcılara yeni sezon ürünlerimizi duyur.",
		segment: `{"segment": {"cities": null, "cart": null, "purchase": null, "total_spend": null},
			"unsupported": []}`,
		content: content{
			SMS:          "Merhaba {{first_name}}, yeni sezon ürünlerimiz geldi! Keşfetmek için seni bekliyoruz.",
			EmailSubject: "Yeni sezon ürünlerimiz geldi",
			EmailBody: "Merhaba {{first_name}},\n\nYeni sezon ürünlerimiz geldi. " +
				"Sana uygun olanları keşfetmen için seni bekliyoruz.\n\nSevgiler",
		},
	},
	{
		brief: "Ege bölgesindeki kullanıcılara yeni sezon ürünlerimizi duyur.",
		segment: `{"segment": {"cities": null, "cart": null, "purchase": null, "total_spend": null},
			"unsupported": [{"kind": "audience", "text": "Ege bölgesi"}]}`,
	},
	{
		// Yeniden denemeyi key olmadan görebilmek için: ilk metin uydurma bir oran içerir.
		brief: "Son 60 günde alışveriş yapmayan kullanıcıları %20 indirimle geri çağır.",
		segment: `{"segment": {"cities": null, "cart": null, "purchase": {"made": false, "days": 60},
			"total_spend": null}, "unsupported": []}`,
		first: &content{
			SMS:          "Merhaba {{first_name}}, seni özledik! Geri dön, %50 indirim senin olsun.",
			EmailSubject: "Seni özledik: %50 indirim",
			EmailBody:    "Merhaba {{first_name}},\n\nBir süredir görüşemedik. Dönüşüne özel %50 indirim hazırladık.",
		},
		content: content{
			SMS:          "Merhaba {{first_name}}, seni özledik! Geri dön, %20 indirim senin olsun.",
			EmailSubject: "Seni özledik: %20 indirim",
			EmailBody:    "Merhaba {{first_name}},\n\nBir süredir görüşemedik. Dönüşüne özel %20 indirim hazırladık.",
		},
	},
}

// Example mock'un tanıdığı bir brief'tir.
type Example struct {
	Brief       string `json:"brief"`
	Unsupported bool   `json:"unsupported"` // desteklenmeyen istek içerir, bilerek hata verir
}

// Examples mock'un tanıdığı brief'lerdir. Unsupported elle yazılmaz, hazır kitle cevabı
// üretimdeki gibi okunarak bulunur.
func Examples() []Example {
	list := make([]Example, len(examples))
	for i, e := range examples {
		_, _, err := segment.Parse([]byte(e.segment))
		var unsupported *segment.UnsupportedError
		list[i] = Example{e.brief, errors.As(err, &unsupported)}
	}
	return list
}

func find(brief string) (*example, error) {
	i := slices.IndexFunc(examples, func(e example) bool { return normalize(e.brief) == normalize(brief) })
	if i < 0 {
		return nil, &UnknownBriefError{Examples()}
	}
	return &examples[i], nil
}

func (m Mock) Segment(ctx context.Context, req Request) (string, error) {
	e, err := find(req.Brief)
	if err != nil {
		return "", err
	}
	return e.segment, ctx.Err()
}

func (m Mock) Content(ctx context.Context, req Request, onChunk func(string)) (string, error) {
	e, err := find(req.Brief)
	if err != nil {
		return "", err
	}
	answer := e.content
	if e.first != nil && req.Problem == "" {
		answer = *e.first
	}
	data, err := json.Marshal(answer)
	if err != nil {
		return "", err
	}
	for chunk := range slices.Chunk([]rune(string(data)), 8) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(m.Delay):
		}
		onChunk(string(chunk))
	}
	return string(data), nil
}

// normalize büyük-küçük harf ve boşluk farkını siler.
func normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLowerSpecial(unicode.TurkishCase, s)), " ")
}
