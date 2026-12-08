package routes

import (
	"encoding/json"
	"slices"
	"strings"
)

func claudeOAuthBetas(body []byte, clientBetas string) string {
	var options struct {
		Model             string          `json:"model"`
		ContextManagement json.RawMessage `json:"context_management"`
		Thinking          struct{ Type string }
		Speed             string
		OutputConfig      struct {
			Format struct {
				Type string `json:"type"`
			} `json:"format"`
		} `json:"output_config"`
	}
	_ = json.Unmarshal(body, &options)
	model := strings.ToLower(options.Model)
	if idx := strings.LastIndex(model, "/"); idx >= 0 {
		model = model[idx+1:]
	}
	heavy := strings.HasPrefix(model, "claude-opus") || strings.HasPrefix(model, "claude-sonnet")
	sonnet5 := model == "claude-sonnet-5" || strings.HasPrefix(model, "claude-sonnet-5-")

	flags := []string{
		"claude-code-20250219",
		"oauth-2025-04-20",
		"interleaved-thinking-2025-05-14",
		"thinking-token-count-2026-05-13",
		"context-management-2025-06-27",
		"extended-cache-ttl-2025-04-11",
	}
	if heavy {
		if !sonnet5 {
			flags = append(flags, "mid-conversation-tool-changes-2026-07-01")
		}
		flags = append(flags,
			"inline-tools-2026-09-15",
			"advisor-tool-2026-03-01",
			"advanced-tool-use-2025-11-20",
			"effort-2025-11-24",
		)
	}
	if strings.Contains(model, "[1m]") {
		flags = append(flags, "context-1m-2025-08-07")
	}
	if options.OutputConfig.Format.Type == "json_schema" {
		flags = append(flags, "structured-outputs-2025-12-15")
	}
	if options.Speed == "fast" {
		flags = append(flags, "fast-mode-2026-02-01")
	}
	for flag := range strings.SplitSeq(clientBetas, ",") {
		flag = strings.TrimSpace(flag)
		if flag != "" && !slices.Contains(flags, flag) {
			flags = append(flags, flag)
		}
	}
	return strings.Join(flags, ",")
}
