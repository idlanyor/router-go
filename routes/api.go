package routes

import (
	"net/http"
	"slices"
	"strconv"
	"time"
	"unicode/utf16"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func Register(router *routing.Router) {
	router.Get("/api/health", health).Name("health")
	router.Post("/api/locale", setLocale).Name("locale")
	router.Post("/v1/messages/count_tokens", countTokens).Name("messages.count_tokens")
	for _, path := range []string{"/api/health", "/api/locale", "/v1/messages/count_tokens"} {
		router.Options(path, preflight)
	}
}

func health(r *web.Request) *web.Response {
	return cors(r, web.JSON(map[string]any{
		"ok": true, "timestamp": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}))
}

var locales = []string{
	"en", "vi", "zh-CN", "zh-TW", "ja", "pt-BR", "pt-PT", "ko", "es", "de", "fr", "he", "ar",
	"ru", "pl", "cs", "nl", "tr", "uk", "tl", "id", "km", "th", "hi", "bn", "ur", "ro",
	"sv", "it", "el", "hu", "fi", "da", "no", "fa",
}

func setLocale(r *web.Request) *web.Response {
	body, _ := r.JSON[map[string]any]()
	locale, _ := body["locale"].(string)
	if !slices.Contains(locales, locale) {
		return cors(r, web.JSON(map[string]string{"error": "Invalid locale"}).WithStatus(http.StatusBadRequest))
	}
	cookie := http.Cookie{Name: "locale", Value: locale, Path: "/", MaxAge: 31536000, SameSite: http.SameSiteLaxMode}
	return cors(r, web.JSON(map[string]any{"success": true, "locale": locale}).WithHeader("Set-Cookie", cookie.String()))
}

func countTokens(r *web.Request) *web.Response {
	var body map[string]any
	if r.Body != nil && r.Body != http.NoBody && r.IsJSON() {
		var err error
		body, err = r.JSON[map[string]any]()
		if err != nil {
			return cors(r, web.Fail(err))
		}
	}
	length := countChars(body["system"]) + countChars(body["tools"])
	messages, _ := body["messages"].([]any)
	for _, entry := range messages {
		message, _ := entry.(map[string]any)
		content := message["content"]
		if blocks, ok := content.([]any); ok {
			for _, block := range blocks {
				length += countBlockChars(block)
			}
		} else {
			length += countChars(content)
		}
	}
	return cors(r, web.JSON(map[string]int{"input_tokens": (length + 3) / 4}))
}

func countBlockChars(value any) int {
	if block, ok := value.(map[string]any); ok {
		switch block["type"] {
		case "text":
			return countChars(block["text"])
		case "tool_use":
			return countChars(block["name"]) + countChars(block["input"])
		case "tool_result":
			return countChars(block["content"])
		case "thinking":
			return countChars(block["thinking"])
		}
	}
	return countChars(value)
}

func countChars(value any) int {
	switch v := value.(type) {
	case string:
		return utf16Length(v)
	case bool:
		return len(strconv.FormatBool(v))
	case float64:
		return numberLength(v)
	case []any:
		total := 0
		for _, item := range v {
			total += countChars(item)
		}
		return total
	case map[string]any:
		total := 0
		for key, item := range v {
			total += utf16Length(key) + countChars(item)
		}
		return total
	}
	return 0
}

func utf16Length(value string) int {
	total := 0
	for _, character := range value {
		total += utf16.RuneLen(character)
	}
	return total
}

func numberLength(n float64) int {
	if n == 0 {
		return 1
	}
	if (n >= 1e-6 && n < 1e21) || (n <= -1e-6 && n > -1e21) {
		return len(strconv.FormatFloat(n, 'f', -1, 64))
	}
	formatted := strconv.FormatFloat(n, 'e', -1, 64)
	if formatted[len(formatted)-3] == '-' && formatted[len(formatted)-2] == '0' {
		return len(formatted) - 1
	}
	return len(formatted)
}
