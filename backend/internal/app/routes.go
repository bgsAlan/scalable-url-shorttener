package app

import (
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"scalable-url-shortener/backend/internal/developer"
	"scalable-url-shortener/backend/internal/httpx"
	"scalable-url-shortener/backend/internal/observability"
)

// AuthMode describes the authentication contract required for a route.
type AuthMode string

const (
	AuthPublic   AuthMode = "public"
	AuthOptional AuthMode = "optional"
	AuthRequired AuthMode = "auth"
	AuthAdmin    AuthMode = "admin"
	AuthAPIKey   AuthMode = "api_key"
)

// RouteEntry documents a single HTTP route registered by the application.
type RouteEntry struct {
	Method string
	Path   string
	Module string
	Auth   AuthMode
	Scope  string
}

// HealthResponse defines the JSON contract returned by GET /api/health.
type HealthResponse struct {
	Status string `json:"status"`
}

// ReadinessResponse defines the JSON contract returned by GET /api/ready.
type ReadinessResponse struct {
	Status     string `json:"status"`
	Database   string `json:"database"`
	Cache      string `json:"cache"`
	InstanceID string `json:"instanceId,omitempty"`
}

// RouteManifest is the canonical API route contract shared across modules and verified by tests.
func RouteManifest() []RouteEntry {
	return []RouteEntry{
		// System health, readiness & observability metrics
		{Method: http.MethodGet, Path: "/api/health", Module: "system", Auth: AuthPublic},
		{Method: http.MethodGet, Path: "/api/ready", Module: "system", Auth: AuthPublic},
		{Method: http.MethodGet, Path: "/metrics", Module: "system", Auth: AuthPublic},

		// Auth
		{Method: http.MethodPost, Path: "/api/auth/register", Module: "auth", Auth: AuthPublic},
		{Method: http.MethodPost, Path: "/api/auth/login", Module: "auth", Auth: AuthPublic},
		{Method: http.MethodPost, Path: "/api/auth/refresh", Module: "auth", Auth: AuthPublic},
		{Method: http.MethodPost, Path: "/api/auth/logout", Module: "auth", Auth: AuthPublic},
		{Method: http.MethodGet, Path: "/api/auth/me", Module: "auth", Auth: AuthRequired},

		// Profile
		{Method: http.MethodGet, Path: "/api/profile", Module: "profile", Auth: AuthRequired},
		{Method: http.MethodPut, Path: "/api/profile", Module: "profile", Auth: AuthRequired},
		{Method: http.MethodPut, Path: "/api/profile/password", Module: "profile", Auth: AuthRequired},
		{Method: http.MethodDelete, Path: "/api/profile", Module: "profile", Auth: AuthRequired},

		// Access & RBAC
		{Method: http.MethodGet, Path: "/api/access/me", Module: "access", Auth: AuthOptional},
		{Method: http.MethodGet, Path: "/api/admin/users", Module: "access", Auth: AuthAdmin},
		{Method: http.MethodPut, Path: "/api/admin/users/{id}/role", Module: "access", Auth: AuthAdmin},
		{Method: http.MethodDelete, Path: "/api/admin/users/{id}", Module: "access", Auth: AuthAdmin},

		// Shortener & Tags
		{Method: http.MethodPost, Path: "/api/urls", Module: "shortener", Auth: AuthOptional},
		{Method: http.MethodGet, Path: "/api/urls/check", Module: "shortener", Auth: AuthOptional},
		{Method: http.MethodGet, Path: "/api/urls/generate", Module: "shortener", Auth: AuthOptional},
		{Method: http.MethodGet, Path: "/api/urls/quota", Module: "shortener", Auth: AuthOptional},
		{Method: http.MethodGet, Path: "/api/urls/resolve/{code}", Module: "shortener", Auth: AuthOptional},
		{Method: http.MethodGet, Path: "/api/urls/status/{code}", Module: "shortener", Auth: AuthOptional},
		{Method: http.MethodGet, Path: "/api/urls", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/urls/{id}", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPut, Path: "/api/urls/{id}", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPost, Path: "/api/urls/{id}/activate", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPost, Path: "/api/urls/{id}/deactivate", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPost, Path: "/api/urls/{id}/validate", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPut, Path: "/api/urls/{id}/expiration", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPut, Path: "/api/urls/{id}/password", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPut, Path: "/api/urls/{id}/redirect-code", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPost, Path: "/api/urls/{code}/unlock", Module: "shortener", Auth: AuthOptional},
		{Method: http.MethodDelete, Path: "/api/urls/{id}", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/s/{code}", Module: "shortener", Auth: AuthPublic},
		{Method: http.MethodPost, Path: "/s/{code}", Module: "shortener", Auth: AuthPublic},
		{Method: http.MethodPost, Path: "/api/urls/bulk", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/urls/qr/{code}", Module: "shortener", Auth: AuthOptional},
		{Method: http.MethodGet, Path: "/api/urls/qr/id/{id}", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPut, Path: "/api/urls/{id}/tags", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/tags", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodPost, Path: "/api/tags", Module: "shortener", Auth: AuthRequired},
		{Method: http.MethodDelete, Path: "/api/tags/{id}", Module: "shortener", Auth: AuthRequired},

		// Custom Domains
		{Method: http.MethodPost, Path: "/api/domains", Module: "domain", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/domains", Module: "domain", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/domains/{id}", Module: "domain", Auth: AuthRequired},
		{Method: http.MethodPost, Path: "/api/domains/{id}/verify", Module: "domain", Auth: AuthRequired},
		{Method: http.MethodDelete, Path: "/api/domains/{id}", Module: "domain", Auth: AuthRequired},

		// Analytics
		{Method: http.MethodGet, Path: "/api/analytics/overview", Module: "analytics", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/analytics/links/{id}", Module: "analytics", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/analytics/live", Module: "analytics", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/analytics/stream", Module: "analytics", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/analytics/export", Module: "analytics", Auth: AuthRequired},

		// Developer API Management (4.1, 4.3, 4.4)
		{Method: http.MethodGet, Path: "/api/openapi.json", Module: "developer", Auth: AuthPublic},
		{Method: http.MethodPost, Path: "/api/developer/keys", Module: "developer", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/developer/keys", Module: "developer", Auth: AuthRequired},
		{Method: http.MethodDelete, Path: "/api/developer/keys/{id}", Module: "developer", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/developer/usage", Module: "developer", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/developer/webhooks", Module: "developer", Auth: AuthRequired},
		{Method: http.MethodPost, Path: "/api/developer/webhooks", Module: "developer", Auth: AuthRequired},
		{Method: http.MethodPut, Path: "/api/developer/webhooks/{id}", Module: "developer", Auth: AuthRequired},
		{Method: http.MethodDelete, Path: "/api/developer/webhooks/{id}", Module: "developer", Auth: AuthRequired},
		{Method: http.MethodPost, Path: "/api/developer/webhooks/{id}/test", Module: "developer", Auth: AuthRequired},
		{Method: http.MethodGet, Path: "/api/developer/webhooks/{id}/deliveries", Module: "developer", Auth: AuthRequired},

		// Public REST API v1 (4.2)
		{Method: http.MethodPost, Path: "/api/v1/links", Module: "public_api", Auth: AuthAPIKey, Scope: developer.ScopeLinksWrite},
		{Method: http.MethodGet, Path: "/api/v1/links", Module: "public_api", Auth: AuthAPIKey, Scope: developer.ScopeLinksRead},
		{Method: http.MethodGet, Path: "/api/v1/links/{id}", Module: "public_api", Auth: AuthAPIKey, Scope: developer.ScopeLinksRead},
		{Method: http.MethodPut, Path: "/api/v1/links/{id}", Module: "public_api", Auth: AuthAPIKey, Scope: developer.ScopeLinksWrite},
		{Method: http.MethodDelete, Path: "/api/v1/links/{id}", Module: "public_api", Auth: AuthAPIKey, Scope: developer.ScopeLinksWrite},
		{Method: http.MethodGet, Path: "/api/v1/links/{id}/analytics", Module: "public_api", Auth: AuthAPIKey, Scope: developer.ScopeAnalyticsRead},

		// Abuse Reports (public submission) & Administration (5.1 - 5.4)
		{Method: http.MethodPost, Path: "/api/abuse/reports", Module: "admin", Auth: AuthPublic},
		{Method: http.MethodGet, Path: "/api/admin/users/directory", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodPost, Path: "/api/admin/users/{id}/suspend", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodPost, Path: "/api/admin/users/{id}/restore", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodGet, Path: "/api/admin/links", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodPost, Path: "/api/admin/links/{id}/block", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodPost, Path: "/api/admin/links/{id}/unblock", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodDelete, Path: "/api/admin/links/{id}", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodGet, Path: "/api/admin/abuse/reports", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodPost, Path: "/api/admin/abuse/reports/{id}/review", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodPost, Path: "/api/admin/abuse/reports/{id}/resolve", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodGet, Path: "/api/admin/system/overview", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodGet, Path: "/api/admin/system/traffic", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodGet, Path: "/api/admin/system/health", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodGet, Path: "/api/admin/system/metrics", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodGet, Path: "/api/admin/system/errors", Module: "admin", Auth: AuthAdmin},
		{Method: http.MethodGet, Path: "/api/admin/audit-logs", Module: "admin", Auth: AuthAdmin},
	}
}

// NewRouter builds the HTTP handler with middleware stack and all module routes.
func NewRouter(c *Container) http.Handler {
	mux := http.NewServeMux()
	c.registerSystemRoutes(mux)
	c.registerAuthRoutes(mux)
	c.registerProfileRoutes(mux)
	c.registerAccessRoutes(mux)
	c.registerShortenerRoutes(mux)
	c.registerDomainRoutes(mux)
	c.registerAnalyticsRoutes(mux)
	c.registerDeveloperRoutes(mux)
	c.registerPublicAPIRoutes(mux)
	c.registerAdminRoutes(mux)

	return NewRouterWithHandler(c, mux)
}

// NewRouterWithHandler wraps an arbitrary handler with the exact production middleware stack.
func NewRouterWithHandler(c *Container, handler http.Handler) http.Handler {
	root := handler
	root = httpx.CORS(c.Config.CORSAllowedOrigins)(root)
	root = httpx.SecurityHeaders(c.Config.AppEnv == "production")(root)
	root = instanceHeader(c.Config.InstanceID)(root)
	if c.ErrorTracker != nil {
		root = trackErrors(c.ErrorTracker)(root)
	}
	if c.Metrics != nil {
		root = c.Metrics.Middleware(root)
	}
	root = httpx.RequestLogger(c.Logger)(root)
	root = httpx.Recover(c.Logger)(root)
	root = httpx.RequestID()(root)
	return root
}

type errorStatusWriter struct {
	http.ResponseWriter
	status int
}

func (w *errorStatusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *errorStatusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func trackErrors(tracker *observability.ErrorTracker) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := &errorStatusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			if rec.status >= http.StatusInternalServerError {
				tracker.Record(observability.ErrorEvent{
					RequestID: httpx.RequestIDFromContext(r.Context()),
					Method:    r.Method,
					Path:      r.URL.Path,
					Status:    rec.status,
					Message:   fmt.Sprintf("HTTP %d %s", rec.status, http.StatusText(rec.status)),
				})
			}
		})
	}
}

func instanceHeader(instanceID string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if instanceID == "" {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Instance-Id", instanceID)
			next.ServeHTTP(w, r)
		})
	}
}

func (c *Container) limitIP(scope string, limit int, window time.Duration, h http.Handler) http.Handler {
	if c.IPRateLimit == nil {
		return h
	}
	return c.IPRateLimit.Middleware(scope, limit, window, h)
}

func (c *Container) registerSystemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", c.healthHandler)
	mux.HandleFunc("GET /api/ready", c.readyHandler)
	mux.HandleFunc("GET /metrics", c.metricsHandler)
}

func (c *Container) readyHandler(w http.ResponseWriter, r *http.Request) {
	dbStatus := "ok"
	cacheStatus := "disabled"
	if c.CacheActive {
		cacheStatus = "connected"
	}
	status := http.StatusOK
	overall := "ready"
	if err := c.PingDB(r.Context()); err != nil {
		dbStatus = "down"
		overall = "not_ready"
		status = http.StatusServiceUnavailable
	}
	instanceID := c.Config.InstanceID
	if c.Config.AppEnv == "production" {
		instanceID = ""
	}
	httpx.WriteJSON(w, status, ReadinessResponse{
		Status:     overall,
		Database:   dbStatus,
		Cache:      cacheStatus,
		InstanceID: instanceID,
	})
}

func (c *Container) metricsHandler(w http.ResponseWriter, r *http.Request) {
	if token := strings.TrimSpace(c.Config.MetricsToken); token != "" {
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if len(authHeader) <= len(prefix) || !strings.EqualFold(authHeader[:len(prefix)], prefix) {
			httpx.WriteError(w, http.StatusUnauthorized, "Metrics token diperlukan.")
			return
		}
		provided := strings.TrimSpace(authHeader[len(prefix):])
		if subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			httpx.WriteError(w, http.StatusForbidden, "Metrics token tidak valid.")
			return
		}
	} else if c.Config.AppEnv == "production" {
		peerIP := net.ParseIP(httpx.RemotePeerIP(r))
		if peerIP == nil || (!peerIP.IsLoopback() && !peerIP.IsPrivate()) {
			httpx.WriteError(w, http.StatusForbidden, "Akses metrics hanya diizinkan dari jaringan internal.")
			return
		}
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	if c.Metrics == nil {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write([]byte(c.Metrics.RenderPrometheus()))
}

func (c *Container) adminMetricsHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if c.Metrics == nil {
		httpx.WriteJSON(w, http.StatusOK, observability.MetricsSnapshot{})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c.Metrics.Snapshot())
}

func (c *Container) adminErrorsHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if c.ErrorTracker == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"errors": []observability.ErrorEvent{}})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"errors": c.ErrorTracker.Recent(50)})
}

func (c *Container) healthHandler(w http.ResponseWriter, r *http.Request) {
	if err := c.PingDB(r.Context()); err != nil {
		if c.Logger != nil {
			c.Logger.Error("health check failed", "error", err)
		}
		httpx.WriteError(w, http.StatusServiceUnavailable, "Database tidak tersedia.")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
}

func (c *Container) registerAuthRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/auth/register", c.limitIP("auth_register", 5, time.Minute, http.HandlerFunc(c.AuthHandler.Register)))
	mux.Handle("POST /api/auth/login", c.limitIP("auth_login", 10, time.Minute, http.HandlerFunc(c.AuthHandler.Login)))
	mux.Handle("POST /api/auth/refresh", c.limitIP("auth_refresh", 20, time.Minute, http.HandlerFunc(c.AuthHandler.Refresh)))
	mux.HandleFunc("POST /api/auth/logout", c.AuthHandler.Logout)
	mux.Handle("GET /api/auth/me", c.RequireAuth(http.HandlerFunc(c.AuthHandler.Me)))
}

func (c *Container) registerProfileRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/profile", c.RequireAuth(http.HandlerFunc(c.ProfileHandler.GetProfile)))
	mux.Handle("PUT /api/profile", c.RequireAuth(http.HandlerFunc(c.ProfileHandler.UpdateProfile)))
	mux.Handle("PUT /api/profile/password", c.RequireAuth(http.HandlerFunc(c.ProfileHandler.ChangePassword)))
	mux.Handle("DELETE /api/profile", c.RequireAuth(http.HandlerFunc(c.ProfileHandler.DeleteAccount)))
}

func (c *Container) registerAccessRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/access/me", c.OptionalAuth(http.HandlerFunc(c.AccessHandler.Overview)))
	mux.Handle("GET /api/admin/users", c.RequireAdmin(http.HandlerFunc(c.AccessHandler.ListUsers)))
	mux.Handle("PUT /api/admin/users/{id}/role", c.RequireAdmin(http.HandlerFunc(c.AccessHandler.UpdateUserRole)))
	mux.Handle("DELETE /api/admin/users/{id}", c.RequireAdmin(http.HandlerFunc(c.AccessHandler.DeleteUser)))
}

func (c *Container) registerShortenerRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/urls", c.limitIP("url_create", 20, time.Minute, c.OptionalAuth(http.HandlerFunc(c.ShortenerHandler.Create))))
	mux.Handle("GET /api/urls/check", c.OptionalAuth(http.HandlerFunc(c.ShortenerHandler.CheckAlias)))
	mux.Handle("GET /api/urls/generate", c.OptionalAuth(http.HandlerFunc(c.ShortenerHandler.GenerateCode)))
	mux.Handle("GET /api/urls/quota", c.OptionalAuth(http.HandlerFunc(c.ShortenerHandler.Quota)))
	mux.Handle("GET /api/urls/resolve/{code}", c.OptionalAuth(http.HandlerFunc(c.ShortenerHandler.Resolve)))
	mux.Handle("GET /api/urls/status/{code}", c.OptionalAuth(http.HandlerFunc(c.ShortenerHandler.ValidateStatusByCode)))
	mux.Handle("GET /api/urls", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.List)))
	mux.Handle("GET /api/urls/{id}", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.GetByID)))
	mux.Handle("PUT /api/urls/{id}", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.Update)))
	mux.Handle("POST /api/urls/{id}/activate", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.Activate)))
	mux.Handle("POST /api/urls/{id}/deactivate", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.Deactivate)))
	mux.Handle("POST /api/urls/{id}/validate", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.ValidateStatusByID)))
	mux.Handle("PUT /api/urls/{id}/expiration", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.UpdateExpiration)))
	mux.Handle("PUT /api/urls/{id}/password", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.UpdatePassword)))
	mux.Handle("PUT /api/urls/{id}/redirect-code", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.UpdateRedirectCode)))
	mux.Handle("POST /api/urls/{code}/unlock", c.limitIP("url_unlock", 10, time.Minute, c.OptionalAuth(http.HandlerFunc(c.ShortenerHandler.Unlock))))
	mux.Handle("DELETE /api/urls/{id}", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.Delete)))
	mux.HandleFunc("GET /s/{code}", c.ShortenerHandler.Redirect)
	mux.Handle("POST /s/{code}", c.limitIP("url_unlock_form", 10, time.Minute, http.HandlerFunc(c.ShortenerHandler.UnlockFormSubmit)))
	mux.Handle("POST /api/urls/bulk", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.BulkCreate)))
	mux.Handle("GET /api/urls/qr/{code}", c.OptionalAuth(http.HandlerFunc(c.ShortenerHandler.QRByCode)))
	mux.Handle("GET /api/urls/qr/id/{id}", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.QRByID)))
	mux.Handle("PUT /api/urls/{id}/tags", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.UpdateLinkTags)))
	mux.Handle("GET /api/tags", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.ListTags)))
	mux.Handle("POST /api/tags", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.CreateTag)))
	mux.Handle("DELETE /api/tags/{id}", c.RequireAuth(http.HandlerFunc(c.ShortenerHandler.DeleteTag)))
}

func (c *Container) registerDomainRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/domains", c.RequireAuth(http.HandlerFunc(c.DomainHandler.Create)))
	mux.Handle("GET /api/domains", c.RequireAuth(http.HandlerFunc(c.DomainHandler.List)))
	mux.Handle("GET /api/domains/{id}", c.RequireAuth(http.HandlerFunc(c.DomainHandler.GetByID)))
	mux.Handle("POST /api/domains/{id}/verify", c.RequireAuth(http.HandlerFunc(c.DomainHandler.Verify)))
	mux.Handle("DELETE /api/domains/{id}", c.RequireAuth(http.HandlerFunc(c.DomainHandler.Delete)))
}

func (c *Container) registerAnalyticsRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/analytics/overview", c.RequireAuth(http.HandlerFunc(c.AnalyticsHandler.Overview)))
	mux.Handle("GET /api/analytics/links/{id}", c.RequireAuth(http.HandlerFunc(c.AnalyticsHandler.LinkDetail)))
	mux.Handle("GET /api/analytics/live", c.RequireAuth(http.HandlerFunc(c.AnalyticsHandler.LiveSnapshot)))
	mux.Handle("GET /api/analytics/stream", c.RequireAuth(http.HandlerFunc(c.AnalyticsHandler.Stream)))
	mux.Handle("GET /api/analytics/export", c.RequireAuth(http.HandlerFunc(c.AnalyticsHandler.ExportCSV)))
}

func (c *Container) registerDeveloperRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/openapi.json", developer.OpenAPIHandler(c.Config.PublicBaseURL))
	mux.Handle("POST /api/developer/keys", c.RequireAuth(http.HandlerFunc(c.APIKeyHandler.Create)))
	mux.Handle("GET /api/developer/keys", c.RequireAuth(http.HandlerFunc(c.APIKeyHandler.List)))
	mux.Handle("DELETE /api/developer/keys/{id}", c.RequireAuth(http.HandlerFunc(c.APIKeyHandler.Revoke)))
	mux.Handle("GET /api/developer/usage", c.RequireAuth(http.HandlerFunc(c.UsageHandler.Report)))
	mux.Handle("GET /api/developer/webhooks", c.RequireAuth(http.HandlerFunc(c.WebhookHandler.List)))
	mux.Handle("POST /api/developer/webhooks", c.RequireAuth(http.HandlerFunc(c.WebhookHandler.Create)))
	mux.Handle("PUT /api/developer/webhooks/{id}", c.RequireAuth(http.HandlerFunc(c.WebhookHandler.Update)))
	mux.Handle("DELETE /api/developer/webhooks/{id}", c.RequireAuth(http.HandlerFunc(c.WebhookHandler.Delete)))
	mux.Handle("POST /api/developer/webhooks/{id}/test", c.RequireAuth(http.HandlerFunc(c.WebhookHandler.Test)))
	mux.Handle("GET /api/developer/webhooks/{id}/deliveries", c.RequireAuth(http.HandlerFunc(c.WebhookHandler.Deliveries)))
}

func (c *Container) registerPublicAPIRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/links", c.PublicAPIHandler.RequireAPIKey(developer.ScopeLinksWrite, c.PublicAPIHandler.CreateLink))
	mux.Handle("GET /api/v1/links", c.PublicAPIHandler.RequireAPIKey(developer.ScopeLinksRead, c.PublicAPIHandler.ListLinks))
	mux.Handle("GET /api/v1/links/{id}", c.PublicAPIHandler.RequireAPIKey(developer.ScopeLinksRead, c.PublicAPIHandler.GetLink))
	mux.Handle("PUT /api/v1/links/{id}", c.PublicAPIHandler.RequireAPIKey(developer.ScopeLinksWrite, c.PublicAPIHandler.UpdateLink))
	mux.Handle("DELETE /api/v1/links/{id}", c.PublicAPIHandler.RequireAPIKey(developer.ScopeLinksWrite, c.PublicAPIHandler.DeleteLink))
	mux.Handle("GET /api/v1/links/{id}/analytics", c.PublicAPIHandler.RequireAPIKey(developer.ScopeAnalyticsRead, c.PublicAPIHandler.GetLinkAnalytics))
}

func (c *Container) registerAdminRoutes(mux *http.ServeMux) {
	mux.Handle("POST /api/abuse/reports", c.limitIP("abuse_report", 5, time.Minute, http.HandlerFunc(c.AbuseHandler.Submit)))
	mux.Handle("GET /api/admin/users/directory", c.RequireAdmin(http.HandlerFunc(c.UserAdminHandler.List)))
	mux.Handle("POST /api/admin/users/{id}/suspend", c.RequireAdmin(http.HandlerFunc(c.UserAdminHandler.Suspend)))
	mux.Handle("POST /api/admin/users/{id}/restore", c.RequireAdmin(http.HandlerFunc(c.UserAdminHandler.Restore)))
	mux.Handle("GET /api/admin/links", c.RequireAdmin(http.HandlerFunc(c.LinkModHandler.List)))
	mux.Handle("POST /api/admin/links/{id}/block", c.RequireAdmin(http.HandlerFunc(c.LinkModHandler.Block)))
	mux.Handle("POST /api/admin/links/{id}/unblock", c.RequireAdmin(http.HandlerFunc(c.LinkModHandler.Unblock)))
	mux.Handle("DELETE /api/admin/links/{id}", c.RequireAdmin(http.HandlerFunc(c.LinkModHandler.Remove)))
	mux.Handle("GET /api/admin/abuse/reports", c.RequireAdmin(http.HandlerFunc(c.AbuseHandler.List)))
	mux.Handle("POST /api/admin/abuse/reports/{id}/review", c.RequireAdmin(http.HandlerFunc(c.AbuseHandler.Review)))
	mux.Handle("POST /api/admin/abuse/reports/{id}/resolve", c.RequireAdmin(http.HandlerFunc(c.AbuseHandler.Resolve)))
	mux.Handle("GET /api/admin/system/overview", c.RequireAdmin(http.HandlerFunc(c.SystemHandler.Overview)))
	mux.Handle("GET /api/admin/system/traffic", c.RequireAdmin(http.HandlerFunc(c.SystemHandler.Traffic)))
	mux.Handle("GET /api/admin/system/health", c.RequireAdmin(http.HandlerFunc(c.SystemHandler.Health)))
	mux.Handle("GET /api/admin/system/metrics", c.RequireAdmin(http.HandlerFunc(c.adminMetricsHandler)))
	mux.Handle("GET /api/admin/system/errors", c.RequireAdmin(http.HandlerFunc(c.adminErrorsHandler)))
	mux.Handle("GET /api/admin/audit-logs", c.RequireAdmin(http.HandlerFunc(c.SystemHandler.AuditLogs)))
}
