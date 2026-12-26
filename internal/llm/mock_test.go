package llm

import (
	"context"
	"errors"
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
