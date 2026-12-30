package routes

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/rate"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"golang.org/x/crypto/bcrypt"

	"irengrouter/gateway/database"
)

const dashboardCookie = "irengrouter_go_session"
const sessionLifetime = 24 * time.Hour

func RegisterDashboard(router *routing.Router, password string, gateway Gateway) {
	router.Get("/api/init", func(*web.Request) *web.Response { return web.Text("Initialized") })
	router.Get("/api/auth/status", func(r *web.Request) *web.Response {
		configured, err := dashboardPasswordConfigured(r, password)
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(map[string]any{
			"requireLogin": true, "authMode": "password",
			"hasPassword": configured, "authenticated": authenticated(r),
		}).WithHeader("Cache-Control", "no-store")
	})
	router.Post("/api/auth/login", login(password))
	router.Post("/api/auth/logout", func(r *web.Request) *web.Response {
		if !sameOrigin(r) {
			return dashboardError(http.StatusForbidden, "Forbidden")
		}
		return web.JSON(map[string]bool{"success": true}).WithHeader("Set-Cookie", sessionCookie(r, "", -1).String())
	})
	router.Get("/api/settings/require-login", func(*web.Request) *web.Response {
		return web.JSON(map[string]bool{"requireLogin": true})
	})
	protected := router.Middleware(web.MiddlewareFunc(requireDashboard))
	protected.Get("/api/settings", readSettings(password))
	protected.Patch("/api/settings", updateSettings(password))
	registerCombos(protected)
	gateway.registerCatalog(protected)
	gateway.registerDashboardOAuth(protected)
	gateway.registerQuota(router, protected)
	gateway.registerProbes(protected)
	registerCatalogWrites(protected)
	gateway.registerPlayground(protected)
	registerProviderAdmin(protected)
	protected.Get("/api/keys", listKeys)
	protected.Post("/api/keys", createKey)
	protected.Get("/api/keys/{id}", readKey)
	protected.Put("/api/keys/{id}", updateKey)
	protected.Delete("/api/keys/{id}", deleteKey)
}

func dashboardPasswordConfigured(r *web.Request, password string) (bool, error) {
	if password != "" {
		return true, nil
	}
	hash, err := database.LegacyDashboardPassword(r.Context())
	return hash != "", err
}

func login(password string) web.Handler {
	expected := sha256.Sum256([]byte(password))
	return func(r *web.Request) *web.Response {
		if !sameOrigin(r) || !r.IsJSON() {
			return dashboardError(http.StatusForbidden, "Forbidden")
		}
		var input struct {
			Password string `json:"password"`
		}
		if err := r.JSONInto(&input); err != nil {
			return dashboardError(http.StatusBadRequest, "Invalid request")
		}
		rateKey := "irengrouter-dashboard-login:" + r.IP()
		if _, err := rate.Attempt(r.Context(), rateKey, rate.PerMinute(5)); err != nil {
			return web.Fail(err)
		}
		var valid bool
		if password == "" {
			hash, err := database.LegacyDashboardPassword(r.Context())
			if err != nil {
				return web.Fail(err)
			}
			if hash == "" {
				return dashboardError(http.StatusServiceUnavailable, "Set IR_DASHBOARD_PASSWORD or import a dashboard password")
			}
			valid = bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) == nil
		} else {
			submitted := sha256.Sum256([]byte(input.Password))
			valid = subtle.ConstantTimeCompare(submitted[:], expected[:]) == 1
		}
		if !valid {
			return dashboardError(http.StatusUnauthorized, "Invalid password")
		}
		token, err := crypt.Encrypt(r.Context(), time.Now().Add(sessionLifetime).Unix())
		if err != nil {
			return web.Fail(err)
		}
		_ = rate.Clear(r.Context(), rateKey)
		return web.JSON(map[string]bool{"success": true, "mustChangePassword": false}).
			WithHeader("Set-Cookie", sessionCookie(r, token, int(sessionLifetime.Seconds())).String()).
			WithHeader("Cache-Control", "no-store")
	}
}

func sessionCookie(r *web.Request, token string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name: dashboardCookie, Value: token, MaxAge: maxAge, Path: "/",
		HttpOnly: true, Secure: r.IsSecure(), SameSite: http.SameSiteLaxMode,
	}
}

func authenticated(r *web.Request) bool {
	cookie, err := r.Request.Cookie(dashboardCookie)
	if err != nil {
		return false
	}
	expiry, err := crypt.Decrypt[int64](r.Context(), cookie.Value)
	return err == nil && time.Now().Unix() < expiry
}

func sameOrigin(r *web.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	return err == nil && strings.EqualFold(parsed.Host, r.Host)
}

func requireDashboard(r *web.Request, next web.Next) *web.Response {
	if !sameOrigin(r) {
		return dashboardError(http.StatusForbidden, "Forbidden")
	}
	if !authenticated(r) {
		return dashboardError(http.StatusUnauthorized, "Unauthorized")
	}
	return next(r).WithHeader("Cache-Control", "no-store")
}

func listKeys(r *web.Request) *web.Response {
	keys, err := database.ListKeys(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string][]database.Key{"keys": keys})
}

func createKey(r *web.Request) *web.Response {
	input, err := r.JSON[database.KeyInput]()
	if err != nil || input.Name == nil || strings.TrimSpace(*input.Name) == "" {
		return dashboardError(http.StatusBadRequest, "Name is required")
	}
	key, err := database.CreateKey(r.Context(), input)
	if err != nil {
		return handleKeyError(err)
	}
	return web.Created(key)
}

func readKey(r *web.Request) *web.Response {
	key, err := database.KeyByID(r.Context(), r.PathValue("id"))
	if err != nil {
		return handleKeyError(err)
	}
	return web.JSON(map[string]database.Key{"key": key})
}

func updateKey(r *web.Request) *web.Response {
	input, err := r.JSON[database.KeyInput]()
	if err != nil || (input.Name != nil && strings.TrimSpace(*input.Name) == "") {
		return dashboardError(http.StatusBadRequest, "Invalid key options")
	}
	key, err := database.UpdateKey(r.Context(), r.PathValue("id"), input)
	if err != nil {
		return handleKeyError(err)
	}
	return web.JSON(map[string]database.Key{"key": key})
}

func deleteKey(r *web.Request) *web.Response {
	deleted, err := database.DeleteKey(r.Context(), r.PathValue("id"))
	if err != nil {
		return web.Fail(err)
	}
	if !deleted {
		return dashboardError(http.StatusNotFound, "Key not found")
	}
	return web.JSON(map[string]string{"message": "Key deleted successfully"})
}

func handleKeyError(err error) *web.Response {
	if errors.Is(err, database.ErrInvalidModels) {
		return dashboardError(http.StatusBadRequest, err.Error())
	}
	var missing *db.NotFoundError
	if errors.As(err, &missing) {
		return dashboardError(http.StatusNotFound, "Key not found")
	}
	return web.Fail(err)
}

func dashboardError(status int, message string) *web.Response {
	return web.JSON(map[string]string{"error": message}).WithStatus(status)
}
