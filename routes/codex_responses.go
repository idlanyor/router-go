package routes

// Codex's Responses backend is stricter than the public API. Requests from ordinary
// Responses clients are adjusted the same way api/src/open-sse/executors/codex.js does.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

const codexInstructions = "You are Codex, a coding assistant. Follow the developer and user instructions."

var (
	reStoredItemID = regexp.MustCompile(`^(rs|fc|resp|msg)_`)
	codexFields    = []string{"model", "input", "instructions", "tools", "tool_choice", "stream", "store",
		"reasoning", "service_tier", "include", "prompt_cache_key", "client_metadata", "text", "parallel_tool_calls"}
)

// codexUpstreamModel maps the virtual "-review" models to the model that serves them.
func codexUpstreamModel(model string) string {
	if model == "codex-auto-review" {
		return model
	}
	return strings.TrimSuffix(model, "-review")
}

// decodeNumbers keeps large numbers exact.
func decodeNumbers(data []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(value)
}

// normalizeCodexResponses returns the adjusted request and whether it uses Responses Lite.
func normalizeCodexResponses(body []byte) ([]byte, bool, error) {
	var request map[string]any
	if decodeNumbers(body, &request) != nil || request == nil {
		return nil, false, &chatTranslationInputError{"Invalid Responses request"}
	}
	name, _ := request["model"].(string)
	model, modelEffort := codexModelEffort(codexUpstreamModel(name))
	request["model"] = model

	var input []any
	switch value := request["input"].(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			value = "..."
		}
		input = []any{codexMessage("user", value)}
	case []any:
		input = value
	}
	if len(input) == 0 {
		input = []any{codexMessage("user", "...")}
	}
	searches := func(value any) bool {
		tools, _ := value.([]any)
		return slices.ContainsFunc(tools, func(entry any) bool {
			tool, _ := entry.(map[string]any)
			return tool["type"] == "web_search"
		})
	}
	hasPrefix := false
	input = slices.DeleteFunc(input, func(entry any) bool {
		item, ok := entry.(map[string]any)
		if !ok {
			text, isText := entry.(string)
			return isText && reStoredItemID.MatchString(text)
		}
		if item["type"] == "item_reference" {
			return true
		}
		if item["type"] == "additional_tools" {
			hasPrefix = true
			stripCodexTools(item["tools"])
		}
		if item["role"] == "system" && (item["type"] == nil || item["type"] == "message") {
			item["role"] = "developer"
		}
		// Nothing is stored, so ids from earlier responses cannot be resolved.
		if id, ok := item["id"].(string); ok && reStoredItemID.MatchString(id) {
			delete(item, "id")
		}
		return false
	})
	// Hosted search cannot run on Responses Lite.
	lite := isCodexLite(model) && !searches(request["tools"])

	if tools, ok := request["tools"].([]any); ok {
		for i, entry := range tools {
			tool, _ := entry.(map[string]any)
			if function, ok := tool["function"].(map[string]any); ok && tool["type"] == "function" {
				function["type"] = "function"
				tools[i] = function
			}
		}
		stripCodexTools(tools)
	}
	instructions, _ := request["instructions"].(string)
	if strings.TrimSpace(instructions) == "" {
		instructions = codexInstructions
	}
	reasoning, ok := request["reasoning"].(map[string]any)
	if !ok {
		effort, _ := request["reasoning_effort"].(string)
		fallback := "low"
		if lite {
			fallback = "medium"
		}
		reasoning = map[string]any{"effort": cmpEffort(codexEffort(model, cmpEffort(effort, modelEffort)), fallback)}
	} else if effort, _ := reasoning["effort"].(string); effort == codexPersistent {
		delete(reasoning, "effort")
		if effort = codexEffort(model, effort); effort != "" {
			reasoning["effort"] = effort
		}
	}
	if lite {
		if effort := reasoning["effort"]; effort == "none" || effort == "minimal" {
			reasoning["effort"] = "low"
		}
		reasoning["context"] = "all_turns"
		delete(reasoning, "summary")
		if !hasPrefix {
			tools, _ := request["tools"].([]any)
			if tools == nil {
				tools = []any{}
			}
			input = append([]any{
				map[string]any{"type": "additional_tools", "role": "developer", "tools": tools},
				codexMessage("developer", instructions),
			}, input...)
		}
		request["instructions"], request["tools"], request["parallel_tool_calls"] = "", nil, false
		if request["tool_choice"] == nil {
			request["tool_choice"] = "auto"
		}
	} else {
		request["instructions"] = instructions
		delete(request, "parallel_tool_calls")
		if reasoning["summary"] == nil {
			reasoning["summary"] = "auto"
		}
	}
	request["input"], request["reasoning"] = input, reasoning
	request["store"], request["stream"] = false, true
	if reasoning["effort"] != "none" {
		request["include"] = []string{"reasoning.encrypted_content"}
	}
	switch request["service_tier"] {
	case "fast", "priority":
		request["service_tier"] = "priority"
	default:
		delete(request, "service_tier")
	}
	for field := range request {
		if !slices.Contains(codexFields, field) {
			delete(request, field)
		}
	}
	out, err := json.Marshal(request)
	return out, lite, err
}

func codexMessage(role, text string) map[string]any {
	return map[string]any{"type": "message", "role": role, "content": []any{map[string]any{"type": "input_text", "text": text}}}
}

// collectCodexResponse turns Codex's mandatory stream back into one response object.
func collectCodexResponse(body io.Reader) (map[string]any, error) {
	scanner := bufio.NewScanner(io.LimitReader(body, maxTranslatedResponse))
	scanner.Buffer(make([]byte, 4096), 4<<20)
	var items []any
	for scanner.Scan() {
		data, ok := bytes.CutPrefix(scanner.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		var event struct {
			Type     string
			Item     map[string]any
			Response map[string]any
		}
		if json.Unmarshal(bytes.TrimSpace(data), &event) != nil {
			continue
		}
		switch event.Type {
		case "response.output_item.done":
			items = append(items, event.Item)
		case "error", "response.failed":
			return nil, errors.New("Codex reported an unsuccessful response")
		case "response.completed", "response.done", "response.incomplete":
			if event.Response == nil {
				return nil, errIncompleteChat
			}
			if output, _ := event.Response["output"].([]any); len(output) == 0 {
				event.Response["output"] = items
			}
			return event.Response, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, errIncompleteChat
}

// shapeCodexResponse gives a Codex reply the framing the Responses client asked for.
func shapeCodexResponse(response *http.Response, stream bool) error {
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil
	}
	reader := bufio.NewReader(response.Body)
	// Responses Lite does not always declare a media type for its stream.
	if startsWithJSON(reader) {
		response.Body = struct {
			io.Reader
			io.Closer
		}{reader, response.Body}
		return nil
	}
	if stream {
		response.Header.Set("Content-Type", "text/event-stream")
		response.Body = struct {
			io.Reader
			io.Closer
		}{reader, response.Body}
		return nil
	}
	final, err := collectCodexResponse(reader)
	if err != nil {
		return err
	}
	data, err := json.Marshal(final)
	if err != nil {
		return err
	}
	_ = response.Body.Close()
	response.Header.Set("Content-Type", "application/json")
	response.Body = io.NopCloser(bytes.NewReader(data))
	return nil
}

const compactPath = "/v1/responses/compact"

// codexCompactRequest keeps what the compaction endpoint takes. It answers with one
// JSON object, so it has no stream, store, or tool selection options.
func codexCompactRequest(body []byte) ([]byte, error) {
	var request map[string]json.RawMessage
	if err := json.Unmarshal(body, &request); err != nil {
		return nil, err
	}
	for field, value := range request {
		if !slices.Contains([]string{"model", "input", "instructions", "tools", "parallel_tool_calls", "reasoning", "text", "prompt_cache_key"}, field) || string(value) == "null" {
			delete(request, field)
		}
	}
	return json.Marshal(request)
}
