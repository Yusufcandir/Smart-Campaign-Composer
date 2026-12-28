package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
)

// Veritabanı yokken LLM sayaçları da yazılmaz; eksik cevap tam sanılırdı.
func TestMetricsWithoutDatabase(t *testing.T) {
	pool := dbtest.New(t)
	api := newAPI(t.Context(), pool, &page{}, llm.Mock{}, llm.MockName)
	pool.Close()
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != 503 || strings.Contains(rec.Body.String(), "campaign_") {
		t.Errorf("durum %d:\n%s", rec.Code, rec.Body)
	}
}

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

// Sayfa üretimden önce modeli ve mock'un brief'lerini öğrenir; key cevabın hiçbir yerinde yoktur.
func TestConfig(t *testing.T) {
	const key = "sk-ant-gizli-anahtar"
	none := func(http.ResponseWriter, *http.Request) {}
	tests := []struct {
		name, key, llmModel, model string
		examples                   int
	}{
		{"mock", "", "", "mock", 5},
		{"mock, model seçili", " ", "claude-x", "mock", 5},
		{"Claude", key, "", "claude-haiku-5-5", 0},
		{"Claude, model seçili", " " + key + "\n", "claude-x", "claude-x", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			routes(&page{}, none, none, config(newLLM(tt.key, tt.llmModel)), none, none, none, none, none, none, none).
				ServeHTTP(rec, httptest.NewRequest("GET", "/api/config", nil))
			var got map[string]any // bilinmeyen bir alan eklenirse de görülsün
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
				t.Fatalf("durum = %d, hata %v: %s", rec.Code, err, rec.Body)
			}
			list, ok := got["examples"].([]any) // null değil, liste
			if len(got) != 2 || got["model"] != tt.model || !ok || len(list) != tt.examples {
				t.Errorf("cevap = %s", rec.Body)
			}
			// Sayfanın testleri bu dosyayı okur; biçim değişirse burada görülür.
			page, err := os.ReadFile("../../web/src/testdata/config.json")
			if err != nil {
				t.Fatal(err)
			}
			if tt.model == "mock" && rec.Body.String() != string(page) {
				t.Errorf("web/src/testdata/config.json güncel değil:\n%s", rec.Body)
			}
			// Key'in bir parçası da, başlıklar da dahil.
			if all := rec.Body.String() + strings.Join(slices.Concat(slices.Collect(maps.Values(rec.Header()))...), " "); strings.Contains(all, "sk-ant") || strings.Contains(all, "gizli") {
				t.Errorf("key cevapta: %s", all)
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
		{"başka siteden silme", "DELETE", "/api/campaigns/1", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"silme", "DELETE", "/api/campaigns/1", nil, 200},
		{"ayar okuma", "GET", "/api/config", nil, 200},
		{"kampanya listesi", "GET", "/api/campaigns", nil, 200},
		{"kampanya okuma", "GET", "/api/campaigns/1", nil, 200},
		{"gönderim durumu", "GET", "/api/campaigns/1/status", nil, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			generated := false
			handler := routes(&page{}, func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) { generated = true },
				func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {}, func(http.ResponseWriter, *http.Request) {})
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
