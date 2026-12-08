package routes

import (
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strconv"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// RegisterCompatibility keeps the Bun API contracts and sessions behind the Go ingress.
func RegisterCompatibility(router *routing.Router, legacyPort int, trustedProxies []netip.Prefix) {
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(legacyPort))}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DisableCompression = true
	transport.MaxIdleConnsPerHost = 32
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			p.Out.Host = p.In.Host

			// Only the configured ingress proxy may supply a visitor address or scheme.
			scheme := "http"
			if p.In.TLS != nil || trustedProxy(p.In, trustedProxies) && p.In.Header.Get("X-Forwarded-Proto") == "https" {
				scheme = "https"
			}
			p.Out.Header.Del("CF-Connecting-IP")
			p.Out.Header.Del("X-Real-IP")
			p.Out.Header.Del("X-9R-Peer-Token")
			p.Out.Header.Del("X-9R-Real-IP")
			p.Out.Header.Set("X-9R-Via-Proxy", "1")
			if ip := sourceIP(p.In, trustedProxies); ip != "" {
				p.Out.Header.Set("X-Forwarded-For", ip)
				p.Out.Header.Set("X-Real-IP", ip)
			}
			p.Out.Header.Set("X-Forwarded-Proto", scheme)
			p.Out.Header.Set("X-Forwarded-Host", p.In.Host)
			p.Out.Header.Add("Via", "1.1 irengrouter-go")
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Add("Via", "1.1 irengrouter-go")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			w.Header().Set("Via", "1.1 irengrouter-go")
			writeGatewayJSON(w, http.StatusBadGateway, map[string]string{"error": "IrengRouter upstream unavailable"})
		},
	}
	api := router.Timeout(0).Limits(web.Limits{
		Body: 100 << 20, Uploads: 100 << 20, Fields: web.NoLimit, Files: web.NoLimit,
	})
	for _, prefix := range []string{"/api", "/v1", "/v1beta"} {
		api.Handle(prefix, proxy)
		api.Handle(prefix+"/{path...}", proxy)
	}
}
