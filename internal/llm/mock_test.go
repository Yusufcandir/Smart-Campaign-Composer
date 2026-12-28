package llm

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMockRejectsUnknownBriefWithExamples(t *testing.T) {
	mock := Mock{}
	for _, brief := range []string{"Kadıköy'deki kullanıcılara duyur.", Examples()[0].Brief + " Ayrıca Ankara."} {
		output, err := mock.Segment(context.Background(), Request{Brief: brief})
		var unknown *UnknownBriefError
		if !errors.As(err, &unknown) || output != "" {
			t.Fatalf("çıktı = %q, hata = %v; tanınmayan brief kitle üretmemeli", output, err)
		}
		if !slices.Equal(unknown.Examples, Examples()) || len(unknown.Examples) != 5 {
			t.Errorf("örnekler = %v", unknown.Examples)
		}
	}
}

// Yalnızca Ege brief'i desteklenmeyen bir istek içerir.
func TestExamplesMarkUnsupported(t *testing.T) {
	for _, e := range Examples() {
		if want := strings.HasPrefix(e.Brief, "Ege bölgesi"); e.Unsupported != want {
			t.Errorf("%s: unsupported = %v", e.Brief, e.Unsupported)
		}
	}
}

// informal "sen" hitabının zamirlerini ve "-sin", "-ğin" eklerini bulur. "sepetini" gibi "siz"
// hitabından tek başına ayrılamayan ekleri bulmaz.
var informal = regexp.MustCompile(`(^|[^\p{L}])(sen|seni|sana|senin|sende|senden|seninle|\p{L}+[sğ][ıiuü]n)($|[^\p{L}])`)

// Key olmadan deneyen kişi, prompt'un yasakladığı sözleri hazır metinlerde de görmemelidir.
func TestMockTextsFollowPrompt(t *testing.T) {
	for _, e := range examples {
		if e.content == (content{}) { // kitle adımında durur, metni yoktur
			continue
		}
		brief := normalize(e.brief)
		friendly := strings.Contains(brief, "samimi") || strings.Contains(brief, "esprili")
		texts := []content{e.content}
		if e.first != nil {
			texts = append(texts, *e.first)
			// İlk denemenin tek kusuru oranıdır.
			if fixed := strings.NewReplacer("%50", "%20"); fixed.Replace(e.first.SMS) != e.content.SMS ||
				fixed.Replace(e.first.EmailSubject) != e.content.EmailSubject || fixed.Replace(e.first.EmailBody) != e.content.EmailBody {
				t.Errorf("ilk deneme yalnızca oranda ayrılmalı: %+v", *e.first)
			}
		}
		for _, c := range texts {
			all := normalize(c.SMS + " " + c.EmailSubject + " " + c.EmailBody)
			for _, banned := range []string{"kaçırma", "bekliyor"} { // "bekliyoruz" da yakalanır
				if strings.Contains(all, banned) {
					t.Errorf("%q geçiyor: %s", banned, all)
				}
			}
			if found := informal.FindString(all); (found != "") != friendly {
				t.Errorf("samimi = %v, bulunan \"sen\" hitabı = %q: %s", friendly, found, all)
			}
		}
	}
}

func TestMockIgnoresCaseAndSpaces(t *testing.T) {
	brief := "  SON 30 GÜNDE sepetine  ürün ekleyip\nalışveriş yapmayan İSTANBUL'daki kullanıcılara " +
		"%30 indirim hatırlatması gönder. Samimi ama kısa olsun. "
	if _, err := (Mock{}).Segment(context.Background(), Request{Brief: brief}); err != nil {
		t.Error(err)
	}
}

func TestMockStreamsWholeOutputInPieces(t *testing.T) {
	var chunks []string
	output, err := Mock{}.Content(context.Background(), Request{Brief: Examples()[0].Brief},
		func(chunk string) { chunks = append(chunks, chunk) })
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) < 10 || strings.Join(chunks, "") != output {
		t.Errorf("%d parça, birleşimi çıktıyla aynı: %v", len(chunks), strings.Join(chunks, "") == output)
	}
}

func TestMockStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	chunks := 0
	_, err := Mock{Delay: time.Millisecond}.Content(ctx, Request{Brief: Examples()[0].Brief},
		func(string) { chunks++; cancel() })
	if !errors.Is(err, context.Canceled) || chunks > 2 {
		t.Errorf("hata = %v, parça = %d", err, chunks)
	}
}
