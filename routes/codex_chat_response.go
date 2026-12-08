package routes

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"irengrouter/gateway/database"
)

const maxTranslatedResponse = 32 << 20

type codexResponse struct {
	ID         string                  `json:"id"`
	CreatedAt  int64                   `json:"created_at"`
	Status     string                  `json:"status"`
	Output     []codexItem             `json:"output"`
	Usage      *upstreamTokens         `json:"usage"`
	Incomplete struct{ Reason string } `json:"incomplete_details"`
}

type codexItem struct {
	Type, Name, Arguments string
	CallID                string `json:"call_id"`
	Content               []struct{ Type, Text, Refusal string }
}

type codexEvent struct {
	Type        string
	Delta       string
	OutputIndex int `json:"output_index"`
	Item        codexItem
	Response    *codexResponse
}

type codexToolCall struct {
	index    int
	id, name string
	args     strings.Builder
}

type translatedChat struct {
	id, model             string
	created               int64
	text, refusal         strings.Builder
	tools                 map[int]*codexToolCall
	toolOrder             []*codexToolCall
	tokens                database.TokenCounts
	hasUsage, began, done bool
	finish                string
	emit                  func(map[string]any) error
}

func serveTranslatedChat(w http.ResponseWriter, response *http.Response, request []byte, model, provider string) (database.TokenCounts, error) {
	var opts struct {
		Stream        bool `json:"stream"`
		StreamOptions struct {
			IncludeUsage bool `json:"include_usage"`
		} `json:"stream_options"`
	}
	if err := json.Unmarshal(request, &opts); err != nil {
		return database.TokenCounts{}, err
	}
	chat := translatedChat{id: "chatcmpl-" + uuid.NewString(), model: model, created: time.Now().Unix(),
		tools: make(map[int]*codexToolCall), finish: "stop"}
	if opts.Stream {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no")
		chat.emit = func(message map[string]any) error {
			payload, err := json.Marshal(message)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
				return err
			}
			return http.NewResponseController(w).Flush()
		}
	}
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	body := bufio.NewReader(io.LimitReader(response.Body, maxTranslatedResponse))
	var err error
	// Responses Lite does not always declare a media type for SSE.
	events := mediaType == "text/event-stream"
	if mediaType == "" || mediaType == "text/plain" || mediaType == "application/octet-stream" {
		events = !startsWithJSON(body)
	}
	if provider == "claude" {
		err = chat.readClaude(body, events)
	} else if events {
		err = chat.readEvents(body, chat.codexEvent)
	} else {
		var final codexResponse
		if err = json.NewDecoder(body).Decode(&final); err == nil {
			if final.ID == "" && len(final.Output) == 0 {
				err = errors.New("invalid Codex response")
			} else {
				err = chat.complete(&final)
			}
		}
	}
	if err != nil {
		if opts.Stream {
			_ = chat.emit(map[string]any{"error": map[string]string{"type": "server_error", "message": "Upstream response ended before completion"}})
		} else {
			gatewayProtocolError(w, false, http.StatusBadGateway, "server_error", "upstream_error", "Upstream response ended before completion")
		}
		return chat.tokens, err
	}
	if opts.Stream {
		err = chat.chunk(map[string]any{}, chat.finish)
		if err == nil && opts.StreamOptions.IncludeUsage && chat.hasUsage {
			chunk := chat.envelope("chat.completion.chunk")
			chunk["choices"] = []any{}
			chunk["usage"] = chat.usage()
			err = chat.emit(chunk)
		}
		if err == nil {
			_, err = io.WriteString(w, "data: [DONE]\n\n")
		}
		if err == nil {
			err = http.NewResponseController(w).Flush()
		}
		return chat.tokens, err
	}
	result := chat.envelope("chat.completion")
	message := map[string]any{"role": "assistant", "content": chat.text.String()}
	if len(chat.toolOrder) != 0 {
		tools := make([]map[string]any, 0, len(chat.toolOrder))
		for _, tool := range chat.toolOrder {
			tools = append(tools, tool.message())
		}
		message["tool_calls"] = tools
		if chat.text.Len() == 0 {
			message["content"] = nil
		}
	}
	if chat.refusal.Len() != 0 {
		message["refusal"] = chat.refusal.String()
	}
	result["choices"] = []any{map[string]any{"index": 0, "message": message, "finish_reason": chat.finish}}
	if chat.hasUsage {
		result["usage"] = chat.usage()
	}
	writeGatewayJSON(w, http.StatusOK, result)
	return chat.tokens, nil
}

func startsWithJSON(body *bufio.Reader) bool {
	for {
		first, err := body.ReadByte()
		if err != nil {
			return false
		}
		switch first {
		case ' ', '\t', '\r', '\n':
			continue
		default:
			_ = body.UnreadByte()
			return first == '{'
		}
	}
}

func (c *translatedChat) envelope(object string) map[string]any {
	return map[string]any{"id": c.id, "object": object, "created": c.created, "model": c.model}
}

func (c *translatedChat) usage() map[string]any {
	return map[string]any{
		"prompt_tokens": c.tokens.PromptTokens, "completion_tokens": c.tokens.CompletionTokens,
		"total_tokens":          c.tokens.PromptTokens + c.tokens.CompletionTokens,
		"prompt_tokens_details": map[string]int64{"cached_tokens": c.tokens.CachedTokens},
	}
}

func (c *translatedChat) chunk(delta map[string]any, finish any) error {
	if c.emit == nil {
		return nil
	}
	result := c.envelope("chat.completion.chunk")
	result["choices"] = []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}
	return c.emit(result)
}

func (c *translatedChat) begin(id string, created int64) error {
	if c.began {
		return nil
	}
	c.began = true
	if id != "" {
		c.id = "chatcmpl-" + strings.TrimPrefix(strings.TrimPrefix(id, "resp_"), "msg_")
	}
	if created != 0 {
		c.created = created
	}
	return c.chunk(map[string]any{"role": "assistant", "content": ""}, nil)
}

func (c *translatedChat) readEvents(body io.Reader, handle func([]byte) error) error {
	scan := bufio.NewScanner(body)
	scan.Buffer(make([]byte, 4096), 4<<20)
	var data bytes.Buffer
	for scan.Scan() {
		line := scan.Bytes()
		if len(line) == 0 {
			if err := handle(data.Bytes()); err != nil {
				return err
			}
			if c.done {
				return nil
			}
			data.Reset()
			continue
		}
		if payload, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if data.Len()+len(payload) > 4<<20 {
				return errors.New("upstream event exceeds size limit")
			}
			data.Write(bytes.TrimPrefix(payload, []byte(" ")))
			data.WriteByte('\n')
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if err := handle(data.Bytes()); err != nil {
		return err
	}
	if !c.done {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (c *translatedChat) codexEvent(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("[DONE]")) {
		return nil
	}
	var event codexEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return err
	}
	switch event.Type {
	case "error", "response.failed":
		return errors.New("Codex reported an unsuccessful response")
	case "response.completed", "response.done", "response.incomplete":
		if event.Response == nil {
			return io.ErrUnexpectedEOF
		}
		if event.Type == "response.incomplete" && event.Response.Status == "" {
			event.Response.Status = "incomplete"
		}
		return c.complete(event.Response)
	case "response.created":
		if event.Response == nil {
			return c.begin("", 0)
		}
		return c.begin(event.Response.ID, event.Response.CreatedAt)
	case "response.output_text.delta", "response.refusal.delta":
		if err := c.begin("", 0); err != nil {
			return err
		}
		field := "content"
		builder := &c.text
		if event.Type == "response.refusal.delta" {
			field, builder = "refusal", &c.refusal
		}
		builder.WriteString(event.Delta)
		return c.chunk(map[string]any{field: event.Delta}, nil)
	case "response.output_item.added", "response.output_item.done":
		if event.Item.Type == "function_call" {
			return c.tool(event.OutputIndex, event.Item.CallID, event.Item.Name, event.Item.Arguments)
		}
	case "response.function_call_arguments.delta":
		tool := c.tools[event.OutputIndex]
		if tool == nil {
			return errors.New("Codex tool argument arrived before its function call")
		}
		return c.toolArguments(tool, event.Delta)
	}
	return nil
}

func (c *translatedChat) tool(outputIndex int, id, name, arguments string) error {
	if err := c.begin("", 0); err != nil {
		return err
	}
	tool := c.tools[outputIndex]
	if tool == nil {
		if id == "" || name == "" {
			return errors.New("upstream returned an incomplete function call")
		}
		tool = &codexToolCall{index: len(c.toolOrder), id: id, name: name}
		c.tools[outputIndex] = tool
		c.toolOrder = append(c.toolOrder, tool)
		tool.args.WriteString(arguments)
		chunk := tool.message()
		chunk["index"] = tool.index
		return c.chunk(map[string]any{"tool_calls": []any{chunk}}, nil)
	}
	if remaining, ok := strings.CutPrefix(arguments, tool.args.String()); ok && remaining != "" {
		return c.toolArguments(tool, remaining)
	}
	return nil
}

func (tool *codexToolCall) message() map[string]any {
	return map[string]any{"id": tool.id, "type": "function", "function": map[string]string{
		"name": tool.name, "arguments": tool.args.String(),
	}}
}

func (c *translatedChat) toolArguments(tool *codexToolCall, delta string) error {
	tool.args.WriteString(delta)
	return c.chunk(map[string]any{"tool_calls": []any{map[string]any{
		"index": tool.index, "function": map[string]string{"arguments": delta},
	}}}, nil)
}

func (c *translatedChat) complete(response *codexResponse) error {
	if response.Status == "failed" || response.Status == "cancelled" {
		return errors.New("Codex reported an unsuccessful response")
	}
	if err := c.begin(response.ID, response.CreatedAt); err != nil {
		return err
	}
	addText, addRefusal := c.text.Len() == 0, c.refusal.Len() == 0
	for i, item := range response.Output {
		if item.Type == "function_call" {
			if err := c.tool(i, item.CallID, item.Name, item.Arguments); err != nil {
				return err
			}
		}
		for _, content := range item.Content {
			switch {
			case addText && content.Type == "output_text":
				c.text.WriteString(content.Text)
				if err := c.chunk(map[string]any{"content": content.Text}, nil); err != nil {
					return err
				}
			case addRefusal && content.Type == "refusal":
				c.refusal.WriteString(content.Refusal)
				if err := c.chunk(map[string]any{"refusal": content.Refusal}, nil); err != nil {
					return err
				}
			}
		}
	}
	if u := response.Usage; u != nil {
		c.hasUsage = true
		c.tokens = database.TokenCounts{PromptTokens: u.InputTokens, CompletionTokens: u.OutputTokens, CachedTokens: u.InputDetails.Cached}
	}
	switch {
	case response.Incomplete.Reason == "content_filter":
		c.finish = "content_filter"
	case response.Status == "incomplete":
		c.finish = "length"
	case len(c.toolOrder) != 0:
		c.finish = "tool_calls"
	}
	c.done = true
	return nil
}
