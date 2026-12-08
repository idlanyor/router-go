package routes

import (
	"net"
	"net/url"
	"strings"

	"go.laravel.com/web"
)

func cors(r *web.Request, response *web.Response) *web.Response {
	response.Header.Add("Vary", "Origin")
	origin := r.Header.Get("Origin")
	originURL, err := url.Parse(origin)
	if err != nil || originURL.Hostname() == "" {
		return response
	}

	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	name := originURL.Hostname()
	switch strings.ToLower(name) {
	case "localhost", "127.0.0.1", "::1":
	default:
		if !strings.EqualFold(name, strings.Trim(host, "[]")) {
			return response
		}
	}
	return response.WithHeader("Access-Control-Allow-Origin", origin).
		WithHeader("Access-Control-Allow-Credentials", "true")
}

func preflight(r *web.Request) *web.Response {
	response := cors(r, web.NoContent())
	if response.Header.Get("Access-Control-Allow-Origin") != "" {
		response.WithHeader("Access-Control-Allow-Methods", r.Header.Get("Access-Control-Request-Method")).
			WithHeader("Access-Control-Allow-Headers", "Content-Type, Authorization, x-api-key, x-goog-api-key, anthropic-version, anthropic-beta, x-9r-cli-token")
	}
	return response
}
