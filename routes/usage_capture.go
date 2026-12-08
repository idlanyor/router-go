package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"irengrouter/gateway/database"
)

const (
	usageTimestamp = "2006-01-02T15:04:05.000Z"
	maxUsageJSON   = 2 << 20
	maxUsageEvent  = 256 << 10
)

func recordUsage(ctx context.Context, entry database.UsageEntry) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := database.RecordUsage(ctx, entry); err != nil {
		slog.WarnContext(ctx, "Could not record gateway usage", "error", err)
	}
}

func sourceIP(r *http.Request, proxies []netip.Prefix) string {
	socket, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	peer := socket.Addr().Unmap().WithZone("")
	if trustedProxy(r, proxies) {
		hops, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
		for _, value := range []string{r.Header.Get("CF-Connecting-IP"), hops, r.Header.Get("X-Real-IP")} {
			if ip, err := netip.ParseAddr(strings.TrimSpace(value)); err == nil && ip.Zone() == "" {
				return ip.Unmap().String()
			}
		}
	}
	return peer.String()
}

func trustedProxy(r *http.Request, proxies []netip.Prefix) bool {
	socket, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	peer := socket.Addr().Unmap().WithZone("")
	return slices.ContainsFunc(proxies, func(proxy netip.Prefix) bool { return proxy.Contains(peer) })
}

type upstreamTokens struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	InputTokens         int64 `json:"input_tokens"`
	OutputTokens        int64 `json:"output_tokens"`
	CacheReadTokens     int64 `json:"cache_read_input_tokens"`
	CacheCreationTokens int64 `json:"cache_creation_input_tokens"`
	PromptDetails       struct {
		Cached int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	InputDetails struct {
		Cached int64 `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}

// Observes response bytes as they are copied. Only counters survive parsing.
type usageCapture struct {
	stream       bool
	anthropic    bool
	line, event  []byte
	skipLine     bool
	skipEvent    bool
	upstreamFail bool
	tokens       database.TokenCounts
}

func (c *usageCapture) Write(data []byte) (int, error) {
	size := len(data)
	if !c.stream {
		if !c.skipEvent && len(c.event)+size <= maxUsageJSON {
			c.event = append(c.event, data...)
		} else {
			c.event = nil
			c.skipEvent = true
		}
		return size, nil
	}
	for len(data) > 0 {
		line, rest, end := bytes.Cut(data, []byte("\n"))
		if !c.skipLine && len(c.line)+len(line) <= maxUsageEvent {
			c.line = append(c.line, line...)
		} else {
			c.skipLine = true
			c.skipEvent = true
		}
		if end {
			if !c.skipLine {
				c.readLine(bytes.TrimSuffix(c.line, []byte("\r")))
			}
			c.line = c.line[:0]
			c.skipLine = false
		}
		data = rest
	}
	return size, nil
}

func (c *usageCapture) readLine(line []byte) {
	if len(line) == 0 {
		c.finishEvent()
		return
	}
	data, ok := bytes.CutPrefix(line, []byte("data:"))
	if !ok || c.skipEvent {
		return
	}
	data = bytes.TrimPrefix(data, []byte(" "))
	if len(c.event)+len(data)+1 > maxUsageEvent {
		c.skipEvent = true
		return
	}
	c.event = append(c.event, data...)
	c.event = append(c.event, '\n')
}

func (c *usageCapture) finishEvent() {
	var message struct {
		Type     string          `json:"type"`
		Error    json.RawMessage `json:"error"`
		Usage    *upstreamTokens `json:"usage"`
		Response struct {
			Usage *upstreamTokens `json:"usage"`
		} `json:"response"`
		Message struct {
			Usage *upstreamTokens `json:"usage"`
		} `json:"message"`
	}
	if !c.skipEvent && len(c.event) != 0 && json.Unmarshal(c.event, &message) == nil {
		c.upstreamFail = c.upstreamFail || message.Type == "error" || message.Type == "response.failed" ||
			(len(message.Error) != 0 && string(message.Error) != "null")
		if message.Response.Usage != nil {
			message.Usage = message.Response.Usage
		}
		if c.anthropic && message.Message.Usage != nil {
			c.addAnthropicUsage(message.Message.Usage)
		}
		if u := message.Usage; u != nil {
			if c.anthropic {
				c.addAnthropicUsage(u)
			} else {
				c.tokens = database.TokenCounts{
					PromptTokens:     max(0, u.PromptTokens, u.InputTokens),
					CompletionTokens: max(0, u.CompletionTokens, u.OutputTokens),
					CachedTokens:     max(0, u.PromptDetails.Cached, u.InputDetails.Cached),
				}
			}
		}
	}
	c.event = c.event[:0]
	c.skipEvent = false
}

func (c *usageCapture) addAnthropicUsage(usage *upstreamTokens) {
	input := max(0, usage.InputTokens) + max(0, usage.CacheCreationTokens) + max(0, usage.CacheReadTokens)
	c.tokens.PromptTokens = max(c.tokens.PromptTokens, input)
	c.tokens.CompletionTokens = max(c.tokens.CompletionTokens, usage.OutputTokens)
	c.tokens.CachedTokens = max(c.tokens.CachedTokens, usage.CacheReadTokens)
}

func (c *usageCapture) finish() {
	if c.stream && len(c.line) != 0 && !c.skipLine {
		c.readLine(bytes.TrimSuffix(c.line, []byte("\r")))
	}
	c.finishEvent()
}

func usageStatus(ctx context.Context, status int, copyErr error, streamError bool) string {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return "cancelled"
	case status >= 400 || copyErr != nil || streamError:
		return "failed"
	default:
		return "ok"
	}
}
