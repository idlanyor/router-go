package routes

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/bits"
	"net/http"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"

	"irengrouter/gateway/database"
)

const (
	claudeCLIVersion    = "2.1.337"
	claudeCLIEntrypoint = "cli"
	claudeSystemPrompt  = "You are Claude Code, Anthropic's official CLI for Claude."
	claudeBillingPrefix = "x-anthropic-billing-header:"
	claudeFingerprint   = "59cf53e54c78"
	claudeCCHSeed       = uint64(0x4D659218E32A3268)
	claudeCCHHolder     = "00000"

	accountIdentityTTL     = 12 * time.Hour
	accountIdentityRetry   = 5 * time.Minute
	accountIdentityTimeout = 5 * time.Second
)

var (
	cchModelPattern     = regexp.MustCompile(`"model":"[^"]*"`)
	cchMaxTokensPattern = regexp.MustCompile(`"max_tokens":\d+,|,?"max_tokens":\d+`)
	uuidPattern         = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

type accountIdentityEntry struct {
	uuid      string
	fetchedAt time.Time
}

var claudeAccountIdentities = struct {
	mu      sync.Mutex
	entries map[string]accountIdentityEntry
}{
	entries: map[string]accountIdentityEntry{},
}

func mapStainlessOS() string {
	switch runtime.GOOS {
	case "darwin":
		return "MacOS"
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	case "freebsd":
		return "FreeBSD"
	default:
		return "Other::" + runtime.GOOS
	}
}

func mapStainlessArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "arm64":
		return "arm64"
	case "386":
		return "x86"
	default:
		return "other::" + runtime.GOARCH
	}
}

// xxHash64 computes the 64-bit xxHash over data using the given seed.
func xxHash64(data []byte, seed uint64) uint64 {
	const (
		prime1 uint64 = 0x9E3779B185EBCA87
		prime2 uint64 = 0xC2B2AE3D27D4EB4F
		prime3 uint64 = 0x165667B19E3779F9
		prime4 uint64 = 0x85EBCA77C2B2AE63
		prime5 uint64 = 0x27D4EB2F165667C5
	)
	round := func(acc, input uint64) uint64 {
		return bits.RotateLeft64(acc+input*prime2, 31) * prime1
	}
	mergeRound := func(acc, val uint64) uint64 {
		return (acc^round(0, val))*prime1 + prime4
	}

	n := len(data)
	offset := 0
	var hash uint64

	if n >= 32 {
		v1 := seed + prime1 + prime2
		v2 := seed + prime2
		v3 := seed
		v4 := seed - prime1
		limit := n - 32
		for offset <= limit {
			v1 = round(v1, binary.LittleEndian.Uint64(data[offset:]))
			offset += 8
			v2 = round(v2, binary.LittleEndian.Uint64(data[offset:]))
			offset += 8
			v3 = round(v3, binary.LittleEndian.Uint64(data[offset:]))
			offset += 8
			v4 = round(v4, binary.LittleEndian.Uint64(data[offset:]))
			offset += 8
		}
		hash = bits.RotateLeft64(v1, 1) + bits.RotateLeft64(v2, 7) + bits.RotateLeft64(v3, 12) + bits.RotateLeft64(v4, 18)
		hash = mergeRound(hash, v1)
		hash = mergeRound(hash, v2)
		hash = mergeRound(hash, v3)
		hash = mergeRound(hash, v4)
	} else {
		hash = seed + prime5
	}

	hash += uint64(n)

	for offset+8 <= n {
		hash ^= round(0, binary.LittleEndian.Uint64(data[offset:]))
		hash = bits.RotateLeft64(hash, 27)*prime1 + prime4
		offset += 8
	}
	if offset+4 <= n {
		hash ^= uint64(binary.LittleEndian.Uint32(data[offset:])) * prime1
		hash = bits.RotateLeft64(hash, 23)*prime2 + prime3
		offset += 4
	}
	for offset < n {
		hash ^= uint64(data[offset]) * prime5
		hash = bits.RotateLeft64(hash, 11) * prime1
		offset++
	}

	hash ^= hash >> 33
	hash *= prime2
	hash ^= hash >> 29
	hash *= prime3
	hash ^= hash >> 32
	return hash
}

func computeClaudeBuildHash(messageText, version string) string {
	units := utf16.Encode([]rune(messageText))
	sampled := make([]uint16, 3)
	for i, pos := range []int{4, 7, 20} {
		if pos < len(units) {
			sampled[i] = units[pos]
		} else {
			sampled[i] = 0x30
		}
	}
	input := claudeFingerprint + string(utf16.Decode(sampled)) + version
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])[:3]
}

func computeClaudeCCH(bodyJSON []byte) string {
	view := cchModelPattern.ReplaceAll(bodyJSON, []byte(`"model":""`))
	view = cchMaxTokensPattern.ReplaceAll(view, nil)
	hash := xxHash64(view, claudeCCHSeed)
	return fmt.Sprintf("%05x", hash&0xFFFFF)
}

func deriveDeterministicUUID(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	h := hex.EncodeToString(sum[:])
	variant := (sum[8] & 0x3F) | 0x80
	return fmt.Sprintf("%s-%s-4%s-%02x%s-%s", h[0:8], h[8:12], h[13:16], variant, h[18:20], h[20:32])
}

func claudeAccountUUID(ctx context.Context, client *http.Client, baseURL *url.URL, accountID string, oauth database.OAuthCredentials) string {
	seed := cmp.Or(accountID, oauth.RefreshToken, oauth.AccessToken)
	fallback := deriveDeterministicUUID("claude-account:" + seed)
	if accountID == "" || client == nil || baseURL == nil || oauth.AccessToken == "" {
		return fallback
	}

	now := time.Now()
	claudeAccountIdentities.mu.Lock()
	entry, ok := claudeAccountIdentities.entries[accountID]
	claudeAccountIdentities.mu.Unlock()
	if ok {
		if entry.uuid != "" && now.Sub(entry.fetchedAt) < accountIdentityTTL {
			return entry.uuid
		}
		if entry.uuid == "" && now.Sub(entry.fetchedAt) < accountIdentityRetry {
			return fallback
		}
	}

	fetched := fetchClaudeProfileUUID(ctx, client, baseURL, oauth.AccessToken)
	claudeAccountIdentities.mu.Lock()
	// Keep a previously known uuid if a refresh lookup fails.
	resolved := cmp.Or(fetched, entry.uuid)
	claudeAccountIdentities.entries[accountID] = accountIdentityEntry{uuid: resolved, fetchedAt: time.Now()}
	claudeAccountIdentities.mu.Unlock()
	return cmp.Or(resolved, fallback)
}

func fetchClaudeProfileUUID(ctx context.Context, client *http.Client, baseURL *url.URL, accessToken string) string {
	lookupCtx, cancel := context.WithTimeout(ctx, accountIdentityTimeout)
	defer cancel()

	profileURL := baseURL.JoinPath("..", "api", "oauth", "profile")
	req, err := http.NewRequestWithContext(lookupCtx, http.MethodGet, profileURL.String(), nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Anthropic-Beta", "oauth-2025-04-20")
	req.Header.Set("Anthropic-Version", "2023-06-01")
	req.Header.Set("User-Agent", fmt.Sprintf("claude-cli/%s (external, %s)", claudeCLIVersion, claudeCLIEntrypoint))

	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var payload struct {
		Account struct {
			UUID string `json:"uuid"`
		} `json:"account"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return ""
	}
	if uuidPattern.MatchString(payload.Account.UUID) {
		return payload.Account.UUID
	}
	return ""
}

func isBillingText(text string) bool {
	return strings.HasPrefix(text, claudeBillingPrefix)
}

func extractFirstUserMessageText(body map[string]any) string {
	messages, _ := body["messages"].([]any)
	for _, rawMsg := range messages {
		msg, _ := rawMsg.(map[string]any)
		if msg == nil || msg["role"] != "user" {
			continue
		}
		if text, ok := msg["content"].(string); ok {
			return text
		}
		blocks, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		fallback := ""
		for _, rawBlock := range blocks {
			block, _ := rawBlock.(map[string]any)
			if block == nil || block["type"] != "text" {
				continue
			}
			text, ok := block["text"].(string)
			if !ok {
				continue
			}
			if fallback == "" {
				fallback = text
			}
			if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(text)), "<system-reminder>") {
				return text
			}
		}
		if fallback != "" {
			return fallback
		}
	}
	return ""
}

func systemHasClaudeIdentity(system any) bool {
	hasMarker := func(text string) bool {
		return !isBillingText(text) && (strings.Contains(text, "You are Claude Code") || strings.Contains(text, "Claude Agent SDK"))
	}
	switch v := system.(type) {
	case string:
		return hasMarker(v)
	case []any:
		for _, item := range v {
			block, _ := item.(map[string]any)
			if text, ok := block["text"].(string); ok && hasMarker(text) {
				return true
			}
		}
	}
	return false
}

func prependSystemBlock(system any, block map[string]any) []any {
	switch v := system.(type) {
	case []any:
		return append([]any{block}, v...)
	case string:
		if strings.TrimSpace(v) != "" {
			return []any{block, map[string]any{"type": "text", "text": v}}
		}
	}
	return []any{block}
}

func stripBillingFromBody(body map[string]any) {
	delete(body, "x-anthropic-billing-header")
	switch v := body["system"].(type) {
	case string:
		if isBillingText(v) {
			delete(body, "system")
		}
	case []any:
		kept := make([]any, 0, len(v))
		for _, item := range v {
			block, _ := item.(map[string]any)
			if text, ok := block["text"].(string); ok && isBillingText(text) {
				continue
			}
			kept = append(kept, item)
		}
		if len(kept) == 0 {
			delete(body, "system")
		} else {
			body["system"] = kept
		}
	}
}

func extractClaudeSessionID(userID any, headerSessionID string) string {
	if s, ok := userID.(string); ok && s != "" {
		if strings.HasPrefix(s, "{") {
			var parsed struct {
				SessionID string `json:"session_id"`
			}
			if json.Unmarshal([]byte(s), &parsed) == nil {
				sid := strings.TrimSpace(strings.TrimPrefix(parsed.SessionID, "claude:"))
				if uuidPattern.MatchString(sid) {
					return sid
				}
			}
		} else {
			sid := strings.TrimSpace(strings.TrimPrefix(s, "claude:"))
			if uuidPattern.MatchString(sid) {
				return sid
			}
		}
	}
	if trimmed := strings.TrimSpace(headerSessionID); trimmed != "" {
		if uuidPattern.MatchString(trimmed) {
			return trimmed
		}
		return deriveDeterministicUUID("claude-session:" + trimmed)
	}
	return uuid.NewString()
}

// cloakClaudeOAuthBody shapes a Claude Messages request body to match Claude Code's
// OAuth wire contract: identity prompt, billing header with CCH, and metadata.user_id.
func cloakClaudeOAuthBody(ctx context.Context, client *http.Client, baseURL *url.URL, accountID string, oauth database.OAuthCredentials, clientSessionHeader string, rawBody []byte) ([]byte, string, error) {
	var body map[string]any
	if err := json.Unmarshal(rawBody, &body); err != nil {
		return nil, "", err
	}

	stripBillingFromBody(body)
	if !systemHasClaudeIdentity(body["system"]) {
		body["system"] = prependSystemBlock(body["system"], map[string]any{
			"type": "text",
			"text": claudeSystemPrompt,
		})
	}

	metadata, _ := body["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
	}
	sessionID := extractClaudeSessionID(metadata["user_id"], clientSessionHeader)
	seed := cmp.Or(accountID, oauth.RefreshToken, oauth.AccessToken)
	deviceSum := sha256.Sum256([]byte("claude-device:" + seed))
	identity := map[string]any{
		"device_id":    hex.EncodeToString(deviceSum[:]),
		"account_uuid": claudeAccountUUID(ctx, client, baseURL, accountID, oauth),
		"session_id":   sessionID,
	}
	if rawUserID, ok := metadata["user_id"].(string); ok && strings.HasPrefix(rawUserID, "{") {
		var existing struct {
			ParentSessionID string `json:"parent_session_id"`
		}
		if json.Unmarshal([]byte(rawUserID), &existing) == nil && uuidPattern.MatchString(existing.ParentSessionID) {
			identity["parent_session_id"] = existing.ParentSessionID
		}
	}
	encodedIdentity, err := json.Marshal(identity)
	if err != nil {
		return nil, "", err
	}
	metadata["user_id"] = string(encodedIdentity)
	body["metadata"] = metadata

	buildHash := computeClaudeBuildHash(extractFirstUserMessageText(body), claudeCLIVersion)
	billingText := fmt.Sprintf("%s cc_version=%s.%s; cc_entrypoint=%s; cch=%s;",
		claudeBillingPrefix, claudeCLIVersion, buildHash, claudeCLIEntrypoint, claudeCCHHolder)
	billingBlock := map[string]any{"type": "text", "text": billingText}
	body["system"] = prependSystemBlock(body["system"], billingBlock)

	encodedBody, err := json.Marshal(body)
	if err != nil {
		return nil, "", err
	}
	cch := computeClaudeCCH(encodedBody)
	billingBlock["text"] = strings.Replace(billingText, "cch="+claudeCCHHolder+";", "cch="+cch+";", 1)

	signedBody, err := json.Marshal(body)
	if err != nil {
		return nil, "", err
	}
	return signedBody, sessionID, nil
}

func applyClaudeOAuthHeaders(request, clientRequest *http.Request, sessionID string) {
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Anthropic-Dangerous-Direct-Browser-Access", "true")
	request.Header.Set("User-Agent", fmt.Sprintf("claude-cli/%s (external, %s)", claudeCLIVersion, claudeCLIEntrypoint))
	request.Header.Set("X-App", claudeCLIEntrypoint)
	request.Header.Set("X-Stainless-Retry-Count", "0")
	request.Header.Set("X-Stainless-Runtime-Version", "v26.12.1")
	request.Header.Set("X-Stainless-Package-Version", "0.128.0")
	request.Header.Set("X-Stainless-Runtime", "node")
	request.Header.Set("X-Stainless-Lang", "js")
	request.Header.Set("X-Stainless-Arch", mapStainlessArch())
	request.Header.Set("X-Stainless-Os", mapStainlessOS())
	request.Header.Set("X-Stainless-Timeout", "600")
	if sessionID != "" {
		request.Header.Set("X-Claude-Code-Session-Id", sessionID)
	}
	for _, name := range []string{"X-Client-Request-Id", "X-Claude-Code-Agent-Id", "X-Claude-Code-Parent-Agent-Id"} {
		if value := clientRequest.Header.Get(name); value != "" {
			request.Header.Set(name, value)
		}
	}
}
