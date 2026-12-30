package routes

// Bridges let Anthropic Messages and OpenAI Responses clients use a model that speaks
// another API. Requests and responses pivot through Chat Completions, as in Bun.

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type bridge struct {
	path   string // the client's API: "/messages" or "/responses"
	stream bool
	custom map[string]bool // Responses freeform tools, which Chat can only express as functions
	names  map[string]toolName
}

// toolName is a Responses tool that belongs to a namespace, which Chat has no way to express.
type toolName struct{ namespace, name string }

var reToolNameChar = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// flatName gives a namespaced tool one name that is stable across turns and fits every provider's limit.
func flatName(namespace, name string) string {
	if namespace == "" {
		return name
	}
	label := reToolNameChar.ReplaceAllString(name, "_")
	sum := sha256.Sum256([]byte(namespace + "\x00" + name))
	return fmt.Sprintf("ns_%s_%x", label[:min(len(label), 28)], sum[:12])
}

type responsesTool struct {
	Type, Name, Description string
	Parameters              json.RawMessage
	Strict                  *bool
	Tools                   []responsesTool // members of a namespace
}

func canBridge(path string) bool { return path == "/messages" || path == "/responses" }

func (b *bridge) request(body []byte) ([]byte, error) {
	var chat map[string]any
	var err error
	if b.path == "/messages" {
		chat, err = b.fromMessages(body)
	} else {
		chat, err = b.fromResponses(body)
	}
	if err != nil {
		return nil, err
	}
	chat["stream"] = b.stream
	if b.stream {
		chat["stream_options"] = map[string]bool{"include_usage": true}
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(chat); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type contentBlock struct {
	Type, Text, Name, ID string
	Input, Content       json.RawMessage
	ToolUseID            string `json:"tool_use_id"`
	Source               struct {
		Type, Data, URL string
		MediaType       string `json:"media_type"`
	}
}

// blocks accepts either a plain string or a list of content blocks.
func blocks(raw json.RawMessage) ([]contentBlock, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []contentBlock{{Type: "text", Text: text}}, nil
	}
	var list []contentBlock
	if json.Unmarshal(raw, &list) != nil {
		return nil, &chatTranslationInputError{"Invalid message content"}
	}
	return list, nil
}

func joinedText(list []contentBlock) string {
	var parts []string
	for _, block := range list {
		if block.Text != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// chatContent collapses a single text part to a string, which more providers accept.
func chatContent(parts []map[string]any) any {
	if len(parts) == 1 && parts[0]["type"] == "text" {
		return parts[0]["text"]
	}
	return parts
}

func functionCall(id, name, arguments string) map[string]any {
	return map[string]any{"id": id, "type": "function",
		"function": map[string]string{"name": name, "arguments": defaultToolArguments(arguments)}}
}

func (b *bridge) fromMessages(body []byte) (map[string]any, error) {
	var request struct {
		Model    string
		System   json.RawMessage
		Messages []struct {
			Role    string
			Content json.RawMessage
		}
		MaxTokens     *int                    `json:"max_tokens"`
		Temperature   *float64                `json:"temperature"`
		TopP          *float64                `json:"top_p"`
		StopSequences []string                `json:"stop_sequences"`
		Reasoning     string                  `json:"reasoning_effort"`
		OutputConfig  struct{ Effort string } `json:"output_config"`
		Tools         []struct {
			Name, Description string
			InputSchema       json.RawMessage `json:"input_schema"`
		}
		ToolChoice *struct {
			Type, Name      string
			DisableParallel bool `json:"disable_parallel_tool_use"`
		} `json:"tool_choice"`
	}
	if json.Unmarshal(body, &request) != nil {
		return nil, &chatTranslationInputError{"Invalid Messages request"}
	}
	var messages []map[string]any
	system, err := blocks(request.System)
	if err != nil {
		return nil, err
	}
	if text := joinedText(system); text != "" {
		messages = append(messages, map[string]any{"role": "system", "content": text})
	}
	for _, message := range request.Messages {
		list, err := blocks(message.Content)
		if err != nil {
			return nil, err
		}
		var parts, calls []map[string]any
		for _, block := range list {
			switch block.Type {
			case "text":
				parts = append(parts, map[string]any{"type": "text", "text": block.Text})
			case "image":
				url := block.Source.URL
				if block.Source.Type == "base64" {
					url = "data:" + block.Source.MediaType + ";base64," + block.Source.Data
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": url}})
			case "tool_use":
				calls = append(calls, functionCall(block.ID, block.Name, string(block.Input)))
			case "tool_result":
				// Tool replies must directly follow the assistant's calls, ahead of other user content.
				result, err := blocks(block.Content)
				if err != nil {
					return nil, err
				}
				messages = append(messages, map[string]any{"role": "tool", "tool_call_id": block.ToolUseID, "content": joinedText(result)})
				for _, inner := range result {
					if inner.Type == "image" {
						return nil, &chatTranslationInputError{"Images in tool results are unavailable on this model"}
					}
				}
			case "thinking", "redacted_thinking":
			default:
				return nil, &chatTranslationInputError{"Unsupported content block: " + block.Type}
			}
		}
		if len(parts) == 0 && len(calls) == 0 {
			continue
		}
		next := map[string]any{"role": message.Role, "content": nil}
		if len(parts) != 0 {
			next["content"] = chatContent(parts)
		}
		if len(calls) != 0 {
			next["tool_calls"] = calls
		}
		messages = append(messages, next)
	}
	chat := map[string]any{"model": request.Model, "messages": messages}
	if request.MaxTokens != nil {
		chat["max_tokens"] = *request.MaxTokens
	}
	if request.Temperature != nil {
		chat["temperature"] = *request.Temperature
	}
	if request.TopP != nil {
		chat["top_p"] = *request.TopP
	}
	if len(request.StopSequences) != 0 {
		chat["stop"] = request.StopSequences
	}
	if effort := cmpEffort(request.Reasoning, request.OutputConfig.Effort); effort != "" {
		chat["reasoning_effort"] = effort
	}
	var tools []map[string]any
	for _, tool := range request.Tools {
		// Anthropic's hosted tools have no schema and cannot run elsewhere.
		if len(tool.InputSchema) == 0 {
			continue
		}
		tools = append(tools, map[string]any{"type": "function", "function": map[string]any{
			"name": tool.Name, "description": tool.Description, "parameters": tool.InputSchema}})
	}
	if len(tools) != 0 {
		chat["tools"] = tools
		if choice := request.ToolChoice; choice != nil {
			switch choice.Type {
			case "any":
				chat["tool_choice"] = "required"
			case "tool":
				chat["tool_choice"] = map[string]any{"type": "function", "function": map[string]string{"name": choice.Name}}
			default:
				chat["tool_choice"] = choice.Type
			}
			if choice.DisableParallel {
				chat["parallel_tool_calls"] = false
			}
		}
	}
	return chat, nil
}

func cmpEffort(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (b *bridge) fromResponses(body []byte) (map[string]any, error) {
	var request struct {
		Model, Instructions string
		Input               json.RawMessage
		MaxOutputTokens     *int     `json:"max_output_tokens"`
		Temperature         *float64 `json:"temperature"`
		TopP                *float64 `json:"top_p"`
		ParallelToolCalls   *bool    `json:"parallel_tool_calls"`
		Reasoning           struct{ Effort string }
		ToolChoice          json.RawMessage `json:"tool_choice"`
		PreviousResponseID  string          `json:"previous_response_id"`
		Tools               []responsesTool
	}
	if json.Unmarshal(body, &request) != nil {
		return nil, &chatTranslationInputError{"Invalid Responses request"}
	}
	if request.PreviousResponseID != "" {
		return nil, &chatTranslationInputError{"previous_response_id is unavailable on this model; send the full input"}
	}
	type item struct {
		Type, Role, Name, Namespace, Arguments string
		CallID                                 string `json:"call_id"`
		Content, Output                        json.RawMessage
		Input                                  string
		Tools                                  []responsesTool
	}
	var items []item
	var prompt string
	if json.Unmarshal(request.Input, &prompt) == nil {
		quoted, _ := json.Marshal(prompt)
		items = []item{{Type: "message", Role: "user", Content: quoted}}
	} else if json.Unmarshal(request.Input, &items) != nil {
		return nil, &chatTranslationInputError{"Invalid input"}
	}
	var messages []map[string]any
	if request.Instructions != "" {
		messages = append(messages, map[string]any{"role": "system", "content": request.Instructions})
	}
	addCall := func(call map[string]any) {
		if last := len(messages) - 1; last >= 0 && messages[last]["role"] == "assistant" {
			calls, _ := messages[last]["tool_calls"].([]map[string]any)
			messages[last]["tool_calls"] = append(calls, call)
			return
		}
		messages = append(messages, map[string]any{"role": "assistant", "content": nil, "tool_calls": []map[string]any{call}})
	}
	for _, entry := range items {
		switch entry.Type {
		case "", "message":
			var text string
			var parts []map[string]any
			if json.Unmarshal(entry.Content, &text) == nil {
				parts = []map[string]any{{"type": "text", "text": text}}
			} else {
				var list []struct {
					Type, Text, Refusal string
					ImageURL            string `json:"image_url"`
				}
				if json.Unmarshal(entry.Content, &list) != nil {
					return nil, &chatTranslationInputError{"Invalid message content"}
				}
				for _, part := range list {
					switch part.Type {
					case "input_text", "output_text", "text":
						parts = append(parts, map[string]any{"type": "text", "text": part.Text})
					case "refusal":
						parts = append(parts, map[string]any{"type": "text", "text": part.Refusal})
					case "input_image":
						parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": part.ImageURL}})
					default:
						return nil, &chatTranslationInputError{"Unsupported content part: " + part.Type}
					}
				}
			}
			// Many Chat Completions providers reject the developer role.
			if entry.Role == "developer" {
				entry.Role = "system"
			}
			if len(parts) != 0 {
				messages = append(messages, map[string]any{"role": entry.Role, "content": chatContent(parts)})
			}
		case "function_call":
			addCall(functionCall(entry.CallID, flatName(entry.Namespace, entry.Name), entry.Arguments))
		case "custom_tool_call":
			arguments, _ := json.Marshal(map[string]string{"input": entry.Input})
			addCall(functionCall(entry.CallID, flatName(entry.Namespace, entry.Name), string(arguments)))
		case "function_call_output", "custom_tool_call_output":
			var output string
			if json.Unmarshal(entry.Output, &output) != nil {
				list, err := blocks(entry.Output)
				if err != nil {
					return nil, err
				}
				output = joinedText(list)
			}
			messages = append(messages, map[string]any{"role": "tool", "tool_call_id": entry.CallID, "content": output})
		case "additional_tools":
			request.Tools = append(request.Tools, entry.Tools...)
		case "reasoning":
		default:
			return nil, &chatTranslationInputError{"Unsupported input item: " + entry.Type}
		}
	}
	chat := map[string]any{"model": request.Model, "messages": messages}
	if request.MaxOutputTokens != nil {
		chat["max_tokens"] = *request.MaxOutputTokens
	}
	if request.Temperature != nil {
		chat["temperature"] = *request.Temperature
	}
	if request.TopP != nil {
		chat["top_p"] = *request.TopP
	}
	if request.Reasoning.Effort != "" {
		chat["reasoning_effort"] = request.Reasoning.Effort
	}
	var tools []map[string]any
	seen := map[string]bool{}
	addTool := func(namespace string, tool responsesTool) {
		name := flatName(namespace, tool.Name)
		if seen[name] {
			return
		}
		function := map[string]any{"name": name, "description": tool.Description}
		switch {
		case tool.Type == "custom" && tool.Name != "":
			b.custom[name] = true
			function["parameters"] = json.RawMessage(`{"type":"object","properties":{"input":{"type":"string","description":"Raw freeform input for this custom tool"}},"required":["input"]}`)
		case tool.Type == "function" && tool.Name != "":
			if len(tool.Parameters) != 0 {
				function["parameters"] = tool.Parameters
			}
			if tool.Strict != nil {
				function["strict"] = *tool.Strict
			}
		default:
			// Hosted tools run only on OpenAI.
			return
		}
		seen[name] = true
		if namespace != "" {
			b.names[name] = toolName{namespace, tool.Name}
		}
		tools = append(tools, map[string]any{"type": "function", "function": function})
	}
	for _, tool := range request.Tools {
		if tool.Type != "namespace" {
			addTool("", tool)
			continue
		}
		for _, member := range tool.Tools {
			member.Description = strings.TrimSpace(tool.Description + "\n\n" + member.Description)
			addTool(tool.Name, member)
		}
	}
	if len(tools) != 0 {
		chat["tools"] = tools
		var choice string
		var named struct{ Type, Name, Namespace string }
		if json.Unmarshal(request.ToolChoice, &choice) == nil && choice != "" {
			chat["tool_choice"] = choice
		} else if json.Unmarshal(request.ToolChoice, &named) == nil && named.Name != "" {
			chat["tool_choice"] = map[string]any{"type": "function", "function": map[string]string{"name": flatName(named.Namespace, named.Name)}}
		}
		if request.ParallelToolCalls != nil {
			chat["parallel_tool_calls"] = *request.ParallelToolCalls
		}
	}
	return chat, nil
}
