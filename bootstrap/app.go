package bootstrap

import (
	"fmt"
	"net/netip"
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
	distPath := env.String("IR_WEB_DIST", "../web/dist")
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
	openAI, err := configuredUpstream(env, "IR_OPENAI")
	if err != nil {
		return laravel.Options{}, err
	}
	anthropic, err := configuredUpstream(env, "IR_ANTHROPIC")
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
	if base == "" && token == "" && client == "" {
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
	for _, endpoint := range []struct{ name, scheme, host string }{
		{"BASE_URL", upstream.Scheme, upstream.Hostname()}, {"TOKEN_URL", endpoint.Scheme, endpoint.Hostname()},
	} {
		address, _ := netip.ParseAddr(endpoint.host)
		if endpoint.scheme != "https" && !address.IsLoopback() {
			return nil, fmt.Errorf("%s_%s requires HTTPS or a loopback address", prefix, endpoint.name)
		}
	}
	return &routes.OAuthProvider{BaseURL: upstream, TokenURL: endpoint, ClientID: client}, nil
}

func configuredUpstream(env *config.Env, prefix string) (routes.Upstream, error) {
	upstream := routes.Upstream{APIKey: env.String(prefix+"_API_KEY", "")}
	if raw := env.String(prefix+"_BASE_URL", ""); raw != "" {
		parsed, err := database.ProviderURL(raw)
		if err != nil {
			return routes.Upstream{}, fmt.Errorf("%s_BASE_URL: %w", prefix, err)
		}
		upstream.BaseURL = parsed
	}
	return upstream, nil
}
