package generate

import (
	"encoding/json"
	"testing"
)

// feed parçaları sırayla verir ve alan başına biriken metni döner.
func feed(chunks ...string) map[string]string {
	got := map[string]string{}
	d := draft{emit: func(field, text string) { got[field] += text }}
	for _, chunk := range chunks {
		d.write(chunk)
	}
	return got
}

// Metin her olası bayttan bölünür: Türkçe harf, \u kaçışı, emoji ve \n ortadan kesilir.
func TestDraftSurvivesEverySplit(t *testing.T) {
	const output = `{ "sms": "Şığ \u015f\u011F \"tırnak\" \\ \/ 😀 \ud83d\ude00 {,:}[]",` +
		`"email_subject":"","email_body":"Merhaba,\n\tçok\u0026güzel" }`
	var want map[string]string
	if err := json.Unmarshal([]byte(output), &want); err != nil {
		t.Fatal(err)
	}
	check := func(split string, got map[string]string) {
		for _, field := range contentFields {
			if got[field] != want[field] {
				t.Fatalf("%s: %s = %q, beklenen %q", split, field, got[field], want[field])
			}
		}
	}
	for i := range len(output) {
		check("ikiye bölünmüş", feed(output[:i], output[i:]))
		for j := i; j < len(output); j++ {
			check("üçe bölünmüş", feed(output[:i], output[i:j], output[j:]))
		}
	}
	var bytes []string
	for i := range len(output) {
		bytes = append(bytes, output[i:i+1])
	}
	check("bayt bayt", feed(bytes...))
}

func TestDraftSendsTextBeforeStreamEnds(t *testing.T) {
	if got := feed(`{"sms": "Merhaba \u01`); got["sms"] != "Merhaba " {
		t.Errorf("sms = %q", got["sms"])
	}
}

func TestDraftIgnoresOtherFields(t *testing.T) {
	got := feed(`{"not": "a", "x": {"sms": "b"}, "y": ["sms", "c"], "sms": "d"}`)
	if len(got) != 1 || got["sms"] != "d" {
		t.Errorf("alanlar = %q", got)
	}
}

// Bozuk çıktı parseContent'te reddedilir; ayıklayıcının yalnızca çökmemesi gerekir.
func TestDraftSurvivesBrokenOutput(t *testing.T) {
	for output, want := range map[string]string{
		`{"sms": "a\ud83db"}`:      "a\uFFFDb",
		`{"sms": "a\ud83d\nb"}`:    "a\uFFFD\nb",
		`{"sms": "a\ud83d"}`:       "a\uFFFD",
		`{"sms": "a\ud83d\u0062"}`: "a\uFFFDb",
		`{"sms": "a\xb"}`:          "ab",
		`]]}{"sms": "a"}`:          "",
	} {
		if got := feed(output); got["sms"] != want {
			t.Errorf("%s: sms = %q, beklenen %q", output, got["sms"], want)
		}
	}
}
