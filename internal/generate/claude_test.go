package generate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/segment"
)

const secretKey = "sk-gizli-anahtar"

func claude(t *testing.T, handler http.HandlerFunc) *llm.Claude {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return llm.NewClaude(secretKey, "test-model", option.WithBaseURL(server.URL))
}

// answer metni tamamlanmış bir Claude yanıtı olarak yazar.
func answer(w http.ResponseWriter, text string) {
	data, _ := json.Marshal(text)
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"content\":[],\"usage\":{}}}\n\n"+
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":%s}}\n\n"+
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{}}\n\n"+
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", data)
}

// Sunucu aldığı key'i ve brief'i yanıtında geri gönderir; ikisi de sızmamalı. Hata olunca
// mock'a da geçilmez, pazarlamacı hatayı görür.
func TestKeyAndBriefDoNotLeak(t *testing.T) {
	const secretBrief = "Herkese gizlikampanya duyur."
	echo := func(status int, kind string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			all := fmt.Sprint(r.Header) + string(body)
			if !strings.Contains(all, secretKey) || !strings.Contains(all, "gizlikampanya") {
				t.Errorf("sahte sunucu key'i veya brief'i almadı: %s", all)
			}
			message, _ := json.Marshal(all)
			data := fmt.Sprintf(`{"type":"error","error":{"type":%q,"message":%s}}`, kind, message)
			if status == 200 {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "event: error\ndata: %s\n\n", data)
				return
			}
			w.Header().Set("retry-after", "60")
			w.WriteHeader(status)
			io.WriteString(w, data)
		}
	}
	says := func(output string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { answer(w, output) }
	}
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    string // ekrandaki mesaj
		log     string
		shown   bool // brief'ten parça ekranda görünebilir
	}{
		{"yanlış key", echo(401, "authentication_error"), "API key'i, model adını", `"error":"permanent"`, false},
		{"hatalı istek", echo(400, "invalid_request_error"), "API key'i, model adını", `"error":"permanent"`, false},
		{"yoğunluk", echo(429, "rate_limit_error"), "60 saniye sonra", `"error":"busy"`, false},
		{"sunucu hatası", echo(500, "api_error"), "yarıda kesildi", `"error":"other"`, false},
		{"stream içinde hata", echo(200, "api_error"), "yarıda kesildi", `"error":"other"`, false},
		{"desteklenmeyen istek", says(strings.Replace(validSegment, "[]", `[{"kind": "send_time", "text": "gizlikampanya"}]`, 1)),
			"Bu istekler desteklenmiyor: gizlikampanya", `"error":"unsupported"`, true},
		{"geçersiz çıktı", says(`{"gizlikampanya": 1, "segment": {}, "unsupported": []}`), "gizlikampanya", `"error":"invalid_output"`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var log bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
			defer slog.SetDefault(previous)

			_, page := post(t, claude(t, tt.handler), body(secretBrief))
			if !strings.Contains(page, "event: error") || strings.Contains(page, "event: content") || !strings.Contains(page, tt.want) {
				t.Errorf("sayfa:\n%s", page)
			}
			if !strings.Contains(log.String(), tt.log) || !strings.Contains(log.String(), "generation failed") {
				t.Errorf("log:\n%s", &log)
			}
			if strings.Contains(log.String()+page, secretKey) {
				t.Errorf("key sızdı\nlog:\n%s\nsayfa:\n%s", &log, page)
			}
			if strings.Contains(log.String(), "gizlikampanya") || !tt.shown && strings.Contains(page, "gizlikampanya") {
				t.Errorf("brief sızdı\nlog:\n%s\nsayfa:\n%s", &log, page)
			}
		})
	}
}

// jsonSchema iki şemanın kullandığı anahtarlardır. Başka bir anahtar eklenirse test kırılır.
type jsonSchema struct {
	Type        any                    `json:"type"`
	AnyOf       []jsonSchema           `json:"anyOf"`
	Properties  map[string]*jsonSchema `json:"properties"`
	Required    []string               `json:"required"`
	Additional  *bool                  `json:"additionalProperties"`
	Items       *jsonSchema            `json:"items"`
	MinItems    int                    `json:"minItems"`
	Enum        []any                  `json:"enum"`
	Description string                 `json:"description"`
}

// values şemanın izin verdiği değer çeşitleridir. İlki hiçbir yeri boş olmayandır.
func (s *jsonSchema) values(t *testing.T) []any {
	t.Helper()
	var all []any
	for i := range s.AnyOf {
		all = append(all, s.AnyOf[i].values(t)...)
	}
	types, ok := s.Type.([]any)
	if !ok && s.Type != nil {
		types = []any{s.Type}
	}
	for _, kind := range types {
		switch kind {
		case "null":
			all = append(all, nil)
		case "boolean":
			all = append(all, true, false)
		case "integer":
			all = append(all, 1)
		case "string":
			if s.Enum != nil {
				all = append(all, s.Enum...)
			} else {
				all = append(all, "Ankara")
			}
		case "array":
			for _, item := range s.Items.values(t) {
				all = append(all, []any{item})
			}
			if s.MinItems == 0 {
				all = append(all, []any{})
			}
		case "object":
			full := map[string]any{}
			for name, field := range s.Properties {
				full[name] = field.values(t)[0]
			}
			all = append(all, full)
			for name, field := range s.Properties {
				for _, value := range field.values(t)[1:] {
					changed := maps.Clone(full)
					changed[name] = value
					all = append(all, changed)
				}
			}
			if s.Additional == nil || *s.Additional || !slices.Equal(slices.Sorted(maps.Keys(s.Properties)), slices.Sorted(slices.Values(s.Required))) {
				t.Errorf("nesnenin bütün alanları zorunlu olmalı ve fazlası yasak olmalı: %v", s.Required)
			}
		default:
			t.Fatalf("bilinmeyen tip: %v", kind)
		}
	}
	// null sona gider, ilk değer dolu olur
	slices.SortStableFunc(all, func(a, b any) int {
		switch {
		case a == nil && b != nil:
			return 1
		case a != nil && b == nil:
			return -1
		}
		return 0
	})
	return all
}

// nulls full içindeki her alanı sırayla null yapar ve şemanın buna izin verip vermediğini söyler.
func (s *jsonSchema) nulls(t *testing.T, full any, visit func(path string, allowed bool)) {
	if list, ok := full.([]any); ok {
		s.Items.nulls(t, list[0], visit)
		return
	}
	object, ok := full.(map[string]any)
	if !ok {
		return
	}
	fields := s.Properties
	for i := range s.AnyOf {
		if s.AnyOf[i].Properties != nil {
			fields = s.AnyOf[i].Properties
		}
	}
	for name, field := range fields {
		value := object[name]
		object[name] = nil
		visit(name, slices.Contains(field.values(t), nil))
		object[name] = value
		field.nulls(t, value, func(path string, allowed bool) { visit(name+"."+path, allowed) })
	}
}

// Şemada olup doğrulamanın tanımadığı, doğrulamanın istediği ama şemada olmayan, tipi veya
// null izni farklı olan her alan bu testi kırar. Örnekler elle yazılmaz, Claude'a giden
// istekteki şemadan üretilir.
func TestSchemasMatchValidation(t *testing.T) {
	var sent []byte
	client := claude(t, func(w http.ResponseWriter, r *http.Request) {
		sent, _ = io.ReadAll(r.Body)
		answer(w, "{}")
	})
	tests := []struct {
		name  string
		call  func() (string, error)
		parse func(string) error
	}{
		{"segment", func() (string, error) { return client.Segment(t.Context(), llm.Request{Brief: brief}) },
			func(output string) error {
				_, _, err := segment.Parse([]byte(output))
				if unsupported := (*segment.UnsupportedError)(nil); errors.As(err, &unsupported) {
					return nil // biçim geçerli
				}
				return err
			}},
		{"content", func() (string, error) {
			return client.Content(t.Context(), llm.Request{Brief: brief}, func(string) {})
		},
			func(output string) error { _, _, _, err := parseContent(&segment.Rule{}, brief, output); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.call(); err != nil {
				t.Fatal(err)
			}
			var request struct {
				OutputConfig struct {
					Format struct{ Schema json.RawMessage }
				} `json:"output_config"`
			}
			if err := json.Unmarshal(sent, &request); err != nil {
				t.Fatal(err)
			}
			var schema jsonSchema
			dec := json.NewDecoder(bytes.NewReader(request.OutputConfig.Format.Schema))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&schema); err != nil {
				t.Fatal(err)
			}
			encode := func(value any) string { data, _ := json.Marshal(value); return string(data) }

			values := schema.values(t)
			for _, value := range values {
				if err := tt.parse(encode(value)); err != nil {
					t.Errorf("şemaya uyan çıktı reddedildi: %v\n%s", err, encode(value))
				}
			}
			schema.nulls(t, values[0], func(path string, allowed bool) {
				if err := tt.parse(encode(values[0])); (err == nil) != allowed {
					t.Errorf("%s null: şema izin veriyor = %t, doğrulama = %v", path, allowed, err)
				}
			})
		})
	}
}
