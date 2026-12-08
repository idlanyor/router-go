package bootstrap

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

func TestCompatibilityIngress(t *testing.T) {
	release := make(chan struct{})
	received := make(chan *http.Request, 1)
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth/status" {
			http.SetCookie(w, &http.Cookie{Name: "auth_token", Value: "legacy-session", HttpOnly: true, Secure: true})
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"authenticated":true}`)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != `{"model":"existing-combo","stream":true}` {
			http.Error(w, "body was not preserved", http.StatusBadRequest)
			return
		}
		received <- r.Clone(r.Context())
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(legacy.Close)
	_, port, err := net.SplitHostPort(legacy.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	opts, err := Options(config.NewEnv(map[string]string{
		"APP_ENV": "testing", "IR_LEGACY_PORT": port, "IR_TRUSTED_PROXIES": "127.0.0.1/32",
	}))
	if err != nil {
		t.Fatal(err)
	}
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	front := httptest.NewServer(app)
	t.Cleanup(front.Close)
	client := &http.Client{Timeout: 2 * time.Second}
	status, err := client.Get(front.URL + "/api/auth/status")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, status.Body)
	status.Body.Close()
	if cookies := status.Cookies(); status.StatusCode != http.StatusOK || len(cookies) != 1 || cookies[0].Value != "legacy-session" {
		t.Fatalf("legacy session was not preserved: %d", status.StatusCode)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, front.URL+"/v1beta/models/demo:streamGenerateContent?alt=sse",
		strings.NewReader(`{"model":"existing-combo","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "router.test"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer existing-key")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("CF-Connecting-IP", "192.0.2.10")
	req.Header.Set("X-9R-Peer-Token", "untrusted-token")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	defer close(release)
	if line, err := bufio.NewReader(res.Body).ReadString('\n'); err != nil || line != "data: first\n" ||
		res.StatusCode != http.StatusOK || res.Header.Get("Via") != "1.1 irengrouter-go" {
		t.Fatalf("first event was buffered or lost: %d %q %v", res.StatusCode, line, err)
	}
	in := <-received
	if in.Method != http.MethodPost || in.URL.RequestURI() != "/v1beta/models/demo:streamGenerateContent?alt=sse" ||
		in.Host != "router.test" || in.Header.Get("Authorization") != "Bearer existing-key" ||
		in.Header.Get("X-Forwarded-For") != "192.0.2.10" || in.Header.Get("X-Forwarded-Proto") != "https" ||
		in.Header.Get("X-9R-Via-Proxy") != "1" || in.Header.Get("X-9R-Peer-Token") != "" {
		t.Fatalf("legacy upstream received incorrect URL, method, or headers")
	}
}
