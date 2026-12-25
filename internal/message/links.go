package message

import (
	"regexp"
	"slices"
	"strings"
)

// Telefonlar "https://" olmadan yazılan adresleri de tıklanabilir yapar. Her noktalı kelime
// adres sayılmasın diye yalnızca yaygın uzantılar aranır.
var linkPattern = regexp.MustCompile(`(?i)((?:[a-z][a-z0-9+.-]*://|www\.)[^\s'"’<>)]+|` +
	`(?:[\p{L}\p{N}-]+\.)+(?:com|net|org|info|biz|tr|io|co|app|shop|store|online|site|xyz|link|click|me|ly|gl|to|cc)` +
	`(?:[/?#:][^\s'"’<>)]*)?)(?:[^\p{L}\p{N}]|$)`)

// Links metindeki bağlantıları karşılaştırılabilir biçimde döner. Yalnızca alan adında
// büyük-küçük harf fark etmez; bit.ly/Ab ile bit.ly/ab farklı yerlere gidebilir.
func Links(text string) []string {
	var found []string
	for _, match := range linkPattern.FindAllStringSubmatch(text, -1) {
		link := strings.TrimRight(match[1], ".,;:!?/")
		host := 0
		if i := strings.IndexAny(link, ":/?#"); i >= 0 && strings.HasPrefix(link[i:], "://") {
			host = i + len("://")
		}
		end := len(link)
		if i := strings.IndexAny(link[host:], "/?#"); i >= 0 {
			end = host + i
		}
		link = strings.ToLower(link[:end]) + link[end:]
		link = strings.TrimPrefix(link, "https://")
		link = strings.TrimPrefix(strings.TrimPrefix(link, "http://"), "www.")
		if !slices.Contains(found, link) {
			found = append(found, link)
		}
	}
	return found
}
