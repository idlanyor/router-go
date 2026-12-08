package tokensaver

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
)

// prompts.json is generated from the JavaScript prompt files.
//
//go:embed prompts.json
var promptData []byte

var prompts = func() (loaded struct{ Caveman, Ponytail map[string]string }) {
	if err := json.Unmarshal(promptData, &loaded); err != nil {
		panic(err)
	}
	return loaded
}()

type Options struct {
	RTK           bool
	CavemanLevel  string // empty when disabled
	PonytailLevel string // empty when disabled
}

// Apply rewrites an upstream request for the "chat/completions", "responses", or
// "messages" API. It returns the original bytes when nothing changes or anything fails.
func Apply(body []byte, api string, options Options) []byte {
	if api != "chat/completions" && api != "responses" && api != "messages" {
		return body
	}
	var request map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if decoder.Decode(&request) != nil || request == nil {
		return body
	}
	changed := options.RTK && compressToolResults(request)
	for _, prompt := range []string{prompts.Caveman[options.CavemanLevel], prompts.Ponytail[options.PonytailLevel]} {
		if prompt != "" && inject(request, api, prompt) {
			changed = true
		}
	}
	if !changed {
		return body
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(request) != nil {
		return body
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

func compressToolResults(request map[string]any) bool {
	items, ok := request["messages"].([]any)
	if !ok {
		items, ok = request["input"].([]any)
	}
	if !ok {
		return false
	}
	changed := false
	shrink := func(object map[string]any, field string) {
		if text, ok := object[field].(string); ok {
			if out := compress(text); out != text {
				object[field], changed = out, true
			}
		}
	}
	shrinkParts := func(value any, kind string) {
		parts, _ := value.([]any)
		for _, entry := range parts {
			if part, ok := entry.(map[string]any); ok && part["type"] == kind {
				shrink(part, "text")
			}
		}
	}
	for _, entry := range items {
		message, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		switch {
		case message["type"] == "function_call_output":
			shrink(message, "output")
			shrinkParts(message["output"], "input_text")
		case message["role"] == "tool":
			shrink(message, "content")
			shrinkParts(message["content"], "text")
		default:
			blocks, _ := message["content"].([]any)
			for _, entry := range blocks {
				// Error results keep their full traces.
				block, ok := entry.(map[string]any)
				if !ok || block["type"] != "tool_result" || block["is_error"] == true {
					continue
				}
				shrink(block, "content")
				shrinkParts(block["content"], "text")
			}
		}
	}
	return changed
}

// hasPrompt matches the prompt only as a whole paragraph, so repeats are not added twice.
func hasPrompt(value any, prompt string) bool {
	text, ok := value.(string)
	return ok && (text == prompt || slices.Contains(strings.Split(text, "\n\n"), prompt))
}

func appendText(text, prompt string) string {
	if text == "" {
		return prompt
	}
	return text + "\n\n" + prompt
}

func inject(request map[string]any, api, prompt string) bool {
	if api == "messages" {
		return injectClaude(request, prompt)
	}
	if instructions, ok := request["instructions"].(string); ok {
		if hasPrompt(instructions, prompt) {
			return false
		}
		request["instructions"] = appendText(instructions, prompt)
		return true
	}
	if messages, ok := request["messages"].([]any); ok {
		return injectItems(request, "messages", messages, prompt, "", "text")
	}
	if input, ok := request["input"].([]any); ok {
		return injectItems(request, "input", input, prompt, "message", "input_text")
	}
	return false
}

// injectItems adds the prompt to the first system or developer message, or creates one.
func injectItems(request map[string]any, field string, items []any, prompt, itemType, partType string) bool {
	var target map[string]any
	for _, entry := range items {
		message, ok := entry.(map[string]any)
		if !ok || (itemType != "" && message["type"] != itemType) || (message["role"] != "system" && message["role"] != "developer") {
			continue
		}
		if hasPrompt(message["content"], prompt) {
			return false
		}
		parts, _ := message["content"].([]any)
		for _, entry := range parts {
			if part, ok := entry.(map[string]any); ok && hasPrompt(part["text"], prompt) {
				return false
			}
		}
		if target == nil {
			target = message
		}
	}
	part := map[string]any{"type": partType, "text": prompt}
	if target == nil {
		message := map[string]any{"role": "system", "content": prompt}
		if itemType != "" {
			message["type"], message["content"] = itemType, []any{part}
		}
		request[field] = append([]any{message}, items...)
		return true
	}
	switch content := target["content"].(type) {
	case string:
		target["content"] = appendText(content, prompt)
	case []any:
		target["content"] = append(content, part)
	default:
		if itemType != "" {
			target["content"] = []any{part}
		} else {
			target["content"] = prompt
		}
	}
	return true
}

// injectClaude uses the system field, keeping the prompt ahead of the last cache breakpoint.
func injectClaude(request map[string]any, prompt string) bool {
	switch system := request["system"].(type) {
	case string:
		if hasPrompt(system, prompt) {
			return false
		}
		request["system"] = appendText(system, prompt)
	case []any:
		position := len(system)
		cached := false
		for i, entry := range slices.Backward(system) {
			block, _ := entry.(map[string]any)
			if block["text"] == prompt {
				return false
			}
			if !cached && block["cache_control"] != nil {
				position, cached = i, true
			}
		}
		request["system"] = slices.Insert(system, position, any(map[string]any{"type": "text", "text": prompt}))
	default:
		request["system"] = prompt
	}
	return true
}
