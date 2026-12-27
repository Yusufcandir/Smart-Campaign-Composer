package eval

import (
	"math"
	"strings"
	"testing"
)

func env(pairs ...string) func(string) string {
	return func(name string) string {
		for i := 0; i < len(pairs); i += 2 {
			if pairs[i] == name {
				return pairs[i+1]
			}
		}
		return ""
	}
}

func TestDefaultsMatchApplication(t *testing.T) {
	c, key, err := FromEnv(env("ANTHROPIC_API_KEY", " k\r\n"))
	if err != nil || key != "k" || c.Model != "claude-haiku-5-5" || c.SegmentEffort != "high" || c.ContentEffort != "medium" ||
		c.Repeat != 1 || c.MaxCost != 0.25 {
		t.Errorf("%+v, key %q, %v", c, key, err)
	}
	if n := len(c.Briefs); n < 28 || n > 35 {
		t.Errorf("%d brief", n)
	}
}

func TestBadSettingsStopBeforeCalls(t *testing.T) {
	for _, tt := range []struct{ name, value, want string }{
		{"ANTHROPIC_API_KEY", " \n", "mock ile çalışmaz"},
		{"LLM_MODEL", "claude-x", "fiyatı bilinmiyor"},
		{"EVAL_SEGMENT_EFFORT", "hihg", "EVAL_SEGMENT_EFFORT"},
		{"EVAL_CONTENT_EFFORT", "max", "EVAL_CONTENT_EFFORT"},
		{"EVAL_REPEAT", "0", "EVAL_REPEAT"},
		{"EVAL_REPEAT", "2.5", "EVAL_REPEAT"},
		{"EVAL_MAX_COST", "0,5", "EVAL_MAX_COST"},
		{"EVAL_MAX_COST", "NaN", "EVAL_MAX_COST"},
		{"EVAL_MAX_COST", "Inf", "EVAL_MAX_COST"},
		{"EVAL_MAX_COST", "-1", "EVAL_MAX_COST"},
		{"EVAL_MAX_COST", "0.001", "en az"},
		{"EVAL_BRIEFS", "yok", "EVAL_BRIEFS"},
	} {
		if _, _, err := FromEnv(env(tt.name, tt.value, "ANTHROPIC_API_KEY", "sk-gizli")); err == nil ||
			!strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "sk-gizli") {
			t.Errorf("%s=%q: %v", tt.name, tt.value, err)
		}
	}
}

func TestEstimate(t *testing.T) {
	briefs, err := Briefs()
	if err != nil {
		t.Fatal(err)
	}
	two, err := pick(briefs, "case,bolge")
	if err != nil {
		t.Fatal(err)
	}
	calls, cost := Config{Model: "claude-haiku-5-5", Repeat: 10, Briefs: two}.estimate()
	// 20 kitle ve 10 metin çağrısı
	want := (20*(3297*0.10+416*0.50) + 10*(1450*0.10+1105*0.50)) / 1e6
	if calls != 30 || math.Abs(cost-want) > 1e-9 {
		t.Errorf("%d çağrı, $%f; beklenen 30, $%f", calls, cost, want)
	}
}
