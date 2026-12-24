package routes

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

type chatTranslationInputError struct{ message string }

func (e *chatTranslationInputError) Error() string { return e.message }

type chatFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Arguments   string          `json:"arguments"`
	Strict      *bool           `json:"strict,omitempty"`
}

type chatTool struct {
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type"`
	Function chatFunction `json:"function"`
}

type chatMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"tool_call_id"`
	ToolCalls  []chatTool      `json:"tool_calls"`
}

func translateCodexChatRequest(body []byte) ([]byte, error) {
	var chat struct {
		Model          string          `json:"model"`
		N              *int            `json:"n"`
		Messages       []chatMessage   `json:"messages"`
		Tools          []chatTool      `json:"tools"`
		ToolChoice     json.RawMessage `json:"tool_choice"`
		Reasoning      string          `json:"reasoning_effort"`
		ServiceTier    string          `json:"service_tier"`
		ResponseFormat json.RawMessage `json:"response_format"`
	}
	if err := json.Unmarshal(body, &chat); err != nil {
		return nil, &chatTranslationInputError{"Invalid Chat Completions request"}
	}
	if chat.N != nil && *chat.N != 1 {
		return nil, &chatTranslationInputError{"Codex Chat Completions supports n=1"}
	}
	if len(chat.Messages) == 0 {
		return nil, &chatTranslationInputError{"At least one message is required"}
	}
	input, err := codexInput(chat.Messages)
	if err != nil {
		return nil, &chatTranslationInputError{err.Error()}
	}
	model, modelEffort := codexModelEffort(codexUpstreamModel(chat.Model))
	lite := isCodexLite(model)
	result := map[string]any{
		"model": model, "input": input, "stream": true, "store": false,
		"instructions": codexInstructions,
	}
	effort := codexEffort(model, cmpEffort(chat.Reasoning, modelEffort))
	if effort == "" {
		effort = "low"
		if lite {
			effort = "medium"
		}
	}
	reasoning := map[string]string{"effort": effort, "summary": "auto"}
	if lite {
		if effort == "none" || effort == "minimal" {
			reasoning["effort"] = "low"
		}
		delete(reasoning, "summary")
		reasoning["context"] = "all_turns"
	}
	result["reasoning"] = reasoning
	if chat.ServiceTier == "fast" || chat.ServiceTier == "priority" {
		result["service_tier"] = "priority"
	}
	tools := make([]map[string]any, 0, len(chat.Tools))
	if len(chat.Tools) != 0 {
		for _, item := range chat.Tools {
			if item.Type != "function" || item.Function.Name == "" {
				return nil, &chatTranslationInputError{"Codex Chat Completions supports named function tools"}
			}
			tool := map[string]any{"type": "function", "name": item.Function.Name}
			if item.Function.Description != "" {
				tool["description"] = item.Function.Description
			}
			if len(item.Function.Parameters) != 0 {
				parameters, err := codexParameters(item.Function.Parameters)
				if err != nil {
					return nil, &chatTranslationInputError{"Invalid function parameters"}
				}
				tool["parameters"] = parameters
			}
			if item.Function.Strict != nil {
				tool["strict"] = *item.Function.Strict
			}
			tools = append(tools, tool)
		}
		result["tools"] = tools
	}
	if len(chat.ToolChoice) != 0 && !bytes.Equal(chat.ToolChoice, []byte("null")) {
		var choice string
		switch {
		case json.Unmarshal(chat.ToolChoice, &choice) == nil:
			result["tool_choice"] = choice
		default:
			var named chatTool
			if json.Unmarshal(chat.ToolChoice, &named) != nil || named.Type != "function" || named.Function.Name == "" {
				return nil, &chatTranslationInputError{"Unsupported tool_choice"}
			}
			result["tool_choice"] = map[string]string{"type": "function", "name": named.Function.Name}
		}
	}
	if len(chat.ResponseFormat) != 0 && !bytes.Equal(chat.ResponseFormat, []byte("null")) {
		format, err := codexTextFormat(chat.ResponseFormat)
		if err != nil {
			return nil, &chatTranslationInputError{err.Error()}
		}
		result["text"] = map[string]any{"format": format}
	}
	if lite {
		prefix := []map[string]any{
			{"type": "additional_tools", "role": "developer", "tools": tools},
			{"type": "message", "role": "developer", "content": []map[string]any{{"type": "input_text", "text": result["instructions"]}}},
		}
		result["input"] = append(prefix, input...)
		result["instructions"] = ""
		result["tools"] = nil
		result["parallel_tool_calls"] = false
		if result["tool_choice"] == nil {
			result["tool_choice"] = "auto"
		}
	}
	return json.Marshal(result)
}

func codexModelEffort(model string) (string, string) {
	for _, effort := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", codexPersistent} {
		for _, suffix := range []string{"(" + effort + ")", "-" + effort} {
			if base, ok := strings.CutSuffix(model, suffix); ok {
				return strings.TrimSuffix(base, "[1m]"), effort
			}
		}
	}
	return model, ""
}

const codexPersistent = "persistent"

// codexEffort maps "persistent", which Codex spells "disabled" and only GPT-6.3 Astra has.
func codexEffort(model, effort string) string {
	switch {
	case effort != codexPersistent:
		return effort
	case model == "gpt-6.3-astra":
		return "disabled"
	default:
		return ""
	}
}

func isCodexLite(model string) bool {
	return slices.Contains([]string{"gpt-6.3-astra", "gpt-6.2-sol", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-sol", "gpt-6-luna"}, model)
}

func codexInput(messages []chatMessage) ([]map[string]any, error) {
	input := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case "system", "developer", "user", "assistant":
			role := message.Role
			if role == "system" {
				role = "developer"
			}
			content, err := codexMessageContent(message.Content, role)
			if err != nil {
				return nil, err
			}
			if len(content) > 0 {
				input = append(input, map[string]any{"type": "message", "role": role, "content": content})
			}
			if role != "assistant" && len(message.ToolCalls) != 0 {
				return nil, errors.New("Tool calls must be in an assistant message")
			}
			for _, call := range message.ToolCalls {
				if call.Type != "function" || call.ID == "" || call.Function.Name == "" {
					return nil, errors.New("Invalid function call in assistant message")
				}
				input = append(input, map[string]any{"type": "function_call", "call_id": call.ID,
					"name": call.Function.Name, "arguments": defaultToolArguments(call.Function.Arguments)})
			}
		case "tool":
			if message.ToolCallID == "" {
				return nil, errors.New("Tool messages require a tool_call_id and text content")
			}
			output, err := chatToolOutput(message.Content)
			if err != nil {
				return nil, err
			}
			input = append(input, map[string]any{"type": "function_call_output", "call_id": message.ToolCallID, "output": output})
		default:
			return nil, errors.New("Unsupported message role")
		}
	}
	if len(input) == 0 {
		return nil, errors.New("Messages contain no Codex input")
	}
	return input, nil
}

func defaultToolArguments(arguments string) string {
	if arguments == "" {
		return "{}"
	}
	return arguments
}

func chatToolOutput(content json.RawMessage) (string, error) {
	var text string
	if !bytes.Equal(content, []byte("null")) && json.Unmarshal(content, &text) == nil {
		return text, nil
	}
	var blocks []struct{ Type, Text string }
	if json.Unmarshal(content, &blocks) != nil || len(blocks) == 0 {
		return "", errors.New("Tool messages require text content")
	}
	var output strings.Builder
	for _, block := range blocks {
		if block.Type != "text" {
			return "", errors.New("Tool messages require text content")
		}
		output.WriteString(block.Text)
	}
	return output.String(), nil
}

func codexMessageContent(raw json.RawMessage, role string) ([]map[string]any, error) {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	kind := "input_text"
	if role == "assistant" {
		kind = "output_text"
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []map[string]any{{"type": kind, "text": text}}, nil
	}
	var blocks []struct {
		Type, Text, Refusal string
		Image               struct {
			URL, Detail string
		} `json:"image_url"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, errors.New("Invalid message content")
	}
	content := make([]map[string]any, 0, len(blocks))
	for _, block := range blocks {
		switch {
		case block.Type == "text":
			content = append(content, map[string]any{"type": kind, "text": block.Text})
		case block.Type == "image_url" && role == "user" && block.Image.URL != "":
			image := map[string]any{"type": "input_image", "image_url": block.Image.URL}
			if block.Image.Detail != "" {
				image["detail"] = block.Image.Detail
			}
			content = append(content, image)
		case block.Type == "refusal" && role == "assistant":
			content = append(content, map[string]any{"type": "refusal", "refusal": block.Refusal})
		default:
			return nil, errors.New("Unsupported message content type")
		}
	}
	return content, nil
}

func codexTextFormat(raw json.RawMessage) (map[string]any, error) {
	var format struct {
		Type   string
		Schema map[string]json.RawMessage `json:"json_schema"`
	}
	if err := json.Unmarshal(raw, &format); err != nil {
		return nil, errors.New("Invalid response_format")
	}
	switch format.Type {
	case "text", "json_object":
		return map[string]any{"type": format.Type}, nil
	case "json_schema":
		if format.Schema["schema"] == nil || format.Schema["name"] == nil {
			return nil, errors.New("Structured response_format requires a schema and name")
		}
		out := map[string]any{"type": "json_schema"}
		for _, field := range []string{"name", "description", "schema", "strict"} {
			if value := format.Schema[field]; value != nil {
				out[field] = value
			}
		}
		return out, nil
	default:
		return nil, errors.New("Unsupported response_format")
	}
}
