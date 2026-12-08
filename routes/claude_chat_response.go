package routes

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

func writeClaudeOpenAIError(w http.ResponseWriter, response *http.Response) {
	var payload struct {
		Error struct {
			Type, Message string
			Details       struct {
				Code string `json:"error_code"`
			}
		}
	}
	_ = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&payload)
	kind, message := payload.Error.Type, payload.Error.Message
	if kind == "" {
		switch response.StatusCode {
		case http.StatusUnauthorized:
			kind = "authentication_error"
		case http.StatusTooManyRequests:
			kind = "rate_limit_error"
		default:
			kind = "upstream_error"
		}
	}
	if message == "" {
		message = "Claude upstream returned " + response.Status
	}
	code := payload.Error.Details.Code
	if code == "" {
		code = kind
	}
	gatewayProtocolError(w, false, response.StatusCode, kind, code, message)
}

type claudeContentBlock struct {
	Type, ID, Name, Text string
	Input                json.RawMessage
}

type claudeMessage struct {
	ID         string
	Content    []claudeContentBlock
	StopReason string `json:"stop_reason"`
	Usage      *upstreamTokens
}

func (c *translatedChat) readClaude(body io.Reader, events bool) error {
	if events {
		return c.readEvents(body, c.claudeEvent)
	}
	var message claudeMessage
	if err := json.NewDecoder(body).Decode(&message); err != nil {
		return err
	}
	if message.ID == "" {
		return errors.New("invalid Claude message")
	}
	if err := c.begin(message.ID, 0); err != nil {
		return err
	}
	for i, block := range message.Content {
		if err := c.claudeBlock(i, block, false); err != nil {
			return err
		}
	}
	c.claudeUsage(message.Usage)
	c.finish = claudeFinishReason(message.StopReason)
	c.done = true
	return nil
}

func (c *translatedChat) claudeEvent(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("[DONE]")) {
		return nil
	}
	var event struct {
		Type         string
		Index        int
		Message      claudeMessage
		ContentBlock claudeContentBlock `json:"content_block"`
		Delta        struct {
			Type, Text  string
			PartialJSON string `json:"partial_json"`
			StopReason  string `json:"stop_reason"`
		}
		Usage *upstreamTokens
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return err
	}
	switch event.Type {
	case "error":
		return errors.New("Claude reported an unsuccessful response")
	case "message_start":
		c.claudeUsage(event.Message.Usage)
		return c.begin(event.Message.ID, 0)
	case "content_block_start":
		return c.claudeBlock(event.Index, event.ContentBlock, true)
	case "content_block_delta":
		switch event.Delta.Type {
		case "text_delta":
			return c.claudeText(event.Delta.Text)
		case "input_json_delta":
			tool := c.tools[event.Index]
			if tool == nil {
				return errors.New("Claude tool argument arrived before its function call")
			}
			return c.toolArguments(tool, event.Delta.PartialJSON)
		}
	case "content_block_stop":
		if tool := c.tools[event.Index]; tool != nil && tool.args.Len() == 0 {
			return c.toolArguments(tool, "{}")
		}
	case "message_delta":
		c.claudeUsage(event.Usage)
		if event.Delta.StopReason != "" {
			c.finish = claudeFinishReason(event.Delta.StopReason)
		}
	case "message_stop":
		if !c.began {
			return errors.New("Claude stream ended without a message")
		}
		c.done = true
	}
	return nil
}

func (c *translatedChat) claudeBlock(index int, block claudeContentBlock, stream bool) error {
	switch block.Type {
	case "text":
		return c.claudeText(block.Text)
	case "tool_use":
		var compact bytes.Buffer
		if len(block.Input) != 0 {
			if err := json.Compact(&compact, block.Input); err != nil {
				return err
			}
		}
		args := compact.String()
		if stream && args == "{}" {
			args = ""
		} else if !stream {
			args = defaultToolArguments(args)
		}
		return c.tool(index, block.ID, block.Name, args)
	default:
		return nil
	}
}

func (c *translatedChat) claudeText(text string) error {
	if text == "" {
		return nil
	}
	if err := c.begin("", 0); err != nil {
		return err
	}
	c.text.WriteString(text)
	return c.chunk(map[string]any{"content": text}, nil)
}

func (c *translatedChat) claudeUsage(usage *upstreamTokens) {
	if usage == nil {
		return
	}
	c.hasUsage = true
	c.tokens.PromptTokens = max(c.tokens.PromptTokens, max(0, usage.InputTokens)+max(0, usage.CacheCreationTokens)+max(0, usage.CacheReadTokens))
	c.tokens.CompletionTokens = max(c.tokens.CompletionTokens, usage.OutputTokens)
	c.tokens.CachedTokens = max(c.tokens.CachedTokens, usage.CacheReadTokens)
}

func claudeFinishReason(reason string) string {
	switch reason {
	case "tool_use":
		return "tool_calls"
	case "max_tokens", "model_context_window_exceeded":
		return "length"
	case "refusal":
		return "content_filter"
	default:
		return "stop"
	}
}
