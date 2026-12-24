package routes

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestStripCodexSchema(t *testing.T) {
	for pattern, kept := range map[string]bool{
		`^[a-z]+$`: true, `[(?=]`: true, `\\p{x}`: true, `(?:a|b)`: true, `(?<year>\d)`: true, `\(?=x`: true,
		`^\p{L}+$`: false, `^(?!__)x`: false, `(?<=a)b`: false,
	} {
		var schema any
		quoted, _ := json.Marshal(pattern)
		raw := `{"properties":{"pattern":{"type":"string","pattern":` + string(quoted) + `},"uniqueItems":{"type":"array","uniqueItems":true}},"default":{"uniqueItems":true}}`
		if err := json.Unmarshal([]byte(raw), &schema); err != nil {
			t.Fatal(err)
		}
		stripCodexSchema(schema)
		out, _ := json.Marshal(schema)
		if got := strings.Contains(string(out), `"pattern":"`); got != kept {
			t.Errorf("%s: kept=%v in %s", pattern, got, out)
		}
		if strings.Count(string(out), `"uniqueItems":true`) != 1 || !strings.Contains(string(out), `"uniqueItems":{"type":"array"}`) {
			t.Errorf("uniqueItems: %s", out)
		}
	}
	body, _, err := normalizeCodexResponses([]byte(`{"model":"gpt-5.6-sol","input":"x","tools":[{"type":"namespace","name":"n","tools":[{"type":"function","name":"f","parameters":{"uniqueItems":true,"maximum":12345678901234567890}}]}]}`))
	if err != nil || strings.Contains(string(body), "uniqueItems") || !strings.Contains(string(body), "12345678901234567890") {
		t.Fatalf("namespace tool: %s %v", body, err)
	}
}

func TestPersistentEffort(t *testing.T) {
	for body, want := range map[string]string{
		`{"model":"gpt-6.3-astra(persistent)","input":"x"}`:                         "disabled",
		`{"model":"gpt-6.3-astra","input":"x","reasoning":{"effort":"persistent"}}`: "disabled",
		`{"model":"gpt-6.2-sol(persistent)","input":"x"}`:                           "medium",
		`{"model":"gpt-6.3-astra","input":"x","reasoning":{"effort":"max"}}`:        "max",
	} {
		out, lite, err := normalizeCodexResponses([]byte(body))
		var got struct{ Reasoning struct{ Effort string } }
		if err != nil || json.Unmarshal(out, &got) != nil || got.Reasoning.Effort != want || !lite {
			t.Errorf("%s: %s %v", body, out, err)
		}
	}
}

func TestHoldCodexHandshake(t *testing.T) {
	const created = "event: response.created\ndata: {\"type\":\"response.created\"}\n\n: keep-alive\n\ndata: {\"type\":\"response.metadata\"}\n\n"
	for body, want := range map[string]bool{
		created + "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"server_is_overloaded\"}}}\n\n": true,
		created + "data: {\"type\":\"error\",\"error\":{\"type\":\"service_unavailable_error\"}}":                         true,
		created + "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"code\":\"invalid_prompt\"}}}\n\n":       false,
		created + "data: {\"type\":\"response.output_text.delta\",\"delta\":\"server_is_overloaded\"}\n\nrest":            false,
		created: false, "": false, `{"id":"x"}`: false,
	} {
		response := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
		if got := holdCodexHandshake(response); got != want {
			t.Errorf("overloaded=%v for %q", got, body)
		}
		if replayed, _ := io.ReadAll(response.Body); string(replayed) != body {
			t.Errorf("replayed %q, want %q", replayed, body)
		}
	}
}

func TestBridgeNamespacedTools(t *testing.T) {
	b := &bridge{path: "/responses", custom: map[string]bool{}, names: map[string]toolName{}}
	body, err := b.request([]byte(`{"model":"m","tool_choice":{"type":"function","namespace":"mcp","name":"read"},
		"tools":[{"type":"function","name":"read"}],
		"input":[{"type":"additional_tools","tools":[{"type":"namespace","name":"mcp","description":"files","tools":[{"type":"function","name":"read"},{"type":"custom","name":"patch"}]}]},
			{"role":"user","content":"hi"},{"type":"function_call","namespace":"mcp","name":"read","call_id":"c","arguments":"{}"}]}`))
	read, patch := flatName("mcp", "read"), flatName("mcp", "patch")
	if err != nil || strings.Count(string(body), read) != 3 || !strings.Contains(string(body), patch) || !strings.Contains(string(body), `"name":"read"`) {
		t.Fatalf("%s %v", body, err)
	}
	writer := &responsesWriter{custom: b.custom, names: b.names}
	for name, want := range map[string][3]string{read: {"read", "mcp", "function_call"}, patch: {"patch", "mcp", "custom_tool_call"}} {
		item, _, _ := writer.toolItem(&codexToolCall{id: "call_1", name: name})
		if item["name"] != want[0] || item["namespace"] != want[1] || item["type"] != want[2] {
			t.Errorf("%v", item)
		}
	}
	if item, _, _ := writer.toolItem(&codexToolCall{id: "call_1", name: "read"}); item["namespace"] != nil {
		t.Errorf("%v", item)
	}
}

func TestClaudeChatDropsRejectedOptions(t *testing.T) {
	for model, want := range map[string][2]bool{ // sampling kept, tool forced
		"claude-opus-5-6": {false, false}, "claude-sonnet-5-5": {false, false}, "claude-fable-5-2": {false, false},
		"claude-sonnet-5": {false, true}, "claude-opus-4-8": {false, true},
		"claude-haiku-4-5-20251001": {true, true}, "claude-sonnet-4-6": {true, true},
	} {
		out, err := translateClaudeChatRequest([]byte(`{"model":"` + model + `","temperature":0.5,"messages":[{"role":"user","content":"hi"}],
			"tools":[{"type":"function","function":{"name":"f"}}],"tool_choice":"required","parallel_tool_calls":false}`))
		if err != nil || strings.Contains(string(out), "temperature") != want[0] || strings.Contains(string(out), `"type":"any"`) != want[1] ||
			!strings.Contains(string(out), `"disable_parallel_tool_use":true`) {
			t.Errorf("%s: %s %v", model, out, err)
		}
	}
}
