package tokensaver

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestCompressMatchesJavaScript(t *testing.T) {
	data, err := os.ReadFile("testdata/rtk_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, Input, Output string }
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatal("no golden cases", err)
	}
	for _, c := range cases {
		if got := compress(c.Input); got != c.Output {
			at := 0
			for at < min(len(got), len(c.Output)) && got[at] == c.Output[at] {
				at++
			}
			t.Errorf("%s differs at byte %d (got %d bytes, want %d): got %q want %q", c.Name, at, len(got), len(c.Output),
				got[max(0, at-40):min(len(got), at+60)], c.Output[max(0, at-40):min(len(c.Output), at+60)])
		}
	}
}

func TestApply(t *testing.T) {
	long := strings.Repeat("same line of tool output\n", 40)
	quoted, _ := json.Marshal(long)
	untouched := []byte(`{"messages":[{"role":"user","content":"hi"}], "n": 1}`)
	if got := Apply(untouched, "chat/completions", Options{RTK: true}); string(got) != string(untouched) {
		t.Fatalf("unchanged request was rewritten: %s", got)
	}
	for _, c := range []struct{ api, body string }{
		{"chat/completions", `{"messages":[{"role":"tool","content":` + string(quoted) + `}]}`},
		{"responses", `{"input":[{"type":"function_call_output","output":` + string(quoted) + `}]}`},
		{"messages", `{"messages":[{"role":"user","content":[{"type":"tool_result","content":[{"type":"text","text":` + string(quoted) + `}]}]}]}`},
	} {
		if got := Apply([]byte(c.body), c.api, Options{RTK: true}); len(got) >= len(c.body) {
			t.Errorf("%s: tool result was not compressed", c.api)
		}
	}
	failed := `{"messages":[{"role":"user","content":[{"type":"tool_result","is_error":true,"content":` + string(quoted) + `}]}]}`
	if got := Apply([]byte(failed), "messages", Options{RTK: true}); string(got) != failed {
		t.Error("error result was compressed")
	}

	options := Options{CavemanLevel: "full", PonytailLevel: "lite"}
	for _, c := range []struct{ api, body, want string }{
		{"chat/completions", `{"messages":[{"role":"user","content":"hi"}],"big":12345678901234567890}`, `"role":"system"`},
		{"chat/completions", `{"messages":[{"role":"developer","content":[{"type":"text","text":"base"}]}]}`, `"role":"developer"`},
		{"responses", `{"instructions":"base","input":[]}`, `"instructions":"base\n\n`},
		{"responses", `{"input":[{"type":"message","role":"user","content":"hi"}]}`, `"type":"input_text"`},
		{"messages", `{"system":[{"type":"text","text":"a"},{"type":"text","text":"b","cache_control":{"type":"ephemeral"}}],"messages":[]}`, `"text":"b"`},
		{"messages", `{"messages":[]}`, `"system":`},
	} {
		once := Apply([]byte(c.body), c.api, options)
		var decoded map[string]any
		if json.Unmarshal(once, &decoded) != nil || !strings.Contains(string(once), c.want) ||
			strings.Count(string(once), "terse caveman") != 1 || strings.Count(string(once), "lazy senior developer") != 1 {
			t.Errorf("%s injection: %s", c.api, once)
		}
		if twice := Apply(once, c.api, options); string(twice) != string(once) {
			t.Errorf("%s injection is not idempotent", c.api)
		}
		if c.api == "messages" && strings.Contains(c.body, "cache_control") && strings.Index(string(once), "terse caveman") > strings.Index(string(once), "ephemeral") {
			t.Error("prompt was placed after the cache breakpoint")
		}
		if strings.Contains(c.body, "12345678901234567890") && !strings.Contains(string(once), "12345678901234567890") {
			t.Error("large number lost precision")
		}
	}
	embedding := []byte(`{"input":["x"]}`)
	if got := Apply(embedding, "embeddings", options); string(got) != string(embedding) {
		t.Error("embeddings request was rewritten")
	}
}
