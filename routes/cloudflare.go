package routes

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

const cloudflareAPI = "https://api.cloudflare.com/client/v4"
const cloudflarePageSize = 25

type CloudflareConfig struct {
	DNSToken     string
	AccountID    string
	GatewayToken string
	WorkersToken string
	IPv4Only     bool
}

func (cfg CloudflareConfig) WorkersAIUpstream() *Upstream {
	if cfg.WorkersToken == "" || !validCloudflareID(cfg.AccountID) {
		return nil
	}
	base, _ := url.Parse(cloudflareAPI + "/accounts/" + cfg.AccountID + "/ai/v1")
	return &Upstream{BaseURL: base, APIKey: cfg.WorkersToken, client: cfg.httpClient(0)}
}

func (gateway Gateway) workersAIStatus(ctx context.Context, base string) (int, error) {
	upstream := gateway.WorkersAI
	if upstream == nil || upstream.BaseURL.String() != base {
		return 0, errProviderUnavailable
	}
	path := strings.TrimSuffix(strings.TrimPrefix(upstream.BaseURL.Path, "/client/v4"), "/v1") + "/models/search"
	client := cloudflareClient{token: upstream.APIKey, http: cloudflareHTTP}
	if upstream.client != nil {
		client.http = &http.Client{
			Transport: upstream.client.Transport, CheckRedirect: upstream.client.CheckRedirect, Timeout: cloudflareHTTP.Timeout,
		}
	}
	_, failure := client.request(ctx, http.MethodGet, path, url.Values{"per_page": {"1"}}, nil)
	if failure != nil {
		return failure.Status, nil
	}
	return http.StatusOK, nil
}

var cloudflareHTTP = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (cfg CloudflareConfig) httpClient(timeout time.Duration) *http.Client {
	if !cfg.IPv4Only {
		return nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 2 * time.Minute
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = func(ctx context.Context, _, address string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp4", address)
	}
	return &http.Client{Transport: transport, CheckRedirect: cloudflareHTTP.CheckRedirect, Timeout: timeout}
}

type cloudflareClient struct {
	token string
	http  *http.Client
}

type cloudflareResult struct {
	Result     json.RawMessage `json:"result"`
	ResultInfo json.RawMessage `json:"result_info,omitempty"`
}

func RegisterCloudflare(router *routing.Router, cfg CloudflareConfig) {
	cfg.AccountID = strings.TrimSpace(cfg.AccountID)
	client := cfg.httpClient(cloudflareHTTP.Timeout)
	if client == nil {
		client = cloudflareHTTP
	}
	dns := cloudflareClient{token: strings.TrimSpace(cfg.DNSToken), http: client}
	gateway := cloudflareClient{token: strings.TrimSpace(cfg.GatewayToken), http: client}
	workers := cloudflareClient{token: strings.TrimSpace(cfg.WorkersToken), http: client}
	accountPath := ""
	if validCloudflareID(cfg.AccountID) {
		accountPath = "/accounts/" + cfg.AccountID
	}
	api := router.Middleware(web.MiddlewareFunc(requireDashboard))
	const prefix = "/api/cloudflare"
	api.Get(prefix+"/status", func(*web.Request) *web.Response {
		return web.JSON(map[string]bool{
			"dns":       dns.token != "",
			"aiGateway": accountPath != "" && gateway.token != "",
			"workersAI": accountPath != "" && workers.token != "",
		})
	})
	api.Get(prefix+"/zones", dns.dnsRoute("/zones", "name"))
	const records = "/zones/{zone}/dns_records"
	api.Get(prefix+records, dns.dnsRoute(records, "search"))
	api.Post(prefix+records, dns.dnsRoute(records))
	api.Patch(prefix+records+"/{record}", dns.dnsRoute(records+"/{record}"))
	api.Delete(prefix+records+"/{record}", dns.dnsRoute(records+"/{record}"))

	registerCloudflareAI(api, accountPath, gateway, workers)
}

func validCloudflareID(id string) bool {
	_, err := hex.DecodeString(id)
	return len(id) == 32 && err == nil
}

func (client cloudflareClient) dnsRoute(path string, filters ...string) web.Handler {
	return func(r *web.Request) *web.Response {
		target := path
		for _, param := range []string{"zone", "record"} {
			placeholder := "{" + param + "}"
			if strings.Contains(target, placeholder) {
				id := r.PathValue(param)
				if !validCloudflareID(id) {
					return dashboardError(http.StatusBadRequest, "Invalid Cloudflare "+param+" ID")
				}
				target = strings.Replace(target, placeholder, id, 1)
			}
		}

		var body []byte
		var query url.Values
		switch r.Method {
		case http.MethodGet:
			var err error
			query, err = cloudflareListQuery(r, filters...)
			if err != nil {
				return dashboardError(http.StatusBadRequest, err.Error())
			}
		case http.MethodPost, http.MethodPatch:
			fields, err := cloudflareInput(r)
			if err != nil {
				return dashboardError(http.StatusBadRequest, err.Error())
			}
			body, _ = json.Marshal(fields)
		}
		result, failure := client.request(r.Context(), r.Method, target, query, body)
		if failure != nil {
			return failure
		}
		return cloudflareResponse(r, result)
	}
}

func cloudflareInput(r *web.Request) (map[string]json.RawMessage, error) {
	if !r.IsJSON() {
		return nil, errors.New("Send a JSON object")
	}
	// Read the original bytes to preserve significant whitespace in DNS values.
	const maxInput = 64 << 10
	body, err := io.ReadAll(io.LimitReader(r.Request.Body, maxInput+1))
	if err != nil || len(body) > maxInput {
		return nil, errors.New("Invalid or oversized request body")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || len(fields) == 0 {
		return nil, errors.New("Send a non-empty JSON object")
	}
	return fields, nil
}

func cloudflareListQuery(r *web.Request, filters ...string) (url.Values, error) {
	query := url.Values{"page": {"1"}, "per_page": {strconv.Itoa(cloudflarePageSize)}}
	input := r.URL.Query()
	if raw := input.Get("page"); raw != "" {
		page, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || page < 1 {
			return nil, errors.New("Invalid page number")
		}
		query.Set("page", strconv.FormatInt(page, 10))
	}
	for _, filter := range filters {
		if value := strings.TrimSpace(input.Get(filter)); value != "" {
			query.Set(filter, value)
		}
	}
	return query, nil
}

func cloudflareResponse(r *web.Request, result cloudflareResult) *web.Response {
	response := web.JSON(result)
	if r.Method == http.MethodPost {
		return response.WithStatus(http.StatusCreated)
	}
	return response
}

func (client cloudflareClient) request(ctx context.Context, method, path string, query url.Values, body []byte) (cloudflareResult, *web.Response) {
	var result cloudflareResult
	if client.token == "" {
		return result, dashboardError(http.StatusServiceUnavailable, "Configure the Cloudflare API token on the gateway")
	}
	target := cloudflareAPI + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return result, dashboardError(http.StatusBadGateway, "Could not prepare the Cloudflare API request")
	}
	request.Header.Set("Authorization", "Bearer "+client.token)
	request.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.http.Do(request)
	if err != nil {
		return result, dashboardError(http.StatusBadGateway, "Could not reach the Cloudflare API")
	}
	defer response.Body.Close()

	var envelope struct {
		cloudflareResult
		Success bool
		Errors  []struct {
			Message string
		}
	}
	const maxOutput = 8 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, maxOutput+1))
	if err != nil || len(data) > maxOutput {
		return result, dashboardError(http.StatusBadGateway, "Could not read the Cloudflare API response")
	}
	decodeErr := json.Unmarshal(data, &envelope)
	if response.StatusCode >= 200 && response.StatusCode < 300 && decodeErr == nil && envelope.Success && len(envelope.Result) != 0 {
		return envelope.cloudflareResult, nil
	}
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return result, dashboardError(http.StatusForbidden, "Check the Cloudflare API token permissions and resource scope")
	case http.StatusTooManyRequests:
		failure := dashboardError(http.StatusTooManyRequests, "Cloudflare rate limit reached")
		if retry := response.Header.Get("Retry-After"); retry != "" {
			failure = failure.WithHeader("Retry-After", retry)
		}
		return result, failure
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		message := fmt.Sprintf("Cloudflare rejected the request (%d)", response.StatusCode)
		if len(envelope.Errors) > 0 && envelope.Errors[0].Message != "" {
			message = strings.ReplaceAll(envelope.Errors[0].Message, client.token, "[redacted]")
		}
		return result, dashboardError(response.StatusCode, message)
	default:
		return result, dashboardError(http.StatusBadGateway, "Cloudflare did not return a valid success response")
	}
}

var cloudflareGatewayID = regexp.MustCompile(`^[a-z0-9_]+(-[a-z0-9_]+)*$`)

func validCloudflareGatewayID(id string) bool {
	return len(id) <= 64 && cloudflareGatewayID.MatchString(id)
}
