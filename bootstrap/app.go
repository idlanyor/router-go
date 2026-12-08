package bootstrap

import (
	"cmp"
	"fmt"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"irengrouter/gateway/commands"
	"irengrouter/gateway/database"
	"irengrouter/gateway/routes"
)

func Options(env *config.Env) (laravel.Options, error) {
	databaseURL := env.String("IR_DATABASE_URL", "sqlite:storage/irengrouter.sqlite")
	if !strings.HasPrefix(databaseURL, "sqlite:") {
		return laravel.Options{}, fmt.Errorf("IR_DATABASE_URL must use SQLite")
	}
	password := env.String("IR_DASHBOARD_PASSWORD", "")
	distPath := env.String("IR_WEB_DIST", "web/dist")
	legacyPort := env.Int("IR_LEGACY_PORT", 0)
	listenPort := env.Int("SERVER_PORT", 20132)
	if legacyPort < 0 || legacyPort > 65535 || legacyPort != 0 && legacyPort == listenPort {
		return laravel.Options{}, fmt.Errorf("IR_LEGACY_PORT must be a different valid port from SERVER_PORT")
	}
	if legacyPort != 0 {
		host := env.String("SERVER_HOST", "127.0.0.1")
		addr, err := netip.ParseAddr(host)
		if err != nil || !addr.IsLoopback() {
			return laravel.Options{}, fmt.Errorf("IR_LEGACY_PORT requires a loopback SERVER_HOST")
		}
	}
	openAI, err := configuredUpstream(env, "IR_OPENAI", "")
	if err != nil {
		return laravel.Options{}, err
	}
	anthropic, err := configuredUpstream(env, "IR_ANTHROPIC", "")
	if err != nil {
		return laravel.Options{}, err
	}
	codexOAuth, err := configuredOAuth(env, "IR_CODEX_OAUTH")
	if err != nil {
		return laravel.Options{}, err
	}
	claudeOAuth, err := configuredOAuth(env, "IR_CLAUDE_OAUTH")
	if err != nil {
		return laravel.Options{}, err
	}
	gateway := routes.Gateway{OpenAI: openAI, Anthropic: anthropic, CodexOAuth: codexOAuth, ClaudeOAuth: claudeOAuth}
	if env.String("IR_CLAUDE_API_KEY", "") != "" {
		claude, err := configuredUpstream(env, "IR_CLAUDE", "https://api.anthropic.com/v1")
		if err != nil {
			return laravel.Options{}, err
		}
		address, _ := netip.ParseAddr(claude.BaseURL.Hostname())
		if claude.BaseURL.Scheme != "https" && !address.IsLoopback() {
			return laravel.Options{}, fmt.Errorf("IR_CLAUDE_BASE_URL requires HTTPS or a loopback address")
		}
		gateway.ClaudeAPI = &claude
	}
	if file := env.String("IR_CLAUDE_PLATFORM_ACCESS_TOKEN_FILE", ""); file != "" {
		base := cmp.Or(env.String("IR_CLAUDE_PLATFORM_BASE_URL", ""), "https://api.anthropic.com/v1")
		target, err := database.ProviderURL(base)
		if err != nil {
			return laravel.Options{}, fmt.Errorf("IR_CLAUDE_PLATFORM_BASE_URL: %w", err)
		}
		address, _ := netip.ParseAddr(target.Hostname())
		if target.Scheme != "https" && !address.IsLoopback() {
			return laravel.Options{}, fmt.Errorf("IR_CLAUDE_PLATFORM_BASE_URL requires HTTPS or a loopback address")
		}
		gateway.ClaudePlatform = &routes.Upstream{BaseURL: target, AccessTokenFile: file}
	}
	for _, raw := range strings.Split(env.String("IR_TRUSTED_PROXIES", ""), ",") {
		if raw = strings.TrimSpace(raw); raw != "" {
			prefix, err := netip.ParsePrefix(raw)
			if err != nil {
				return laravel.Options{}, fmt.Errorf("IR_TRUSTED_PROXIES must contain comma-separated CIDR prefixes: %w", err)
			}
			gateway.TrustedProxies = append(gateway.TrustedProxies, prefix.Masked())
		}
	}
	for _, name := range strings.Split(env.String("IR_OPENAI_MODELS", ""), ",") {
		name = strings.TrimSpace(name)
		if name != "" && !slices.Contains(gateway.Models, name) {
			gateway.Models = append(gateway.Models, name)
		}
	}
	sharedCloudflareToken := strings.TrimSpace(env.String("CF_APITOKEN", ""))
	cloudflare := routes.CloudflareConfig{
		DNSToken:     cmp.Or(strings.TrimSpace(env.String("IR_CLOUDFLARE_DNS_API_TOKEN", "")), sharedCloudflareToken),
		AccountID:    cmp.Or(strings.TrimSpace(env.String("IR_CLOUDFLARE_ACCOUNT_ID", "")), strings.TrimSpace(env.String("CF_ACCID", ""))),
		GatewayToken: cmp.Or(strings.TrimSpace(env.String("IR_CLOUDFLARE_AI_GATEWAY_API_TOKEN", "")), sharedCloudflareToken),
		WorkersToken: cmp.Or(strings.TrimSpace(env.String("IR_CLOUDFLARE_WORKERS_AI_API_TOKEN", "")), sharedCloudflareToken),
		IPv4Only:     env.Bool("IR_CLOUDFLARE_IPV4_ONLY", false),
	}
	gateway.WorkersAI = cloudflare.WorkersAIUpstream()
	if err := env.Err(); err != nil {
		return laravel.Options{}, err
	}
	return laravel.Options{
		Env:        env,
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: database.Migrations,
		Commands:   []laravel.Command{commands.ImportLegacy{}, commands.ImportOAuth{}, commands.TakeOverOAuth{}},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			if legacyPort != 0 {
				m.Remove(middleware.HandleCORS{}, middleware.SpoofMethods{}, middleware.TrimStrings{}, middleware.ConvertEmptyStrings{})
			}
			m.Proxies = make([]string, 0, len(gateway.TrustedProxies))
			for _, prefix := range gateway.TrustedProxies {
				m.Proxies = append(m.Proxies, prefix.String())
			}
		},
		Configure: func(cfg *config.Config, env *config.Env) {
			cfg.Database = config.Database{Connection: config.Connection{URL: databaseURL}}
			cfg.Cache.Store = "memory"
			cfg.Filesystems = config.Filesystems{
				Default: "local",
				Disks:   map[string]config.Disk{"local": config.LocalDisk{Root: "storage/app/private"}},
			}
			if env.String("SERVER_PORT", "") == "" {
				cfg.Server.Port = 20132
			}
			if legacyPort != 0 {
				cfg.Server.Host = env.String("SERVER_HOST", "127.0.0.1")
			}
			if env.String("APP_URL", "") == "" {
				cfg.App.URL = fmt.Sprintf("http://127.0.0.1:%d", cfg.Server.Port)
			}
		},
		Routes: laravel.Routes{
			Bare: func(router *routing.Router, cfg *config.Config) {
				if legacyPort != 0 {
					routes.RegisterCompatibility(router.JSON(), legacyPort, gateway.TrustedProxies)
				} else {
					api := router.JSON()
					routes.Register(api)
					routes.RegisterDashboard(api, password, gateway)
					routes.RegisterCloudflare(api, cloudflare)
					routes.RegisterUsage(api)
					gateway.Register(api)
				}
				directory := distPath
				if !filepath.IsAbs(directory) {
					directory = filepath.Join(cfg.App.BasePath, directory)
				}
				router.Fallback(web.WrapHandler(routes.DashboardAssets(directory)))
			},
		},
	}, nil
}

func configuredOAuth(env *config.Env, prefix string) (*routes.OAuthProvider, error) {
	base, token, client := env.String(prefix+"_BASE_URL", ""), env.String(prefix+"_TOKEN_URL", ""), env.String(prefix+"_CLIENT_ID", "")
	authorize := env.String(prefix+"_AUTHORIZE_URL", "")
	if base == "" && token == "" && client == "" && authorize == "" {
		return nil, nil
	}
	if base == "" || token == "" || client == "" {
		return nil, fmt.Errorf("%s requires BASE_URL, TOKEN_URL, and CLIENT_ID", prefix)
	}
	upstream, err := database.ProviderURL(base)
	if err != nil {
		return nil, fmt.Errorf("%s_BASE_URL: %w", prefix, err)
	}
	endpoint, err := database.ProviderURL(token)
	if err != nil {
		return nil, fmt.Errorf("%s_TOKEN_URL: %w", prefix, err)
	}
	provider := &routes.OAuthProvider{BaseURL: upstream, TokenURL: endpoint, ClientID: client}
	scope := "org:create_api_key user:profile user:inference"
	if prefix == "IR_CODEX_OAUTH" {
		provider.FormTokenRequest = true
		scope = "openid profile email offline_access"
	}
	provider.Scope = env.String(prefix+"_SCOPE", scope)
	if authorize != "" {
		provider.AuthorizeURL, err = database.ProviderURL(authorize)
		if err != nil {
			return nil, fmt.Errorf("%s_AUTHORIZE_URL: %w", prefix, err)
		}
	}
	for name, target := range map[string]*url.URL{"BASE_URL": upstream, "TOKEN_URL": endpoint, "AUTHORIZE_URL": provider.AuthorizeURL} {
		if target != nil {
			address, _ := netip.ParseAddr(target.Hostname())
			if target.Scheme != "https" && !address.IsLoopback() {
				return nil, fmt.Errorf("%s_%s requires HTTPS or a loopback address", prefix, name)
			}
		}
	}
	return provider, nil
}

func configuredUpstream(env *config.Env, prefix, defaultURL string) (routes.Upstream, error) {
	upstream := routes.Upstream{APIKey: env.String(prefix+"_API_KEY", "")}
	raw := env.String(prefix+"_BASE_URL", defaultURL)
	if raw == "" {
		raw = defaultURL
	}
	if raw != "" {
		parsed, err := database.ProviderURL(raw)
		if err != nil {
			return routes.Upstream{}, fmt.Errorf("%s_BASE_URL: %w", prefix, err)
		}
		upstream.BaseURL = parsed
	}
	return upstream, nil
}
