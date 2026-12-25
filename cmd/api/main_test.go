package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
)

func TestNewLLM(t *testing.T) {
	tests := []struct {
		name, key, model string
		mock             bool
		want             string
	}{
		{"key yok", "", "claude-x", true, "mock"},
		{"key yalnızca boşluk", " \r\n", "", true, "mock"},
		{"key var", "k", "", false, "claude-haiku-5-5"},
		{"model seçili", "k", " claude-x\n", false, "claude-x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, name := newLLM(tt.key, tt.model)
			if _, mock := client.(llm.Mock); mock != tt.mock || name != tt.want {
				t.Errorf("istemci = %T, model = %q", client, name)
			}
		})
	}
}

func TestOtherSitesCannotGenerate(t *testing.T) {
	tests := []struct {
		name, method, path string
		header             map[string]string
		status             int
	}{
		{"başka site", "POST", "/api/generate", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"localhost'ta başka port", "POST", "/api/generate", map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{"eski tarayıcı, başka site", "POST", "/api/generate", map[string]string{"Origin": "https://baska.example"}, 403},
		{"kendi sayfamız", "POST", "/api/generate", map[string]string{"Sec-Fetch-Site": "same-origin"}, 200},
		{"curl", "POST", "/api/generate", nil, 200},
		{"başka siteden health check", "GET", "/healthz", map[string]string{"Sec-Fetch-Site": "cross-site"}, 200},
		{"başka siteden düzenleme", "POST", "/api/campaigns/1/versions", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"düzenleme", "POST", "/api/campaigns/1/versions", nil, 200},
		{"başka siteden onay", "POST", "/api/campaigns/1/approve", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"onay", "POST", "/api/campaigns/1/approve", nil, 200},
		{"kampanya okuma", "GET", "/api/campaigns/1", nil, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			generated := false
			handler := routes(func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) { generated = true },
				func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {})
			req := httptest.NewRequest(tt.method, tt.path, nil)
			for name, value := range tt.header {
				req.Header.Set(name, value)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.status || generated != (tt.path == "/api/generate" && tt.status == 200) {
				t.Errorf("durum = %d, üretim başladı = %t", rec.Code, generated)
			}
		})
	}
}
