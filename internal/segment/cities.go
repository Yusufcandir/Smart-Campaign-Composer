package segment

import "strings"

var provinces = []string{
	"Adana", "Adıyaman", "Afyonkarahisar", "Ağrı", "Amasya", "Ankara", "Antalya", "Artvin", "Aydın",
	"Balıkesir", "Bilecik", "Bingöl", "Bitlis", "Bolu", "Burdur", "Bursa", "Çanakkale", "Çankırı",
	"Çorum", "Denizli", "Diyarbakır", "Edirne", "Elazığ", "Erzincan", "Erzurum", "Eskişehir",
	"Gaziantep", "Giresun", "Gümüşhane", "Hakkari", "Hatay", "Isparta", "Mersin", "İstanbul", "İzmir",
	"Kars", "Kastamonu", "Kayseri", "Kırklareli", "Kırşehir", "Kocaeli", "Konya", "Kütahya", "Malatya",
	"Manisa", "Kahramanmaraş", "Mardin", "Muğla", "Muş", "Nevşehir", "Niğde", "Ordu", "Rize", "Sakarya",
	"Samsun", "Siirt", "Sinop", "Sivas", "Tekirdağ", "Tokat", "Trabzon", "Tunceli", "Şanlıurfa", "Uşak",
	"Van", "Yozgat", "Zonguldak", "Aksaray", "Bayburt", "Karaman", "Kırıkkale", "Batman", "Şırnak",
	"Bartın", "Ardahan", "Iğdır", "Yalova", "Karabük", "Kilis", "Osmaniye", "Düzce",
}

// shortNames yaygın kısa adlardır.
var shortNames = map[string]string{
	"Afyon": "Afyonkarahisar",
	"Antep": "Gaziantep",
	"Maraş": "Kahramanmaraş",
	"Urfa":  "Şanlıurfa",
}

var provinceByKey = func() map[string]string {
	keys := map[string]string{}
	for _, name := range provinces {
		keys[cityKey(name)] = name
	}
	for short, name := range shortNames {
		keys[cityKey(short)] = name
	}
	return keys
}()

func findProvince(name string) (string, bool) {
	province, ok := provinceByKey[cityKey(name)]
	return province, ok
}

// I ve İ küçültmeden önce çevrilir; strings.ToLower Türkçe kurallarını bilmez.
var toASCII = strings.NewReplacer(
	"İ", "i", "I", "i", "ı", "i",
	"Ş", "s", "ş", "s", "Ğ", "g", "ğ", "g", "Ü", "u", "ü", "u",
	"Ö", "o", "ö", "o", "Ç", "c", "ç", "c", "Â", "a", "â", "a",
)

// cityKey yazım farklarını yok sayar: "ISTANBUL", "istanbul" ve "İstanbul" aynıdır.
func cityKey(name string) string {
	return strings.ToLower(toASCII.Replace(strings.TrimSpace(name)))
}
