package bootstrap

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"irengrouter/gateway/database"
)

type cloudflareTestTransport func(*http.Request) (*http.Response, error)

func (transport cloudflareTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return transport(r)
}

func TestCloudflareDashboard(t *testing.T) {
	const account = "11111111111111111111111111111111"
	const zone = "22222222222222222222222222222222"
	const record = "33333333333333333333333333333333"
	const gatewayID = "ireng-test"
	const chatModel = "@cf/meta/chat-model"
	const secondChatModel = "@cf/meta/chat-model-2"
	const embeddingModel = "@cf/baai/embed-model"
	const dnsPath = "/api/cloudflare/zones/" + zone + "/dns_records"
	const gatewayPath = "/api/cloudflare/ai/gateways"
	const modelsPath = "/api/cloudflare/ai/models"

	app := testApp(t, map[string]string{
		"IR_DASHBOARD_PASSWORD":              "dashboard-test",
		"CF_ACCID":                           account,
		"CF_APITOKEN":                        "dns-token",
		"IR_CLOUDFLARE_AI_GATEWAY_API_TOKEN": "gateway-token",
		"IR_CLOUDFLARE_WORKERS_AI_API_TOKEN": "workers-token",
	})
	var calls int
	defaultTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = defaultTransport })
	http.DefaultTransport = cloudflareTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.cloudflare.com" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected outgoing Cloudflare host or cookie")
		}
		path := strings.TrimPrefix(r.URL.Path, "/client/v4")
		accountPath := "/accounts/" + account
		var token, result string
		switch path {
		case "/zones":
			token, result = "dns-token", `[{"id":"`+zone+`","name":"example.test"}]`
		case "/zones/" + zone + "/dns_records", "/zones/" + zone + "/dns_records/" + record:
			token = "dns-token"
			result = `{"id":"` + record + `"}`
			if r.Method == http.MethodGet {
				result = `[]`
			}
			if r.Method == http.MethodPost || r.Method == http.MethodPatch {
				var fields map[string]any
				if err := json.NewDecoder(r.Body).Decode(&fields); err != nil || fields["content"] != " unchanged whitespace " {
					t.Fatalf("DNS content changed: %v %v", fields, err)
				}
			}
		case accountPath + "/ai-gateway/gateways", accountPath + "/ai-gateway/gateways/" + gatewayID:
			token = "gateway-token"
			result = `{"id":"` + gatewayID + `","otel":[{"authorization":"observe-token"}]}`
			if r.Method == http.MethodGet {
				result = "[" + result + "]"
			}
			if r.Method == http.MethodPost || r.Method == http.MethodPut {
				var fields map[string]any
				if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
					t.Fatal(err)
				}
				if r.Method == http.MethodPost && fields["authentication"] != true {
					t.Fatal("new gateway requires authentication")
				}
				if r.Method == http.MethodPut && (fields["authentication"] != nil || fields["id"] != nil || fields["cache_ttl"] != float64(120)) {
					t.Fatalf("unexpected gateway update: %v", fields)
				}
			}
		case accountPath + "/ai/models/search":
			token = "workers-token"
			model := r.URL.Query().Get("search")
			task := "Text Generation"
			if model == "" {
				model = chatModel
			}
			if model == embeddingModel {
				task = "Text Embeddings"
			}
			result = `[{"name":"` + model + `","task":{"name":"` + task + `"}}]`
		default:
			t.Fatalf("unexpected Cloudflare request %s %s", r.Method, path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Fatal("used the wrong Cloudflare token")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(
			`{"success":true,"result":` + result + `,"result_info":{"page":1,"total_pages":2}}`,
		)), Header: make(http.Header)}, nil
	})
	var cookie *http.Cookie
	call := func(method, path, body, origin string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "http://router.test"+path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: status %d, want %d, body %s", method, path, w.Code, want, w.Body)
		}
		if path == "/api/auth/login" {
			cookie = w.Result().Cookies()[0]
		}
		return w.Body.String()
	}

	call("GET", "/api/cloudflare/zones", "", "", http.StatusUnauthorized)
	call("POST", "/api/auth/login", `{"password":"dashboard-test"}`, "", http.StatusOK)
	call("POST", dnsPath, `{"type":"TXT","content":" unchanged whitespace "}`, "https://other.test", http.StatusForbidden)
	call("GET", "/api/cloudflare/zones/invalid/dns_records", "", "", http.StatusBadRequest)
	if calls != 0 {
		t.Fatal("unauthorized or invalid requests reached Cloudflare")
	}

	call("GET", "/api/cloudflare/status", "", "", http.StatusOK)
	zones := call("GET", "/api/cloudflare/zones?page=1", "", "", http.StatusOK)
	if !strings.Contains(zones, "example.test") || !strings.Contains(zones, "total_pages") {
		t.Fatal("missing zone or page metadata")
	}
	call("GET", dnsPath, "", "", http.StatusOK)
	call("POST", dnsPath, `{"type":"TXT","content":" unchanged whitespace "}`, "", http.StatusCreated)
	call("PATCH", dnsPath+"/"+record, `{"content":" unchanged whitespace "}`, "", http.StatusOK)
	call("DELETE", dnsPath+"/"+record, "", "", http.StatusOK)

	gateways := call("GET", gatewayPath, "", "", http.StatusOK)
	if strings.Contains(gateways, "observe-token") {
		t.Fatal("gateway list exposed integration credentials")
	}
	call("POST", gatewayPath, `{"id":"`+gatewayID+`","authentication":false}`, "", http.StatusCreated)
	call("PUT", gatewayPath+"/"+gatewayID, `{"cache_ttl":120,"collect_logs":true,"cache_invalidate_on_update":false,"rate_limiting_limit":0,"rate_limiting_interval":0}`, "", http.StatusOK)
	call("DELETE", gatewayPath+"/"+gatewayID, "", "", http.StatusOK)

	call("GET", modelsPath, "", "", http.StatusOK)
	for _, model := range []string{chatModel, secondChatModel, chatModel, embeddingModel} {
		result := call("POST", modelsPath+"/enable", `{"model":"`+model+`"}`, "", http.StatusOK)
		if strings.Contains(result, "workers-token") {
			t.Fatal("model activation exposed the Workers AI credential")
		}
	}
	ctx := app.Context(t.Context())
	for prefix, protocol := range map[string]string{"workers-ai": "chat/completions", "workers-ai-embeddings": "embeddings"} {
		node, accounts, err := database.ImportedProvider(ctx, prefix)
		if err != nil || node.Protocol != protocol || len(accounts) != 1 || accounts[0].APIKey != database.ConfiguredWorkersAIKey {
			t.Fatalf("incorrect route for %s: protocol %s, accounts %d, error %v", prefix, node.Protocol, len(accounts), err)
		}
	}
	catalog := call("GET", "/api/dashboard/models", "", "", http.StatusOK)
	if !strings.Contains(catalog, "workers-ai/"+chatModel) || !strings.Contains(catalog, "workers-ai/"+secondChatModel) {
		t.Fatal("enabled Workers AI chat models were missing from the IrengRouter chat catalog")
	}
	node, _, err := database.ImportedProvider(ctx, "workers-ai")
	if err != nil {
		t.Fatal(err)
	}
	call("PUT", "/api/provider-nodes/"+node.ID,
		`{"name":"Cloudflare Workers AI","prefix":"workers-ai","baseUrl":"https://other.test/v1","apiType":"chat"}`, "", http.StatusOK)
	call("POST", "/api/dashboard/chat/completions",
		`{"model":"workers-ai/`+chatModel+`","messages":[{"role":"user","content":"hello"}]}`, "", http.StatusServiceUnavailable)
}
