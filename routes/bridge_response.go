package routes

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"irengrouter/gateway/database"
)

var errIncompleteChat = errors.New("upstream response ended before completion")

type chatReply struct {
	text, finish string
	tools        []*codexToolCall
	byIndex      map[int]*codexToolCall
	usage        *upstreamTokens
}

type chatChoice struct {
	Message, Delta struct {
		Content, Refusal string
		ToolCalls        []struct {
			Index    int
			ID       string
			Function struct{ Name, Arguments string }
		} `json:"tool_calls"`
	}
	FinishReason string `json:"finish_reason"`
}

// add merges one completion or stream chunk and returns the new text.
func (reply *chatReply) add(data []byte) (string, error) {
	var chunk struct {
		Error   json.RawMessage
		Choices []chatChoice
		Usage   *upstreamTokens
	}
	if err := json.Unmarshal(data, &chunk); err != nil {
		return "", err
	}
	if len(chunk.Error) != 0 && string(chunk.Error) != "null" {
		return "", errIncompleteChat
	}
	if chunk.Usage != nil {
		reply.usage = chunk.Usage
	}
	if len(chunk.Choices) == 0 {
		return "", nil
	}
	choice := chunk.Choices[0]
	delta := choice.Delta
	if delta.Content == "" && delta.Refusal == "" && len(delta.ToolCalls) == 0 {
		delta = choice.Message
	}
	for position, call := range delta.ToolCalls {
		index := call.Index
		if len(choice.Message.ToolCalls) != 0 {
			index = position // complete messages carry no index
		}
		tool := reply.byIndex[index]
		if tool == nil {
			tool = &codexToolCall{id: call.ID, name: call.Function.Name}
			if tool.id == "" {
				tool.id = "call_" + uuid.NewString()
			}
			reply.byIndex[index] = tool
			reply.tools = append(reply.tools, tool)
		}
		tool.args.WriteString(call.Function.Arguments)
	}
	if choice.FinishReason != "" {
		reply.finish = choice.FinishReason
	}
	text := delta.Content + delta.Refusal
	reply.text += text
	return text, nil
}

func (reply *chatReply) tokens() database.TokenCounts {
	u := reply.usage
	if u == nil {
		return database.TokenCounts{}
	}
	return database.TokenCounts{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, CachedTokens: u.PromptDetails.Cached}
}

// read consumes a Chat Completions response, streamed or not.
func (reply *chatReply) read(body io.Reader, onText func(string) error, keepAlive func() error) error {
	reader := bufio.NewReader(io.LimitReader(body, maxTranslatedResponse))
	if startsWithJSON(reader) {
		data, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		text, err := reply.add(data)
		if err == nil && reply.finish == "" {
			err = errIncompleteChat
		}
		if err == nil && text != "" {
			err = onText(text)
		}
		return err
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	for scanner.Scan() {
		data, ok := bytes.CutPrefix(scanner.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		data = bytes.TrimSpace(data)
		if string(data) == "[DONE]" {
			break
		}
		text, err := reply.add(data)
		if err != nil {
			return err
		}
		if text != "" {
			err = onText(text)
		} else {
			err = keepAlive()
		}
		if err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if reply.finish == "" {
		return errIncompleteChat
	}
	return nil
}

// serve writes the Chat Completions response in the client's own API.
func (b *bridge) serve(w http.ResponseWriter, body io.Reader, model string) (database.TokenCounts, error) {
	reply := &chatReply{byIndex: map[int]*codexToolCall{}}
	var writer bridgeWriter
	if b.path == "/messages" {
		writer = &messagesWriter{model: model, id: "msg_" + uuid.NewString()}
	} else {
		writer = &responsesWriter{model: model, id: "resp_" + uuid.NewString(), custom: b.custom, names: b.names, created: time.Now().Unix()}
	}
	ignore := func(string) error { return nil }
	if !b.stream {
		if err := reply.read(body, ignore, func() error { return nil }); err != nil {
			gatewayProtocolError(w, b.path == "/messages", http.StatusBadGateway, "server_error", "upstream_error", "Upstream response ended before completion")
			return reply.tokens(), err
		}
		writeGatewayJSON(w, http.StatusOK, writer.result(reply))
		return reply.tokens(), nil
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	var writeErr error
	writer.output(func(event string, payload map[string]any) {
		if writeErr != nil {
			return
		}
		payload["type"] = event
		data, err := json.Marshal(payload)
		if err == nil {
			_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
		}
		if err == nil {
			err = controller.Flush()
		}
		writeErr = err
	})
	writer.start()
	last := time.Now()
	err := reply.read(body, func(text string) error {
		last = time.Now()
		writer.text(text)
		return writeErr
	}, func() error {
		// Tool arguments are sent once complete, so keep idle proxies from giving up meanwhile.
		if time.Since(last) < 10*time.Second {
			return writeErr
		}
		last = time.Now()
		if _, err := io.WriteString(w, ": keep-alive\n\n"); err != nil {
			return err
		}
		return controller.Flush()
	})
	if err != nil {
		writer.fail()
		return reply.tokens(), err
	}
	writer.finish(reply)
	return reply.tokens(), writeErr
}

type bridgeWriter interface {
	output(func(string, map[string]any))
	start()
	text(string)
	finish(*chatReply)
	fail()
	result(*chatReply) map[string]any
}

type messagesWriter struct {
	model, id string
	emit      func(string, map[string]any)
	index     int
	open      bool
}

func (m *messagesWriter) output(emit func(string, map[string]any)) { m.emit = emit }

func (m *messagesWriter) envelope(content []any, stop any, usage map[string]int64) map[string]any {
	return map[string]any{"id": m.id, "type": "message", "role": "assistant", "model": m.model,
		"content": content, "stop_reason": stop, "stop_sequence": nil, "usage": usage}
}

func (m *messagesWriter) start() {
	m.emit("message_start", map[string]any{"message": m.envelope([]any{}, nil, map[string]int64{"input_tokens": 0, "output_tokens": 0})})
}

func (m *messagesWriter) block(start map[string]any) {
	m.emit("content_block_start", map[string]any{"index": m.index, "content_block": start})
}

func (m *messagesWriter) delta(delta map[string]any) {
	m.emit("content_block_delta", map[string]any{"index": m.index, "delta": delta})
}

func (m *messagesWriter) stop() {
	m.emit("content_block_stop", map[string]any{"index": m.index})
	m.index++
}

func (m *messagesWriter) text(text string) {
	if !m.open {
		m.open = true
		m.block(map[string]any{"type": "text", "text": ""})
	}
	m.delta(map[string]any{"type": "text_delta", "text": text})
}

func stopReason(reply *chatReply) string {
	switch {
	case reply.finish == "length":
		return "max_tokens"
	case reply.finish == "content_filter":
		return "refusal"
	case len(reply.tools) != 0:
		return "tool_use"
	}
	return "end_turn"
}

func messagesUsage(reply *chatReply) map[string]int64 {
	tokens := reply.tokens()
	return map[string]int64{
		"input_tokens":            max(0, tokens.PromptTokens-tokens.CachedTokens),
		"cache_read_input_tokens": tokens.CachedTokens, "output_tokens": tokens.CompletionTokens,
	}
}

func (m *messagesWriter) finish(reply *chatReply) {
	if m.open {
		m.stop()
	}
	for _, tool := range reply.tools {
		m.block(map[string]any{"type": "tool_use", "id": tool.id, "name": tool.name, "input": map[string]any{}})
		m.delta(map[string]any{"type": "input_json_delta", "partial_json": defaultToolArguments(tool.args.String())})
		m.stop()
	}
	m.emit("message_delta", map[string]any{
		"delta": map[string]any{"stop_reason": stopReason(reply), "stop_sequence": nil}, "usage": messagesUsage(reply)})
	m.emit("message_stop", map[string]any{})
}

func (m *messagesWriter) fail() {
	m.emit("error", map[string]any{"error": map[string]string{"type": "api_error", "message": "Upstream response ended before completion"}})
}

func (m *messagesWriter) result(reply *chatReply) map[string]any {
	content := []any{}
	if reply.text != "" {
		content = append(content, map[string]any{"type": "text", "text": reply.text})
	}
	for _, tool := range reply.tools {
		var input map[string]any
		if json.Unmarshal([]byte(defaultToolArguments(tool.args.String())), &input) != nil {
			input = map[string]any{}
		}
		content = append(content, map[string]any{"type": "tool_use", "id": tool.id, "name": tool.name, "input": input})
	}
	return m.envelope(content, stopReason(reply), messagesUsage(reply))
}

type responsesWriter struct {
	model, id string
	custom    map[string]bool
	names     map[string]toolName
	created   int64
	send      func(string, map[string]any)
	sequence  int
	message   string // output item ID once text starts
}

func (r *responsesWriter) output(send func(string, map[string]any)) { r.send = send }

func (r *responsesWriter) emit(event string, payload map[string]any) {
	payload["sequence_number"] = r.sequence
	r.sequence++
	r.send(event, payload)
}

func (r *responsesWriter) envelope(status string, output []any) map[string]any {
	return map[string]any{"id": r.id, "object": "response", "created_at": r.created, "model": r.model,
		"status": status, "output": output}
}

func (r *responsesWriter) start() {
	r.emit("response.created", map[string]any{"response": r.envelope("in_progress", []any{})})
	r.emit("response.in_progress", map[string]any{"response": r.envelope("in_progress", []any{})})
}

func outputText(text string) map[string]any {
	return map[string]any{"type": "output_text", "text": text, "annotations": []any{}}
}

func (r *responsesWriter) messageItem(status string, content []any) map[string]any {
	return map[string]any{"type": "message", "id": r.message, "status": status, "role": "assistant", "content": content}
}

func (r *responsesWriter) text(text string) {
	if r.message == "" {
		r.message = "msg_" + uuid.NewString()
		r.emit("response.output_item.added", map[string]any{"output_index": 0, "item": r.messageItem("in_progress", []any{})})
		r.emit("response.content_part.added", map[string]any{"item_id": r.message, "output_index": 0, "content_index": 0, "part": outputText("")})
	}
	r.emit("response.output_text.delta", map[string]any{"item_id": r.message, "output_index": 0, "content_index": 0, "delta": text})
}

// toolItem returns the output item for a call, along with the field that carries its payload.
func (r *responsesWriter) toolItem(tool *codexToolCall) (map[string]any, string, string) {
	arguments := defaultToolArguments(tool.args.String())
	item := map[string]any{"id": "fc_" + strings.TrimPrefix(tool.id, "call_"), "call_id": tool.id, "name": tool.name, "status": "completed"}
	if original, ok := r.names[tool.name]; ok {
		item["name"], item["namespace"] = original.name, original.namespace
	}
	if !r.custom[tool.name] {
		item["type"], item["arguments"] = "function_call", arguments
		return item, "arguments", arguments
	}
	var wrapped struct{ Input *string }
	input := arguments
	if json.Unmarshal([]byte(arguments), &wrapped) == nil && wrapped.Input != nil {
		input = *wrapped.Input
	}
	item["type"], item["input"] = "custom_tool_call", input
	return item, "input", input
}

func (r *responsesWriter) completed(reply *chatReply) map[string]any {
	output := []any{}
	if reply.text != "" {
		if r.message == "" {
			r.message = "msg_" + uuid.NewString()
		}
		output = append(output, r.messageItem("completed", []any{outputText(reply.text)}))
	}
	for _, tool := range reply.tools {
		item, _, _ := r.toolItem(tool)
		output = append(output, item)
	}
	status := "completed"
	if reply.finish == "length" || reply.finish == "content_filter" {
		status = "incomplete"
	}
	result := r.envelope(status, output)
	if status == "incomplete" {
		reason := "max_output_tokens"
		if reply.finish == "content_filter" {
			reason = "content_filter"
		}
		result["incomplete_details"] = map[string]string{"reason": reason}
	}
	tokens := reply.tokens()
	result["usage"] = map[string]any{
		"input_tokens": tokens.PromptTokens, "output_tokens": tokens.CompletionTokens,
		"total_tokens":         tokens.PromptTokens + tokens.CompletionTokens,
		"input_tokens_details": map[string]int64{"cached_tokens": tokens.CachedTokens},
	}
	return result
}

func (r *responsesWriter) finish(reply *chatReply) {
	index := 0
	if r.message != "" {
		r.emit("response.output_text.done", map[string]any{"item_id": r.message, "output_index": 0, "content_index": 0, "text": reply.text})
		r.emit("response.content_part.done", map[string]any{"item_id": r.message, "output_index": 0, "content_index": 0, "part": outputText(reply.text)})
		r.emit("response.output_item.done", map[string]any{"output_index": 0, "item": r.messageItem("completed", []any{outputText(reply.text)})})
		index = 1
	}
	for _, tool := range reply.tools {
		item, field, value := r.toolItem(tool)
		event := "response.function_call_arguments"
		if field == "input" {
			event = "response.custom_tool_call_input"
		}
		pending := map[string]any{}
		for key, entry := range item {
			pending[key] = entry
		}
		pending[field], pending["status"] = "", "in_progress"
		r.emit("response.output_item.added", map[string]any{"output_index": index, "item": pending})
		r.emit(event+".delta", map[string]any{"item_id": item["id"], "output_index": index, "delta": value})
		r.emit(event+".done", map[string]any{"item_id": item["id"], "output_index": index, field: value})
		r.emit("response.output_item.done", map[string]any{"output_index": index, "item": item})
		index++
	}
	result := r.completed(reply)
	event := "response.completed"
	if result["status"] == "incomplete" {
		event = "response.incomplete"
	}
	r.emit(event, map[string]any{"response": result})
}

func (r *responsesWriter) fail() {
	response := r.envelope("failed", []any{})
	response["error"] = map[string]string{"code": "server_error", "message": "Upstream response ended before completion"}
	r.emit("response.failed", map[string]any{"response": response})
}

func (r *responsesWriter) result(reply *chatReply) map[string]any { return r.completed(reply) }

// pipeResponse lets the Codex and Claude translators feed their Chat output into a bridge.
type pipeResponse struct {
	*io.PipeWriter
	header http.Header
}

func (p pipeResponse) Header() http.Header { return p.header }
func (pipeResponse) WriteHeader(int)       {}
func (pipeResponse) Flush()                {}

// serveBridged converts the upstream response, first through Chat when it is Codex or Claude.
func (b *bridge) serveBridged(w http.ResponseWriter, response *http.Response, served servedRoute, model string) (database.TokenCounts, error) {
	if response.StatusCode >= 400 {
		var failure struct {
			Error struct{ Message string }
		}
		_ = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&failure)
		message := failure.Error.Message
		if message == "" {
			message = "Upstream request failed"
		}
		kind := "server_error"
		switch {
		case response.StatusCode == http.StatusTooManyRequests:
			kind = "rate_limit_error"
		case response.StatusCode < 500:
			kind = "invalid_request_error"
		}
		gatewayProtocolError(w, b.path == "/messages", response.StatusCode, kind, "upstream_error", message)
		return database.TokenCounts{}, errors.New("upstream error status")
	}
	if served.provider != "codex" && served.provider != "claude" {
		return b.serve(w, response.Body, model)
	}
	reader, writer := io.Pipe()
	done := make(chan database.TokenCounts, 1)
	go func() {
		tokens, err := serveTranslatedChat(pipeResponse{writer, http.Header{}}, response, served.body, model, served.provider)
		writer.CloseWithError(err)
		done <- tokens
	}()
	_, err := b.serve(w, reader, model)
	// Unblock the translator if the client went away before the upstream finished.
	_ = reader.Close()
	_ = response.Body.Close()
	return <-done, err
}
