package routes

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	// The hold is kept below the request timeout some clients use.
	codexHoldTime   = 4 * time.Minute
	codexHoldEvents = 16
	codexHoldBytes  = 4 << 20
)

// holdCodexHandshake reads the start of a Codex stream and reports whether Codex rejected
// the request as overloaded. It answers 200 first, so the status alone cannot tell.
// Everything read is put back on the response.
func holdCodexHandshake(response *http.Response) bool {
	if response.StatusCode != http.StatusOK || strings.Contains(response.Header.Get("Content-Type"), "json") {
		return false
	}
	reader := bufio.NewReader(response.Body)
	var held bytes.Buffer
	original := response.Body
	defer func() {
		response.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(&held, reader), original}
	}()
	started, events := time.Now(), 0
	for events <= codexHoldEvents && held.Len() < codexHoldBytes && time.Since(started) < codexHoldTime {
		if first, err := reader.Peek(1); err != nil || first[0] == '{' {
			return false
		}
		line, err := reader.ReadBytes('\n')
		held.Write(line)
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			var event struct {
				Type     string
				Error    json.RawMessage
				Code     string
				Message  string
				Response struct{ Error json.RawMessage }
			}
			if json.Unmarshal(bytes.TrimSpace(data), &event) != nil {
				return false
			}
			switch event.Type {
			case "keepalive":
			case "response.created", "response.in_progress", "response.metadata", "codex.rate_limits", "codex.response.metadata":
				events++
			case "error", "response.failed":
				reason := strings.ToLower(event.Code + " " + event.Message + " " + string(event.Error) + " " + string(event.Response.Error))
				return slices.ContainsFunc(codexOverloads, func(text string) bool { return strings.Contains(reason, text) })
			default:
				return false
			}
		}
		if err != nil {
			return false
		}
	}
	return false
}

var codexOverloads = []string{"server_is_overloaded", "service_unavailable_error", "rate_limit_error",
	"rate_limit_exceeded", "selected model is at capacity", "model_at_capacity"}
