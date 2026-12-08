package routes

import (
	"encoding/json"
	"slices"
	"strings"
)

func claudeOAuthBetas(body []byte, clientBetas string) string {
	var options struct {
		ContextManagement json.RawMessage `json:"context_management"`
		Thinking          struct{ Type string }
		Speed             string
	}
	_ = json.Unmarshal(body, &options)
	flags := []string{"oauth-2025-04-20"}
	if len(options.ContextManagement) > 0 && string(options.ContextManagement) != "null" {
		flags = append(flags, "context-management-2025-06-27")
	}
	if options.Thinking.Type == "enabled" {
		flags = append(flags, "interleaved-thinking-2025-05-14")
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
