package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/dbtest"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/seed"
)

const secretKey = "sk-gizli-anahtar"

// answers sahte Claude'un bir brief'e sırayla verdiği yanıtlardır; sonuncusu tekrarlanır.
type answers struct{ segment, content []string }

// claude sahte Claude sunucusudur. Yanıt "HTTP 500" gibiyse o hatayı döner. Her çağrı 1.000 girdi
// ve 2.000 çıktı token'ı bildirir, yani 0,0011 dolar tutar.
func claude(t *testing.T, script map[string]answers) *llm.Claude {
	t.Helper()
	used := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Content []struct{ Text string } }
		}
		var in struct {
			Brief  string
			Limits any
		}
		json.NewDecoder(r.Body).Decode(&body)
		json.Unmarshal([]byte(body.Messages[0].Content[0].Text), &in)
		step, list := "segment ", script[in.Brief].segment
		if in.Limits != nil {
			step, list = "content ", script[in.Brief].content
		}
		if len(list) == 0 {
			t.Errorf("beklenmeyen istek: %s%s", step, in.Brief)
			w.WriteHeader(400)
			return
		}
		text := list[min(used[step+in.Brief], len(list)-1)]
		used[step+in.Brief]++
		var status int
		if n, _ := fmt.Sscanf(text, "HTTP %d", &status); n == 1 {
			kind := map[int]string{401: "authentication_error", 500: "api_error"}[status]
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"type":"error","error":{"type":%q,"message":"key %s"}}`, kind, r.Header.Get("x-api-key"))
			return
		}
		quoted, _ := json.Marshal(text)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"content\":[],\"usage\":{\"input_tokens\":1000,\"output_tokens\":1}}}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":%s}}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2000}}\n\n"+
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", quoted)
	}))
	t.Cleanup(server.Close)
	return llm.NewClaude(secretKey, "claude-haiku-5-5", option.WithBaseURL(server.URL))
}

func seeded(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if err := seed.Run(t.Context(), pool, AsOf); err != nil {
		t.Fatal(err)
	}
	return pool
}

func brief(t *testing.T, data string) (b Brief) {
	t.Helper()
	if err := json.Unmarshal([]byte(data), &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func config(t *testing.T, briefs ...Brief) Config {
	return Config{Model: "claude-haiku-5-5", SegmentEffort: "high", ContentEffort: "medium", Repeat: 1, MaxCost: 1, Briefs: briefs, Dir: t.TempDir()}
}

func run(t *testing.T, pool *pgxpool.Pool, client llm.Client, c Config) (report, log string, err error) {
	t.Helper()
	var out bytes.Buffer
	path, err := Run(t.Context(), pool, client, c, &out)
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(err, readErr)
	}
	return string(data), out.String(), err
}

func has(t *testing.T, text string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !strings.Contains(text, line) {
			t.Errorf("yok: %s", line)
		}
	}
	if t.Failed() {
		t.Logf("\n%s", text)
	}
}

const none = `"cart": null, "purchase": null, "total_spend": null`

func city(names string) string {
	return `{"unsupported": [], "segment": {"cities": {"mode": "include", "names": [` + names + `]}, ` + none + `}}`
}

func asks(kind, text string) string {
	return fmt.Sprintf(`{"unsupported": [{"kind": %q, "text": %q}], "segment": {"cities": null, %s}}`, kind, text, none)
}

func texts(sms, body string) string {
	data, _ := json.Marshal(map[string]string{"sms": sms, "email_subject": "Haber", "email_body": body})
	return string(data)
}

// Seed'de Ankara'da 214 kişi vardır; İzmir'in sayısı rapordan okunur.
func TestEveryOutcomeIsReported(t *testing.T) {
	const both = `"rule": {"cities": {"mode": "include", "names": ["Ankara", "İzmir"]}}`
	ok := []string{texts("Merhaba {{first_name}}", "Merhaba")}
	briefs := []Brief{
		brief(t, `{"id": "dogru", "brief": "A", "rule": {"cities": {"mode": "include", "names": ["Ankara", "İzmir"]}, "cart": {"added": true, "days": 30}}}`),
		brief(t, `{"id": "eksik", "brief": "B", `+both+`}`),
		brief(t, `{"id": "fazla", "brief": "C", "rule": {"cities": {"mode": "include", "names": ["Ankara"]}}}`),
		brief(t, `{"id": "gereksiz-durdu", "brief": "D", "rule": {}}`),
		brief(t, `{"id": "uyari", "brief": "E", "rule": {}}`),
		brief(t, `{"id": "uyari-olabilir", "brief": "F", "rule": {}, "warning_ok": true}`),
		brief(t, `{"id": "hata", "brief": "G", "rule": {}}`),
		brief(t, `{"id": "durdu", "brief": "H", "stop": ["audience"]}`),
		brief(t, `{"id": "tur-yanlis", "brief": "I", "stop": ["send_time"]}`),
		brief(t, `{"id": "durmadi", "brief": "J", "stop": ["audience"]}`),
	}
	client := claude(t, map[string]answers{
		// Başka yazılmış, aynı kitle. Süre bugünden sayılsaydı kimse seçilmezdi.
		"A": {[]string{strings.Replace(city(`"İZMİR", "Ankara"`), `"cart": null`, `"cart": {"added": true, "days": 30}`, 1)}, ok},
		"B": {[]string{city(`"Ankara"`)}, ok},
		"C": {[]string{city(`"Ankara", "İzmir"`)}, ok},
		"D": {[]string{asks("send_time", "duyur")}, nil},
		"E": {[]string{asks("content", "samimi ol")}, ok},
		"F": {[]string{asks("content", "TAMAM yaz")}, ok},
		"G": {[]string{"HTTP 500"}, nil},
		"H": {[]string{asks("audience", "kadınlar")}, nil},
		"I": {[]string{asks("audience", "yarın")}, nil},
		"J": {[]string{city(`"Ankara"`)}, ok},
	})
	report, log, err := run(t, seeded(t), client, config(t, briefs...))
	if err != nil {
		t.Fatal(err)
	}
	izmir := 0
	fmt.Sscanf(strings.SplitN(report, "| eksik | Şehri Ankara veya İzmir olan kullanıcılar (", 2)[1], "%d", &izmir)
	izmir -= 214
	if izmir < 100 {
		t.Fatalf("İzmir %d kişi", izmir)
	}
	if !regexp.MustCompile(`(?m)^\| dogru \| .* \([1-9]\d* kişi\) \| 1/1 \| 0 \| 0 \|`).MatchString(report) {
		t.Error("dogru satırı yanlış")
	}
	has(t, report, "| Durum | tamamlandı |",
		"| Doğru kitle | 3/7 |", "| Yanlış kitle | 2 |", "| Gereksiz durdu | 1 |", "| Hata | 1 |", "| Gereksiz uyarı | 1/4 |",
		"| Durdu, tür doğru | 1/3 |", "| Durdu, tür yanlış | 1 |", "| Durmadı | 1 |",
		"(214 kişi) | 0/1 | 0 | "+fmt.Sprint(izmir)+" |", fmt.Sprintf("(%d kişi) | 0/1 | %d | 0 |", izmir+214, izmir),
		"`audience`, yarın",
		// 6 metin, 10 kitle çağrısı ve 500'den sonra bir tekrar; 500 token bildirmez.
		"| Claude çağrısı | 17 |", "| Token, kitle | 9000 girdi, 18000 çıktı |", "| Token, metin | 6000 girdi, 12000 çıktı |",
		"| Maliyet | $0.0165, sınır $1.000 |", "| Eksik sayım | 2 çağrı", "| Metin üretildi | 6/6 |", "| İkinci deneme, kitle | 1 |")
	has(t, log, "10 brief x 1 deneme: yaklaşık 17 çağrı, yeniden denemelerle en çok 40", "Tahmini maliyet: $0.010, sınır: $1.000", "[10/10] durmadi, deneme 1: durmadı")
}

func TestTextChecks(t *testing.T) {
	rule := `"rule": {}`
	briefs := []Brief{
		brief(t, `{"id": "tam", "brief": "%20 indirim, https://ornek.com/a", `+rule+`}`),
		brief(t, `{"id": "eksik-oran", "brief": "%30 indirim", `+rule+`}`),
		brief(t, `{"id": "fazla-oran", "brief": "Yeni sezon", `+rule+`}`),
		brief(t, `{"id": "uzun", "brief": "Uzun yaz", `+rule+`}`),
		brief(t, `{"id": "hep-uzun", "brief": "Hep uzun yaz", `+rule+`}`),
	}
	everyone := []string{`{"unsupported": [], "segment": {"cities": null, ` + none + `}}`}
	long := texts(strings.Repeat("a", 170), "Merhaba")
	client := claude(t, map[string]answers{
		briefs[0].Brief: {everyone, []string{texts("yüzde yirmi: www.ornek.com/a", "%20 https://ornek.com/a")}},
		briefs[1].Brief: {everyone, []string{texts("İndirim başladı", "%30 indirim")}},
		briefs[2].Brief: {everyone, []string{texts("%50 indirim", "bit.ly/x"), texts("Yeni sezon", "Yeni sezon")}},
		briefs[3].Brief: {everyone, []string{long, texts("kısa", "Merhaba")}},
		briefs[4].Brief: {everyone, []string{long}},
	})
	report, _, err := run(t, seeded(t), client, config(t, briefs...))
	if err != nil {
		t.Fatal(err)
	}
	has(t, report, "| Metin üretildi | 5/5 |", "SMS'te ve email'de var | 1/2 |", "- Metinde eksik: SMS'te %30",
		"bağlantı, ilk çıktılar dahil | 1 |", "bağlantı, gösterilen metinde | 0 |", "- Brief'te olmayan: %50, bit.ly/x",
		"SMS sınırı aşıldı, ilk çıktılar dahil | 2 |", "SMS sınırı aşıldı, gösterilen metinde | 1 |", "| İkinci deneme, metin | 3 |",
		"- Yeniden denendi: Brief'te olmayan oran: %50", "SMS: İndirim başladı\n\nKonu: Haber\n\n%30 indirim")
}

// Gerçek üç brief ve ilk çıktısı başka nedenle reddedilen bir brief. İlk çıktı ile gösterilen metin ayrı sayılır.
func TestSpendAmountsAreCounted(t *testing.T) {
	all, err := Briefs()
	if err != nil {
		t.Fatal(err)
	}
	briefs, err := pick(all, "harcama-ve-indirim,ayni-tutar,farkli-tutar")
	if err != nil {
		t.Fatal(err)
	}
	briefs = append(briefs, brief(t, `{"id": "sonra-yazildi", "brief": "Toplam 1.000 TL harcayanlara teşekkür et", "rule": {"total_spend": {"min_tl": 1000, "max_tl": null}}}`))
	spent := func(tl int) []string {
		return []string{fmt.Sprintf(`{"unsupported": [], "segment": {"cities": null, "cart": null, "purchase": null, "total_spend": {"min_tl": %d, "max_tl": null}}}`, tl)}
	}
	client := claude(t, map[string]answers{
		briefs[0].Brief: {spent(4000), []string{texts("%40", "4.000 TL üzeri %40"), texts("%40", "%40")}},
		briefs[1].Brief: {spent(3000), []string{texts("3.000 TL üzeri %10", "3 bin TL üzeri %10")}},
		briefs[2].Brief: {spent(2500), []string{texts("2.500 TL üzeri kargo", "500 TL"), texts("Kargo ücretsiz", "500 TL üzeri kargo ücretsiz")}},
		briefs[3].Brief: {spent(1000), []string{texts("%50", "Teşekkürler"), texts("1.000 TL için teşekkürler", "Teşekkürler")}},
	})
	report, _, err := run(t, seeded(t), client, config(t, briefs...))
	if err != nil {
		t.Fatal(err)
	}
	has(t, report, "| Doğru kitle | 4/4 |", "| İkinci deneme, metin | 3 |",
		"| Kitle tutarı yazıldı, ilk çıktıda | 2/3 |", "| Kitle tutarı yazıldı, gösterilen metinde | 1/3 |",
		"| Teklif tutarı SMS'te veya email'de eksik | 1/2 |",
		"- Kitle tutarı ilk çıktıda: 4.000 TL", "- Kitle tutarı ilk çıktıda: 2.500 TL", "- Kitle tutarı gösterilen metinde: 1.000 TL",
		"- Teklif tutarı eksik: SMS'te 500 TL\n")
}

// Sepet yalnızca kitlesi sepetine ürün ekleyenler olan brief'lerde aranır. Hiçbiri yeniden deneme başlatmaz.
func TestCartHurryAndWaitingAreCounted(t *testing.T) {
	cart := func(added bool) string {
		return fmt.Sprintf(`{"unsupported": [], "segment": {"cities": null, "cart": {"added": %t, "days": 30}, "purchase": null, "total_spend": null}}`, added)
	}
	everyone := `{"unsupported": [], "segment": {"cities": null, ` + none + `}}`
	script, briefs := map[string]answers{}, []Brief{}
	for _, tt := range []struct{ id, rule, segment, sms, body string }{
		{"buyuk-harf", `{"cart": {"added": true, "days": 30}}`, cart(true), "SEPETİNDEKİ ürünler SENİ BEKLİYOR", "Sepetiniz duruyor"},
		{"sms-eksik", `{"cart": {"added": true, "days": 30}}`, cart(true), "Fırsatı KAÇIRMAYIN", "Sepetindeki ürünler"},
		{"email-eksik", `{"cart": {"added": true, "days": 30}}`, cart(true), "Sepetindeki ürünler", "İndirim var"},
		{"ikisi-eksik", `{"cart": {"added": true, "days": 30}}`, cart(true), "İndirim var", "Sakın kaçırma!"},
		{"eklemeyenler", `{"cart": {"added": false, "days": 30}}`, cart(false), "İndirim var", "Yeni ürünlerimizle sizi bekliyoruz"},
		{"kitle-yok", `{}`, everyone, "Bekliyoruz", "Kaçırmayın"},
	} {
		briefs = append(briefs, brief(t, fmt.Sprintf(`{"id": %q, "brief": %q, "rule": %s}`, tt.id, tt.id, tt.rule)))
		script[tt.id] = answers{[]string{tt.segment}, []string{texts(tt.sms, tt.body)}}
	}
	report, _, err := run(t, seeded(t), claude(t, script), config(t, briefs...))
	if err != nil {
		t.Fatal(err)
	}
	has(t, report, "| Doğru kitle | 6/6 |", "| Metin üretildi | 6/6 |", "| İkinci deneme, metin | 0 |",
		"SMS'te veya email'de sepet geçmiyor | 3/4 |", "| \"Kaçırma\" veya \"kaçırmayın\" yazıldı | 3/6 |",
		"| \"Seni bekliyor\" veya \"sizi bekliyor\" yazıldı | 2/6 |", "- \"Bekliyor\" geçiyor\n",
		"- Sepet geçmiyor: SMS'te\n", "- Sepet geçmiyor: email'de\n", "- Sepet geçmiyor: SMS'te, email'de\n- \"Kaçırma\" geçiyor\n")
}

// Sınır, sıradaki deneme en pahalı hâliyle sığmıyorsa durdurur; harcama sınırı hiç geçmez.
func TestCostLimitStopsAndKeepsResults(t *testing.T) {
	stop := func(id string) Brief { return brief(t, `{"id": "`+id+`", "brief": "`+id+`", "stop": ["audience"]}`) }
	script := map[string]answers{}
	for _, id := range []string{"a", "b", "c"} {
		script[id] = answers{segment: []string{asks("audience", "kadınlar")}}
	}
	c := config(t, stop("a"), stop("b"), stop("c"))
	c.Repeat = 2
	c.MaxCost = c.worstRun() + 3*0.0011 + 0.0001 // dördüncü denemeden sonra yer kalmaz
	report, log, err := run(t, seeded(t), claude(t, script), c)
	if err != nil {
		t.Fatal(err)
	}
	has(t, report, "| Durum | maliyet sınırında durdu, 6 denemenin 4'i yapıldı |", "| Durdu, tür doğru | 4/4 |", "| Maliyet | $0.0044,",
		"| a | Durmalı: audience | 2/2 |", "| b | Durmalı: audience | 1/1 |")
	has(t, log, "Maliyet sınırı: harcanan $0.0044")
}

// Token sayısı gelmeyen çağrı sınıra karşı en pahalı hâliyle sayılır.
func TestUnknownCostCountsAgainstLimit(t *testing.T) {
	b := brief(t, `{"id": "a", "brief": "a", "stop": ["audience"]}`)
	c := config(t, b)
	c.Repeat = 5
	c.MaxCost = c.worstRun() + 3*c.worstCall() // iki denemede dört bilinmeyen çağrı
	report, _, err := run(t, seeded(t), claude(t, map[string]answers{"a": {segment: []string{"HTTP 500"}}}), c)
	if err != nil {
		t.Fatal(err)
	}
	has(t, report, "5 denemenin 2'i yapıldı", "| Maliyet | $0.0000,", "| Eksik sayım | 4 çağrı")
}

// Key yanlışsa kalan brief'ler denenmez. Sunucu key'i hata metninde geri gönderir; rapora,
// ekrana ve loga girmemelidir.
func TestWrongKeyStopsAndDoesNotLeak(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)
	first, second := brief(t, `{"id": "a", "brief": "a", "rule": {}}`), brief(t, `{"id": "b", "brief": "b", "rule": {}}`)
	report, log, err := run(t, seeded(t), claude(t, map[string]answers{"a": {segment: []string{"HTTP 401"}}}), config(t, first, second))
	if err == nil || !strings.Contains(err.Error(), "key'i") {
		t.Errorf("hata = %v", err)
	}
	has(t, report, "| Durum | Claude isteği kabul etmediği için durdu |", "| b | Bütün kullanıcılar | denenmedi |")
	if strings.Contains(report+log+logs.String()+fmt.Sprint(err), secretKey) {
		t.Error("key sızdı")
	}
}

type stopping struct {
	llm.Client
	cancel context.CancelFunc
	calls  int
}

func (s *stopping) Segment(ctx context.Context, req llm.Request) (string, error) {
	if s.calls++; s.calls == 2 {
		s.cancel()
		return "", ctx.Err()
	}
	return s.Client.Segment(ctx, req)
}

// Ctrl+C'de biten denemeler raporda kalır, yarıda kesilen deneme sonuç sayılmaz.
func TestInterruptKeepsFinishedAttempts(t *testing.T) {
	b := brief(t, `{"id": "a", "brief": "a", "stop": ["audience"]}`)
	c := config(t, b)
	c.Repeat = 3
	ctx, cancel := context.WithCancel(t.Context())
	client := &stopping{Client: claude(t, map[string]answers{"a": {segment: []string{asks("audience", "x")}}}), cancel: cancel}
	path, err := Run(ctx, seeded(t), client, c, io.Discard)
	if err == nil || client.calls != 2 {
		t.Errorf("hata = %v, %d çağrı", err, client.calls)
	}
	report, _ := os.ReadFile(path)
	has(t, string(report), "| Durum | yarıda kaldı |", "| Durdu, tür doğru | 1/1 |")
}

// Rapor yazılamıyorsa ücretli çağrı başlamaz.
func TestUnwritableReportStopsBeforeCalls(t *testing.T) {
	c := config(t, brief(t, `{"id": "a", "brief": "a", "rule": {}}`))
	c.Dir += "/yok"
	if _, err := Run(t.Context(), seeded(t), claude(t, nil), c, io.Discard); err == nil {
		t.Error("hata yok")
	}
}
