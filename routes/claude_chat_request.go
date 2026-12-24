package routes

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

type claudeTurn struct {
	Role    string           `json:"role"`
	Content []map[string]any `json:"content"`
}

// Chat clients routinely send options that newer Claude models answer with a 400.
var (
	// Claude 4.7 and later take no sampling parameters.
	reClaudeFixedSampling = regexp.MustCompile(`claude-[a-z]+-(4-[7-9]|[5-9])(-|$)`)
	// These models cannot be forced to call a tool.
	reClaudeNoForcedTool = regexp.MustCompile(`claude-((opus|sonnet)-5-[56]|(fable|mythos)-5-[12])(-|$)`)
)

func translateClaudeChatRequest(body []byte) ([]byte, error) {
	var chat struct {
		Model               string                `json:"model"`
		Stream              bool                  `json:"stream"`
		N                   *int                  `json:"n"`
		Messages            []chatMessage         `json:"messages"`
		MaxTokens           int                   `json:"max_tokens"`
		MaxCompletionTokens int                   `json:"max_completion_tokens"`
		Temperature         *float64              `json:"temperature"`
		TopP                *float64              `json:"top_p"`
		Stop                json.RawMessage       `json:"stop"`
		Tools               []chatTool            `json:"tools"`
		ToolChoice          json.RawMessage       `json:"tool_choice"`
		ParallelToolCalls   *bool                 `json:"parallel_tool_calls"`
		ResponseFormat      struct{ Type string } `json:"response_format"`
	}
	if err := json.Unmarshal(body, &chat); err != nil {
		return nil, &chatTranslationInputError{"Invalid Chat Completions request"}
	}
	if chat.N != nil && *chat.N != 1 {
		return nil, &chatTranslationInputError{"Claude Chat Completions supports n=1"}
	}
	if chat.ResponseFormat.Type != "" && chat.ResponseFormat.Type != "text" {
		return nil, &chatTranslationInputError{"Structured response_format is unavailable on the Claude chat route"}
	}
	system, messages, err := claudeChatTurns(chat.Messages)
	if err != nil {
		return nil, &chatTranslationInputError{err.Error()}
	}
	maxTokens := cmp.Or(chat.MaxCompletionTokens, chat.MaxTokens, 4096)
	if maxTokens < 1 {
		return nil, &chatTranslationInputError{"Claude requires a positive token limit"}
	}
	result := map[string]any{"model": chat.Model, "messages": messages, "stream": chat.Stream, "max_tokens": maxTokens}
	if len(system) != 0 {
		result["system"] = system
	}
	sampling := !reClaudeFixedSampling.MatchString(chat.Model)
	if chat.Temperature != nil && sampling {
		result["temperature"] = *chat.Temperature
	}
	if chat.TopP != nil && sampling {
		result["top_p"] = *chat.TopP
	}
	if len(chat.Stop) != 0 && !bytes.Equal(chat.Stop, []byte("null")) {
		var stop []string
		if json.Unmarshal(chat.Stop, &stop) != nil {
			var single string
			if json.Unmarshal(chat.Stop, &single) != nil {
				return nil, &chatTranslationInputError{"Invalid stop sequence"}
			}
			stop = []string{single}
		}
		if len(stop) != 0 {
			result["stop_sequences"] = stop
		}
	}
	if len(chat.Tools) != 0 {
		tools := make([]map[string]any, 0, len(chat.Tools))
		for _, entry := range chat.Tools {
			if entry.Type != "function" || entry.Function.Name == "" {
				return nil, &chatTranslationInputError{"Claude Chat Completions supports named function tools"}
			}
			schema := entry.Function.Parameters
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object"}`)
			}
			tool := map[string]any{"name": entry.Function.Name, "input_schema": schema}
			if entry.Function.Description != "" {
				tool["description"] = entry.Function.Description
			}
			if entry.Function.Strict != nil {
				tool["strict"] = *entry.Function.Strict
			}
			tools = append(tools, tool)
		}
		result["tools"] = tools
		choice, err := claudeToolChoice(chat.ToolChoice, chat.ParallelToolCalls)
		if err != nil {
			return nil, &chatTranslationInputError{err.Error()}
		}
		if reClaudeNoForcedTool.MatchString(chat.Model) && (choice["type"] == "any" || choice["type"] == "tool") {
			choice["type"] = "auto"
			delete(choice, "name")
		}
		if choice != nil {
			result["tool_choice"] = choice
		}
	}
	return json.Marshal(result)
}

func claudeChatTurns(messages []chatMessage) ([]map[string]any, []claudeTurn, error) {
	var system []map[string]any
	var turns []claudeTurn
	for _, msg := range messages {
		var role string
		var blocks []map[string]any
		switch msg.Role {
		case "system", "developer":
			content, err := claudeChatContent(msg.Content, false)
			if err != nil {
				return nil, nil, err
			}
			system = append(system, content...)
			continue
		case "assistant", "user":
			role = msg.Role
			var err error
			blocks, err = claudeChatContent(msg.Content, role == "user")
			if err != nil {
				return nil, nil, err
			}
			if role != "assistant" && len(msg.ToolCalls) > 0 {
				return nil, nil, errors.New("Tool calls must be in an assistant message")
			}
			for _, tc := range msg.ToolCalls {
				var arguments map[string]json.RawMessage
				if tc.Type != "function" || tc.ID == "" || tc.Function.Name == "" ||
					json.Unmarshal([]byte(defaultToolArguments(tc.Function.Arguments)), &arguments) != nil || arguments == nil {
					return nil, nil, errors.New("Claude requires function calls with JSON object arguments")
				}
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Function.Name, "input": arguments})
			}
		case "tool":
			role = "user"
			if msg.ToolCallID == "" {
				return nil, nil, errors.New("Tool messages require a tool_call_id")
			}
			output, err := chatToolOutput(msg.Content)
			if err != nil {
				return nil, nil, err
			}
			blocks = []map[string]any{{"type": "tool_result", "tool_use_id": msg.ToolCallID, "content": output}}
		default:
			return nil, nil, errors.New("Unsupported message role")
		}
		if len(blocks) == 0 {
			continue
		}
		if len(turns) > 0 && turns[len(turns)-1].Role == role {
			turns[len(turns)-1].Content = append(turns[len(turns)-1].Content, blocks...)
		} else {
			turns = append(turns, claudeTurn{Role: role, Content: blocks})
		}
	}
	if len(turns) == 0 {
		return nil, nil, errors.New("At least one conversation message is required")
	}
	return system, turns, nil
}

func claudeChatContent(content json.RawMessage, allowImages bool) ([]map[string]any, error) {
	if len(content) == 0 || bytes.Equal(content, []byte("null")) {
		return nil, nil
	}
	var text string
	if json.Unmarshal(content, &text) == nil {
		if text == "" {
			return nil, nil
		}
		return []map[string]any{{"type": "text", "text": text}}, nil
	}
	var parts []struct {
		Type, Text string
		Image      struct{ URL string } `json:"image_url"`
	}
	if json.Unmarshal(content, &parts) != nil {
		return nil, errors.New("Invalid message content")
	}
	blocks := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		switch {
		case part.Type == "text":
			if part.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
			}
		case allowImages && part.Type == "image_url" && part.Image.URL != "":
			source := map[string]string{"type": "url", "url": part.Image.URL}
			if data, ok := strings.CutPrefix(part.Image.URL, "data:"); ok {
				mime, image, ok := strings.Cut(data, ";base64,")
				if !ok || !strings.HasPrefix(mime, "image/") || image == "" {
					return nil, errors.New("Invalid image data URL")
				}
				source = map[string]string{"type": "base64", "media_type": mime, "data": image}
			}
			blocks = append(blocks, map[string]any{"type": "image", "source": source})
		default:
			return nil, errors.New("Unsupported message content type")
		}
	}
	return blocks, nil
}

func claudeToolChoice(raw json.RawMessage, parallel *bool) (map[string]any, error) {
	var choice map[string]any
	if len(raw) != 0 && !bytes.Equal(raw, []byte("null")) {
		var value string
		if json.Unmarshal(raw, &value) == nil {
			switch value {
			case "auto", "none":
				choice = map[string]any{"type": value}
			case "required":
				choice = map[string]any{"type": "any"}
			default:
				return nil, errors.New("Unsupported tool_choice")
			}
		} else {
			var named chatTool
			if json.Unmarshal(raw, &named) != nil || named.Type != "function" || named.Function.Name == "" {
				return nil, errors.New("Unsupported tool_choice")
			}
			choice = map[string]any{"type": "tool", "name": named.Function.Name}
		}
	}
	if parallel != nil && !*parallel {
		if choice == nil {
			choice = map[string]any{"type": "auto"}
		}
		if choice["type"] != "none" {
			choice["disable_parallel_tool_use"] = true
		}
	}
	return choice, nil
}
