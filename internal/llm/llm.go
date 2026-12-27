// Package llm LLM çağrılarının arayüzünü, Claude istemcisini ve key gerektirmeyen mock'u tutar.
package llm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/message"
)

// Client bir LLM'dir. Her metot tek deneme yapar ve modelin ham JSON'unu döner;
// doğrulama ve yeniden deneme çağıranın işidir. Yarım kalan yanıt hatadır.
type Client interface {
	// Segment kitle kuralını segment.Parse'ın beklediği biçimde üretir.
	Segment(ctx context.Context, req Request) (string, error)
	// Content sms, email_subject ve email_body alanlı tek bir JSON nesnesi üretir.
	// Gelen her parça onChunk'a sırayla ve aynı goroutine'de verilir.
	Content(ctx context.Context, req Request, onChunk func(string)) (string, error)
}

// Request bir denemenin girdisidir.
type Request struct {
	Brief string

	// Yalnızca Content için: seçilen kitlenin okunur cümlesi.
	Audience string

	// Yalnızca Content için. İlk denemede de doludur, model sınırı baştan bilir.
	SMS          message.Limit
	EmailSubject message.Limit

	// Yalnızca önceki çıktı kurallara uymadıysa dolu.
	Previous string
	Problem  string
}

var (
	// ErrPermanent aynı isteğin yeniden denemede de başarısız olacağını söyler:
	// geçersiz key veya model adı, hatalı istek, bakiye veya harcama sınırı.
	ErrPermanent = errors.New("llm isteği kalıcı olarak reddedildi")
	// ErrRefused modelin bu brief için yazmayı reddettiğini söyler.
	ErrRefused = errors.New("model yanıt vermeyi reddetti")
)

// BusyError geçici yoğunluktur (429 veya 529).
type BusyError struct {
	RetryAfter time.Duration // bildirilmediyse 0
}

func (e *BusyError) Error() string { return fmt.Sprintf("llm yoğun, retry-after %s", e.RetryAfter) }

// UnknownBriefError mock'un brief'i tanımadığını söyler.
type UnknownBriefError struct{ Examples []Example }

func (e *UnknownBriefError) Error() string {
	return "Mock LLM bu brief'i tanımıyor, yalnızca hazır örnek brief'lerle çalışır."
}
