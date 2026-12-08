package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"irengrouter/gateway/database"
)

func TestComputeClaudeBuildHashAndCCH(t *testing.T) {
	// Empty / short message pads missing positions with '0' (0x30).
	h1 := computeClaudeBuildHash("hi", "2.1.337")
	if len(h1) != 3 {
		t.Fatalf("expected 3-char build hash, got %q", h1)
	}
	// Longer message samples positions 4, 7, 20.
	h2 := computeClaudeBuildHash("0123456789abcdefghijKLMNOP", "2.1.337")
	if len(h2) != 3 || h2 == h1 {
		t.Fatalf("expected distinct 3-char build hash, got %q (h1=%q)", h2, h1)
	}

	// CCH masks model and strips max_tokens before hashing.
	a := []byte(`{"max_tokens":100,"messages":[{"role":"user","content":"hi"}],"model":"claude-sonnet-5"}`)
	b := []byte(`{"max_tokens":999,"messages":[{"role":"user","content":"hi"}],"model":"claude-opus-5"}`)
	cchA := computeClaudeCCH(a)
	cchB := computeClaudeCCH(b)
	if len(cchA) != 5 || cchA != cchB {
		t.Fatalf("expected identical 5-char CCH when only model/max_tokens differ, got %q vs %q", cchA, cchB)
	}
}

func TestCloakClaudeOAuthBody(t *testing.T) {
	profileUUID := "11111111-2222-4333-8444-555555555555"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/oauth/profile" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"account":{"uuid":"` + profileUUID + `"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(server.Close)
	baseURL, _ := url.Parse(server.URL + "/v1")

	raw := []byte(`{"model":"claude-sonnet-5","max_tokens":1024,"messages":[{"role":"user","content":[{"type":"text","text":"<system-reminder>ignore</system-reminder>"},{"type":"text","text":"hello world from plain client"}]}]}`)
	cloaked, sessionID, err := cloakClaudeOAuthBody(
		context.Background(),
		server.Client(),
		baseURL,
		"test-account-cloak",
		database.OAuthCredentials{AccessToken: "sk-ant-oat-test"},
		"",
		raw,
	)
	if err != nil {
		t.Fatalf("cloakClaudeOAuthBody failed: %v", err)
	}
	if !uuidPattern.MatchString(sessionID) {
		t.Fatalf("expected valid UUID sessionID, got %q", sessionID)
	}

	var parsed struct {
		System []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"system"`
		Metadata struct {
			UserID string `json:"user_id"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(cloaked, &parsed); err != nil {
		t.Fatalf("unmarshal cloaked body: %v", err)
	}
	if len(parsed.System) != 2 {
		t.Fatalf("expected 2 system blocks (billing + identity), got %d", len(parsed.System))
	}
	if !strings.HasPrefix(parsed.System[0].Text, "x-anthropic-billing-header: cc_version=2.1.337.") ||
		strings.Contains(parsed.System[0].Text, "cch=00000;") {
		t.Fatalf("unexpected billing header: %q", parsed.System[0].Text)
	}
	if parsed.System[1].Text != claudeSystemPrompt {
		t.Fatalf("unexpected identity prompt: %q", parsed.System[1].Text)
	}

	var uid struct {
		DeviceID    string `json:"device_id"`
		AccountUUID string `json:"account_uuid"`
		SessionID   string `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(parsed.Metadata.UserID), &uid); err != nil {
		t.Fatalf("unmarshal metadata.user_id: %v", err)
	}
	if len(uid.DeviceID) != 64 || uid.AccountUUID != profileUUID || uid.SessionID != sessionID {
		t.Fatalf("unexpected metadata.user_id: %+v", uid)
	}
}

func TestClaudeOAuthBetas(t *testing.T) {
	betas := claudeOAuthBetas([]byte(`{"model":"claude-sonnet-5","speed":"fast"}`), "custom-beta")
	for _, expected := range []string{
		"claude-code-20250219",
		"oauth-2025-04-20",
		"interleaved-thinking-2025-05-14",
		"context-management-2025-06-27",
		"extended-cache-ttl-2025-04-11",
		"advanced-tool-use-2025-11-20",
		"effort-2025-11-24",
		"fast-mode-2026-02-01",
		"custom-beta",
	} {
		if !strings.Contains(betas, expected) {
			t.Fatalf("expected beta %q in %q", expected, betas)
		}
	}
	if strings.Contains(betas, "mid-conversation-tool-changes-2026-07-01") {
		t.Fatalf("sonnet-5 should not include mid-conversation-tool-changes beta: %q", betas)
	}
}
