package main

import "testing"

func TestProviderURL(t *testing.T) {
	for raw, want := range map[string]string{
		"http://provider:8080": "http://provider:8080",
		"https://api.test/v1/": "https://api.test/v1",
		"":                     "",
		"provider:8080":        "",
		"http://":              "",
		"ftp://provider":       "",
		"http://a b":           "",
	} {
		if got, err := providerURL(raw); got != want || (err == nil) != (want != "") {
			t.Errorf("%q = %q, %v", raw, got, err)
		}
	}
}
