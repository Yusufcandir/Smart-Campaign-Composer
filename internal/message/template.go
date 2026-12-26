// Package message şablonu doğrular, ismi yerleştirir ve kanal sınırlarını hesaplar.
package message

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

const (
	variable     = "{{first_name}}"
	fallbackName = "Değerli Müşterimiz"
	maxName      = 50
)

// Field mesajın pazarlamacının düzenleyebildiği bir alanıdır.
type Field struct {
	name       string
	limit      int // UTF-16 birimi
	singleLine bool
}

var (
	SMS          = Field{name: "SMS metni", limit: 160}
	EmailSubject = Field{name: "Email konusu", limit: 80, singleLine: true}
	EmailBody    = Field{name: "Email gövdesi", limit: 10_000}
)

var anyVariable = regexp.MustCompile(`\{\{[^{}]*\}\}`)

// Validate şablonun gönderilebilir olduğunu denetler. Uzunluk isme bağlı olduğu için
// burada değil Preview içinde hesaplanır.
func (f Field) Validate(template string) error {
	if blank(template) {
		return fmt.Errorf("%s boş olamaz", f.name)
	}
	if f.singleLine && strings.ContainsFunc(template, breaksLine) {
		return fmt.Errorf("%s satır sonu veya kontrol karakteri içeremez", f.name)
	}
	if strings.ContainsFunc(template, forbiddenControl) {
		return fmt.Errorf("%s satır sonu ve sekme dışında kontrol karakteri içeremez", f.name)
	}
	rest := strings.ReplaceAll(template, variable, " ")
	if unknown := anyVariable.FindAllString(rest, -1); unknown != nil {
		return fmt.Errorf("%s içinde bilinmeyen alan: %s. Kullanılabilen tek alan %s",
			f.name, strings.Join(unknown, ", "), variable)
	}
	if strings.ContainsAny(rest, "{}") {
		return fmt.Errorf("%s yalnızca %s alanında süslü parantez içerebilir", f.name, variable)
	}
	for _, after := range strings.Split(template, variable)[1:] {
		for _, r := range after { // yalnızca ilk karakter
			if strings.ContainsRune("'’‘`´", r) || unicode.IsLetter(r) || unicode.IsDigit(r) {
				return errors.New(f.name + " içinde " + variable +
					" alanına ek getirilemez; doğru ek isme göre değişir")
			}
			break
		}
	}
	return nil
}

// Render ismi yerleştirir. Hem önizleme hem gönderim bu fonksiyonu kullanır.
func Render(template, firstName string) string {
	name, _ := displayName(firstName)
	return strings.ReplaceAll(template, variable, name)
}

// displayName fazla boşlukları siler. İsim boşsa veya maxName'i aşıyorsa yedek hitabı verir.
func displayName(firstName string) (name string, fallback bool) {
	name = strings.Join(strings.FieldsFunc(firstName, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if blank(name) || Length(name) > maxName {
		return fallbackName, true
	}
	return name, false
}

// HasName ismin mesajda kullanılabileceğini söyler; kullanılamazsa yedek hitap yazılır.
func HasName(firstName string) bool {
	_, fallback := displayName(firstName)
	return !fallback
}

// blank görünen hiçbir karakter olmadığını söyler. Sıfır genişlikli boşluk da görünmez.
func blank(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) })
}

func breaksLine(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }

// forbiddenControl hiçbir alanda olamaz. PostgreSQL NUL içeren metni zaten kaydetmez.
func forbiddenControl(r rune) bool { return unicode.IsControl(r) && !strings.ContainsRune("\n\r\t", r) }
