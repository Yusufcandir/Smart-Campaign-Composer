package segment

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const exampleBrief = `{
	"segment": {
		"cities": {"mode": "include", "names": ["İstanbul"]},
		"cart": {"added": true, "days": 30},
		"purchase": {"made": false, "days": 30},
		"total_spend": null
	},
	"unsupported": []
}`

// output tek koşulu değiştirilmiş geçerli bir çıktı üretir.
func output(field, value string) string {
	fields := map[string]string{"cities": "null", "cart": "null", "purchase": "null", "total_spend": "null"}
	fields[field] = value
	return `{"segment": {"cities": ` + fields["cities"] + `, "cart": ` + fields["cart"] +
		`, "purchase": ` + fields["purchase"] + `, "total_spend": ` + fields["total_spend"] + `}, "unsupported": []}`
}

func mustParse(t *testing.T, data string) *Rule {
	t.Helper()
	rule, err := Parse([]byte(data))
	if err != nil {
		t.Fatalf("Parse(%s) = %v", data, err)
	}
	return rule
}

func TestParseRejectsInvalidOutput(t *testing.T) {
	tests := []struct{ name, data, want string }{
		{"JSON değil", `İstanbul'daki kullanıcılar`, "JSON nesnesi"},
		{"null", `null`, "JSON nesnesi"},
		{"fazladan metin", exampleBrief + `x`, "JSON nesnesi"},
		{"segment null", `{"segment": null, "unsupported": []}`, "JSON nesnesi"},
		{"segment eksik", `{"unsupported": []}`, "segment alanı eksik"},
		{"unsupported eksik", `{"segment": {}}`, "unsupported alanı eksik"},
		{"unsupported null", strings.Replace(output("cart", "null"), "[]", "null", 1), "tipi yanlış"},
		{"unsupported boş metin", strings.Replace(output("cart", "null"), "[]", `[" "]`, 1), "1-200 karakter"},
		{"unsupported 11 koşul", strings.Replace(output("cart", "null"), "[]", `["a"`+strings.Repeat(`,"a"`, 10)+`]`, 1), "en fazla 10"},
		{"koşul eksik", `{"segment": {"cities": null, "cart": null, "purchase": null}, "unsupported": []}`, "total_spend alanı eksik"},
		{"fazladan where alanı", strings.Replace(exampleBrief, `"cart"`, `"where": "1=1", "cart"`, 1), `"where"`},
		{"büyük harfli alan", strings.Replace(exampleBrief, `"cart"`, `"Cart"`, 1), "cart alanı eksik"},

		{"days eksik", output("purchase", `{"made": false}`), "days alanı eksik"},
		{"days metin", output("cart", `{"added": true, "days": "30 OR 1=1"}`), "days null veya"},
		{"days ondalıklı", output("cart", `{"added": true, "days": 30.5}`), "days null veya"},
		{"days 0", output("cart", `{"added": true, "days": 0}`), "days null veya"},
		{"days 366", output("cart", `{"added": true, "days": 366}`), "days null veya"},
		{"added null", output("cart", `{"added": null, "days": 30}`), "added alanının tipi"},
		{"made metin", output("purchase", `{"made": "false", "days": 30}`), "made alanının tipi"},

		{"şehir listesi düz dizi", output("cities", `["İstanbul"]`), "JSON nesnesi"},
		{"bilinmeyen mode", output("cities", `{"mode": "only", "names": ["İstanbul"]}`), "include veya exclude"},
		{"mode eksik", output("cities", `{"names": ["İstanbul"]}`), "mode alanı eksik"},
		{"boş şehir listesi", output("cities", `{"mode": "include", "names": []}`), "1-81 şehir"},
		{"82 şehir", output("cities", `{"mode": "include", "names": ["Van"`+strings.Repeat(`,"Van"`, 81)+`]}`), "1-81 şehir"},
		{"null şehir", output("cities", `{"mode": "include", "names": [null]}`), "1-200 karakter"},

		{"sınırsız harcama", output("total_spend", `{"min_tl": null, "max_tl": null}`), "min_tl veya max_tl"},
		{"ters harcama", output("total_spend", `{"min_tl": 500, "max_tl": 499}`), "büyük olamaz"},
		{"harcama 0", output("total_spend", `{"min_tl": 0, "max_tl": null}`), "min_tl null veya"},
		{"harcama çok büyük", output("total_spend", `{"min_tl": null, "max_tl": 1000001}`), "max_tl null veya"},
	}
	for _, tt := range tests {
		rule, err := Parse([]byte(tt.data))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: hata = %v, beklenen %q", tt.name, err, tt.want)
		}
		if rule != nil {
			t.Errorf("%s: hatayla birlikte kural döndü: %+v", tt.name, rule)
		}
	}
}

func TestParseAcceptsLimits(t *testing.T) {
	for _, data := range []string{
		exampleBrief,
		output("cart", `{"added": false, "days": 1}`),
		output("purchase", `{"made": true, "days": 365}`),
		output("total_spend", `{"min_tl": 1, "max_tl": 1000000}`),
		output("total_spend", `{"min_tl": 500, "max_tl": 500}`),
	} {
		mustParse(t, data)
	}
}

// Kural campaign_versions.segment içinde saklanacak; okununca aynı kalmalı.
func TestRuleSurvivesStorage(t *testing.T) {
	rule := mustParse(t, exampleBrief)
	stored, err := json.Marshal(rule)
	if err != nil {
		t.Fatal(err)
	}
	again := mustParse(t, `{"segment": `+string(stored)+`, "unsupported": []}`)
	if !reflect.DeepEqual(rule, again) {
		t.Errorf("saklanan kural değişti: %s", stored)
	}
}

func TestCityNames(t *testing.T) {
	// Anahtar sayısı eksikse iki ad birbirine karışmıştır.
	if len(provinces) != 81 || len(provinceByKey) != 81+len(shortNames) {
		t.Fatalf("il = %d, farklı anahtar = %d; beklenen 81 ve %d", len(provinces), len(provinceByKey), 81+len(shortNames))
	}
	rule := mustParse(t, output("cities",
		`{"mode": "include", "names": ["istanbul", "Istanbul", "İSTANBUL", " ISTANBUL ", "sanliurfa", "IĞDIR"]}`))
	if want := []string{"İstanbul", "Şanlıurfa", "Iğdır"}; !reflect.DeepEqual(rule.Cities.Names, want) {
		t.Errorf("şehirler = %v, beklenen %v", rule.Cities.Names, want)
	}
}

func TestShortCityNames(t *testing.T) {
	rule := mustParse(t, output("cities", `{"mode": "include", "names": ["Afyon", "urfa", "Antep", "MARAŞ", "Gaziantep"]}`))
	want := []string{"Afyonkarahisar", "Şanlıurfa", "Gaziantep", "Kahramanmaraş"}
	if !reflect.DeepEqual(rule.Cities.Names, want) {
		t.Errorf("şehirler = %v, beklenen %v", rule.Cities.Names, want)
	}
}

// Kuralla birlikte dönseydi, hatayı kontrol etmeyen kod mesajı herkese gönderebilirdi.
func TestUnsupportedConditionReturnsNoRule(t *testing.T) {
	for _, mode := range []string{"include", "exclude"} {
		rule, err := Parse([]byte(strings.Replace(
			output("cities", `{"mode": "`+mode+`", "names": ["İstanbul", "Kadıköy", "İstanbul'; DROP TABLE users; --"]}`),
			"[]", `["iPhone kullananlar"]`, 1)))
		want := []string{"iPhone kullananlar", "Kadıköy (il listesinde yok)", "İstanbul'; DROP TABLE users; -- (il listesinde yok)"}
		var unsupported *UnsupportedError
		if !errors.As(err, &unsupported) || !reflect.DeepEqual(unsupported.Conditions, want) {
			t.Errorf("%s: hata = %v, beklenen koşullar %q", mode, err, want)
		}
		if rule != nil {
			t.Errorf("%s: hatayla birlikte kural döndü: %+v", mode, rule)
		}

		rule, err = Parse([]byte(output("cities", `{"mode": "`+mode+`", "names": ["Kadıköy"]}`)))
		if rule != nil || !errors.As(err, &unsupported) {
			t.Errorf("%s, yalnızca Kadıköy: kural = %+v, hata = %v", mode, rule, err)
		}
	}
}

func TestUnsupportedMessage(t *testing.T) {
	got := (&UnsupportedError{[]string{"Ege bölgesi", "iPhone kullananlar"}}).Error()
	for _, want := range []string{"Bu istekler desteklenmiyor: Ege bölgesi; iPhone kullananlar", "Bölge yerine şehirleri tek tek yazabilirsiniz"} {
		if !strings.Contains(got, want) {
			t.Errorf("mesajda %q yok: %s", want, got)
		}
	}
}

func TestDescribe(t *testing.T) {
	tests := []struct{ data, want string }{
		{exampleBrief, "Şehri İstanbul olan, son 30 günde sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar"},
		{output("cities", "null"), "Bütün kullanıcılar"},
		{output("cities", `{"mode": "include", "names": ["Ankara", "İzmir", "Van"]}`), "Şehri Ankara, İzmir veya Van olan kullanıcılar"},
		{output("cities", `{"mode": "exclude", "names": ["İstanbul"]}`), "Şehri İstanbul olmayan kullanıcılar"},
		{output("cities", `{"mode": "exclude", "names": ["İstanbul", "Ankara"]}`), "Şehri İstanbul ve Ankara dışında olan kullanıcılar"},
		{output("cart", `{"added": false, "days": 7}`), "Son 7 günde sepetine ürün eklemeyen kullanıcılar"},
		{output("cart", `{"added": true, "days": null}`), "Bugüne kadar sepetine ürün eklemiş olan kullanıcılar"},
		{output("cart", `{"added": false, "days": null}`), "Sepetine hiç ürün eklememiş olan kullanıcılar"},
		{output("purchase", `{"made": true, "days": 90}`), "Son 90 günde alışveriş yapan kullanıcılar"},
		{output("purchase", `{"made": true, "days": null}`), "Bugüne kadar alışveriş yapmış olan kullanıcılar"},
		{output("purchase", `{"made": false, "days": null}`), "Hiç alışveriş yapmamış olan kullanıcılar"},
		{output("total_spend", `{"min_tl": null, "max_tl": 500}`), "En az bir alışverişi olup toplam harcaması en fazla 500 TL olan kullanıcılar"},
		{output("total_spend", `{"min_tl": 1000, "max_tl": null}`), "En az bir alışverişi olup toplam harcaması en az 1.000 TL olan kullanıcılar"},
		{output("total_spend", `{"min_tl": 1000, "max_tl": 1000000}`), "En az bir alışverişi olup toplam harcaması 1.000 TL ile 1.000.000 TL arasında olan kullanıcılar"},
	}
	for _, tt := range tests {
		if got := mustParse(t, tt.data).Describe(); got != tt.want {
			t.Errorf("cümle = %q\nbeklenen %q", got, tt.want)
		}
	}
}
