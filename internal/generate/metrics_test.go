package generate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/Yusufcandir/Smart-Campaign-Composer/internal/llm"
)

// counted yapılan iş sırasında artan bütün deneme sayılarını döner.
func counted(work func()) map[string]int64 {
	read := func() map[string]int64 {
		all := map[string]int64{}
		for _, step := range []string{"segment", "content"} {
			for _, result := range []string{"ok", "invalid_output", "unsupported", "unknown_brief", "busy", "refused", "permanent", "timeout", "canceled", "other"} {
				all[step+" "+result] = Calls.Value(step, result)
			}
		}
		return all
	}
	before := read()
	work()
	after := read()
	maps.DeleteFunc(after, func(name string, n int64) bool { return n == before[name] })
	for name := range after {
		after[name] -= before[name]
	}
	return after
}

func TestEveryAttemptIsCountedOnce(t *testing.T) {
	const unsupported = `{"segment": {"cities": null, "cart": null, "purchase": null, "total_spend": null}, "unsupported": [{"kind": "audience", "text": "Ege"}]}`
	tests := []struct {
		name   string
		client *script
		want   map[string]int64
	}{
		{"ilk denemede", contentScript(says(validContent)), map[string]int64{"segment ok": 1, "content ok": 1}},
		{"geçersiz çıktı", contentScript(says(wrongRate), says(validContent)), map[string]int64{"segment ok": 1, "content invalid_output": 1, "content ok": 1}},
		{"iki geçersiz segment", &script{segment: []reply{says("{"), says("{")}}, map[string]int64{"segment invalid_output": 2}},
		{"desteklenmeyen koşul", &script{segment: []reply{says(unsupported)}}, map[string]int64{"segment unsupported": 1}},
		{"tanınmayan brief", &script{segment: []reply{fails(&llm.UnknownBriefError{})}}, map[string]int64{"segment unknown_brief": 1}},
		{"yoğun", contentScript(breaks(&llm.BusyError{}), says(validContent)), map[string]int64{"segment ok": 1, "content busy": 1, "content ok": 1}},
		{"ret", contentScript(fails(llm.ErrRefused)), map[string]int64{"segment ok": 1, "content refused": 1}},
		{"kalıcı hata", contentScript(fails(llm.ErrPermanent)), map[string]int64{"segment ok": 1, "content permanent": 1}},
		{"süre dolar", contentScript(hangs, hangs), map[string]int64{"segment ok": 1, "content timeout": 2}},
		{"bilinmeyen hata", contentScript(breaks(errors.New("ali@example.com")), says(validContent)), map[string]int64{"segment ok": 1, "content other": 1, "content ok": 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				if got := counted(func() { run(t.Context(), tt.client, people) }); !maps.Equal(got, tt.want) {
					t.Errorf("sayılan %v, beklenen %v", got, tt.want)
				}
			})
		})
	}
}

// Yarıda kalan deneme hem sayfa kapanınca hem sunucu kapanırken bir kez sayılır.
func TestCanceledAttemptIsCounted(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		t.Run(fmt.Sprintf("sunucu kapanır: %t", shutdown), func(t *testing.T) {
			got := counted(func() {
				canceled := make(chan error, 1)
				url, stop, stopped := serve(t, contentScript(waiting(canceled)))
				res, err := http.Post(url, "application/json", strings.NewReader(body(brief)))
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				readUntil(t, res.Body, "Merhaba")
				if !shutdown {
					res.Body.Close()
					soon(t, canceled)
				}
				stop()
				soon(t, stopped) // açık isteğin bitmesini bekler
			})
			if want := map[string]int64{"segment ok": 1, "content canceled": 1}; !maps.Equal(got, want) {
				t.Errorf("sayılan %v, beklenen %v", got, want)
			}
		})
	}
}

// Aynı anda 30 brief: her deneme ve sahte Claude'un bildirdiği her token sayılır.
func TestConcurrentRequestsAreCounted(t *testing.T) {
	const requests = 30
	client := claude(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		text, in, out := validSegment, 100, 7
		if strings.Contains(string(data), `\"limits\":`) { // yalnızca içerik isteğinde vardır
			text, in, out = validContent, 1000, 50
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"content\":[],\"usage\":{\"input_tokens\":%d,\"output_tokens\":1}}}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":%q}}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":%d}}\n\n"+
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", in, text, out)
	})
	server := httptest.NewServer(Handler(context.Background(), generator(client)))
	defer server.Close()
	tokens := func() (n [4]int64) {
		for i, l := range [][]string{{"segment", "input"}, {"segment", "output"}, {"content", "input"}, {"content", "output"}} {
			n[i] = llm.Tokens.Value(l...)
		}
		return n
	}
	before := tokens()
	got := counted(func() {
		var wg sync.WaitGroup
		for range requests {
			wg.Go(func() {
				res, err := http.Post(server.URL, "application/json", strings.NewReader(body(brief)))
				if err != nil {
					t.Error(err)
					return
				}
				defer res.Body.Close()
				if data, _ := io.ReadAll(res.Body); !strings.Contains(string(data), "event: content") {
					t.Errorf("üretim bitmedi:\n%s", data)
				}
			})
		}
		wg.Wait()
	})
	if want := map[string]int64{"segment ok": requests, "content ok": requests}; !maps.Equal(got, want) {
		t.Errorf("sayılan %v, beklenen %v", got, want)
	}
	after := tokens()
	for i, each := range []int64{100, 7, 1000, 50} {
		if n := after[i] - before[i]; n != each*requests {
			t.Errorf("token %d: %d, beklenen %d", i, n, each*requests)
		}
	}
}
