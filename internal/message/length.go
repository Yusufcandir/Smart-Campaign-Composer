package message

import (
	"strings"
	"unicode/utf16"
)

// GSM 03.38 alfabesi. Uzantı karakterleri 2 yer kaplar.
const (
	gsmBasic = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?" +
		"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	gsmExtension = `€[]{}\~^|`
)

// Length metni UTF-16 birimiyle sayar: Türkçe harfler 1, çoğu emoji 2.
func Length(text string) int {
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
}

// Parts SMS'in kaç parça olarak gideceğini tahmin eder. GSM alfabesinde olmayan tek bir
// karakter bütün mesajı UCS-2 yapar.
func Parts(text string) int {
	single, multi, size := 160, 153, func(r rune) int {
		if strings.ContainsRune(gsmExtension, r) {
			return 2
		}
		return 1
	}
	if strings.ContainsFunc(text, func(r rune) bool { return !strings.ContainsRune(gsmBasic+gsmExtension, r) }) {
		single, multi, size = 70, 67, utf16.RuneLen
	}

	total, parts, used := 0, 1, 0
	for _, r := range text {
		n := size(r)
		total += n
		if used+n > multi { // karakter iki parçaya bölünmez
			parts, used = parts+1, 0
		}
		used += n
	}
	if total <= single {
		return 1
	}
	return parts
}
