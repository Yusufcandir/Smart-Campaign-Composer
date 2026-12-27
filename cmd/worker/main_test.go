package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsAddress(t *testing.T) {
	rec := httptest.NewRecorder()
	addresses(nil).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	if rec.Code != 200 || strings.Count(body, "\ncampaign_send_attempts_total{") != 12 {
		t.Errorf("durum %d:\n%s", rec.Code, body)
	}
}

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
