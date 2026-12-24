package generate

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// draft parça parça gelen JSON nesnesinin metin alanlarını ayıklar. Parçalar bir harfin
// veya kaçış dizisinin ortasından bölünebilir. Sonuç yalnızca taslaktır; JSON'un geçerli
// olup olmadığına stream bitince parseContent karar verir.
type draft struct {
	emit func(field, text string)

	depth    int
	value    bool // iki noktadan sonrası
	inString bool
	key      string // son okunan alan adı
	pending  []byte // henüz tamamlanmamış karakter
	text     strings.Builder
}

func (d *draft) write(chunk string) {
	for i := range len(chunk) {
		if d.inString {
			d.stringByte(chunk[i])
			continue
		}
		switch chunk[i] {
		case '"':
			d.inString = true
			if !d.value {
				d.key = ""
			}
		case '{', '[':
			d.depth++
		case '}', ']':
			d.depth--
		case ':':
			d.value = true
		case ',':
			d.value = false
		}
	}
	d.flush()
}

func (d *draft) stringByte(b byte) {
	if len(d.pending) == 0 && b == '"' {
		d.inString = false
		d.flush()
		return
	}
	// Emoji iki \u dizisi olarak gelir. İkincisi gelmediyse ilki tek başına bozuktur.
	if n := len(d.pending); n == 6 && b != '\\' || n == 7 && b != 'u' {
		rest := string(d.pending[6:]) + string(b)
		d.pending = nil
		d.add("\uFFFD")
		for i := range len(rest) {
			d.stringByte(rest[i])
		}
		return
	}
	d.pending = append(d.pending, b)
	if !complete(d.pending) {
		return
	}
	s := string(d.pending)
	if s[0] != '\\' || json.Unmarshal([]byte(`"`+s+`"`), &s) == nil {
		d.add(s)
	}
	d.pending = d.pending[:0]
}

// complete baytların çözülebilir bir karakter olduğunu söyler.
func complete(b []byte) bool {
	if b[0] != '\\' {
		return utf8.FullRune(b)
	}
	if len(b) < 2 || b[1] != 'u' {
		return len(b) == 2
	}
	if len(b) != 6 {
		return len(b) == 12
	}
	var r rune
	for _, c := range b[2:] {
		r = r<<4 | rune(strings.IndexByte("0123456789abcdef", c|0x20))
	}
	return !(utf16.IsSurrogate(r) && r < 0xDC00) // ilk yarıysa ikincisi beklenir
}

func (d *draft) add(s string) {
	if d.value {
		d.text.WriteString(s)
	} else {
		d.key += s
	}
}

func (d *draft) flush() {
	if d.text.Len() > 0 && d.depth == 1 && slices.Contains(contentFields, d.key) {
		d.emit(d.key, d.text.String())
	}
	d.text.Reset()
}
