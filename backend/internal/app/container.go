package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"scalable-url-shortener/backend/internal/access"
	"scalable-url-shortener/backend/internal/admin"
	"scalable-url-shortener/backend/internal/analytics"
	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/cache"
	"scalable-url-shortener/backend/internal/config"
	"scalable-url-shortener/backend/internal/developer"
	"scalable-url-shortener/backend/internal/domain"
	"scalable-url-shortener/backend/internal/httpx"
	"scalable-url-shortener/backend/internal/observability"
	"scalable-url-shortener/backend/internal/profile"
	"scalable-url-shortener/backend/internal/queue"
	"scalable-url-shortener/backend/internal/reliability"
	"scalable-url-shortener/backend/internal/shortener"
)

// DBPinger abstracts database readiness checks for the HTTP health contract.
type DBPinger func(ctx context.Context) error

type redisEventBroadcaster struct {
	pubsub *cache.RedisPubSub
}

func (b redisEventBroadcaster) Publish(ctx context.Context, payload []byte) {
	b.pubsub.Publish(ctx, cache.AnalyticsEventChannel, payload)
}

// RuntimeDeps carries optional horizontal-scaling dependencies wired by cmd/api.
type RuntimeDeps struct {
	Cache   cache.Store
	PubSub  *cache.RedisPubSub
	Workers *queue.Pool
}

// Container is the single Dependency Injection composition root for the modular monolith.
type Container struct {
	Config       config.Config
	Logger       *slog.Logger
	PingDB       DBPinger
	CacheActive  bool
	Workers      *queue.Pool
	Metrics      *observability.Metrics
	ErrorTracker *observability.ErrorTracker

	// Auth middleware chains & IP rate limiter
	RequireAuth  func(http.Handler) http.Handler
	OptionalAuth func(http.Handler) http.Handler
	RequireAdmin func(http.Handler) http.Handler
	IPRateLimit  *httpx.IPRateLimiter

	// Handlers grouped by module
	AuthHandler      *auth.Handler
	ProfileHandler   *profile.Handler
	AccessHandler    *access.Handler
	ShortenerHandler *shortener.Handler
	DomainHandler    *domain.Handler
	AnalyticsHandler *analytics.Handler
	APIKeyHandler    *developer.APIKeyHandler
	UsageHandler     *developer.UsageHandler
	WebhookHandler   *developer.WebhookHandler
	PublicAPIHandler *developer.PublicAPIHandler
	SystemHandler    *admin.SystemHandler
	UserAdminHandler *admin.UserAdminHandler
	LinkModHandler   *admin.LinkModerationHandler
	AbuseHandler     *admin.AbuseHandler
}

// NewContainer wires all repositories, services, cross-module adapters, and HTTP handlers.
// Optional runtime dependencies enable Redis caching, cross-replica SSE pub/sub, and bounded background workers.
func NewContainer(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, logger *slog.Logger, deps ...RuntimeDeps) (*Container, error) {
	var rt RuntimeDeps
	if len(deps) > 0 {
		rt = deps[0]
	}
	redisStore := rt.Cache
	httpx.SetTrustProxyHeaders(cfg.TrustProxyHeaders)
	cookieMaxAge := int(cfg.JWTExpiresIn.Seconds())
	selfHosts := collectSelfHosts(cfg)

	// 1. Auth module
	tokenManager := auth.NewTokenManager(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTExpiresIn)
	userRepo := auth.NewPostgresRepository(pool)
	authService, err := auth.NewService(userRepo, tokenManager)
	if err != nil {
		return nil, err
	}
	if len(cfg.AdminEmails) > 0 {
		authService.SetBootstrapAdminEmails(cfg.AdminEmails)
	}
	authHandler := auth.NewHandler(authService, logger, cfg.CookieName, cfg.CookieSecure, cookieMaxAge)
	refreshRepo := auth.NewPostgresRefreshTokenRepository(pool)
	refreshService := auth.NewRefreshService(refreshRepo, userRepo, tokenManager, cfg.RefreshTokenTTL)
	authHandler.SetRefreshService(refreshService)

	// 2. Profile module
	profileRepo := profile.NewPostgresRepository(pool)
	profileService := profile.NewService(profileRepo, tokenManager)
	profileHandler := profile.NewHandler(profileService, logger, cfg.CookieName, cfg.CookieSecure, cookieMaxAge)

	// 3. Access & RBAC module
	accessRepo := access.NewPostgresRepository(pool)
	if len(cfg.AdminEmails) > 0 {
		promoted, err := accessRepo.PromoteEmailsToAdmin(ctx, cfg.AdminEmails)
		if err != nil {
			logger.Error("failed to promote bootstrap admins", "error", err)
			return nil, err
		}
		if promoted > 0 {
			logger.Info("promoted bootstrap administrators", "count", promoted)
		}
	}
	accessService := access.NewService(accessRepo)
	accessHandler := access.NewHandler(accessService, logger)

	// 4. Shortener & Domain modules
	shortenerRepo := shortener.NewPostgresRepository(pool)
	shortenerService := shortener.NewService(shortenerRepo, cfg.AppEnv != "production")
	shortenerService.SetSelfHosts(selfHosts...)
	if len(cfg.BlockedDomains) > 0 {
		shortenerService.SetBlockedDomains(cfg.BlockedDomains...)
	}

	domainRepo := domain.NewPostgresRepository(pool)
	domainService := domain.NewService(domainRepo)
	domainService.SetReservedHosts(selfHosts...)
	domainHandler := domain.NewHandler(domainService, logger)

	shortenerService.SetDomainResolver(domainService)
	shortenerService.SetPublicBaseURL(cfg.PublicBaseURL)
	if redisStore != nil {
		shortenerService.SetRedirectCache(redisStore, cfg.RedisCacheTTL, cache.ShortURLKey)
	}
	if rt.Workers != nil {
		shortenerService.SetBackgroundDispatcher(func(name string, run func(context.Context)) bool {
			return rt.Workers.Enqueue(queue.Job{Name: name, Run: run})
		})
	}

	// 5. Analytics module
	analyticsRepo := analytics.NewPostgresRepository(pool)
	analyticsHub := analytics.NewHub()
	if rt.PubSub != nil {
		analyticsHub.SetBroadcaster(redisEventBroadcaster{pubsub: rt.PubSub})
		rt.PubSub.Subscribe(ctx, cache.AnalyticsEventChannel, func(payload []byte) {
			var ev analytics.ClickEvent
			if err := json.Unmarshal(payload, &ev); err == nil {
				analyticsHub.PublishLocal(ev)
			}
		})
	}
	analyticsService := analytics.NewService(analyticsRepo, analyticsHub)
	hashSalt := cfg.AnalyticsHashSalt
	if hashSalt == "" {
		hashSalt = cfg.JWTSecret
	}
	analyticsService.SetVisitorHashSecret(hashSalt)
	analyticsService.SetLinkLookup(makeLinkLookupAdapter(shortenerRepo))
	analyticsHandler := analytics.NewHandler(analyticsService, logger)

	// 6. Developer API module (4.1 - 4.4)
	apiKeyRepo := developer.NewPostgresAPIKeyRepository(pool)
	apiKeyService := developer.NewAPIKeyService(apiKeyRepo)
	apiKeyHandler := developer.NewAPIKeyHandler(apiKeyService, logger)

	usageRepo := developer.NewPostgresUsageRepository(pool)
	usageService := developer.NewUsageService(usageRepo, apiKeyRepo, logger)
	usageHandler := developer.NewUsageHandler(usageService, logger)

	webhookRepo := developer.NewPostgresWebhookRepository(pool)
	webhookService := developer.NewWebhookService(webhookRepo, logger)
	dlqStore := reliability.NewPostgresDeadLetterStore(pool)
	webhookService.SetDeadLetterStore(dlqStore)
	if rt.Workers != nil {
		webhookService.SetBackgroundDispatcher(func(name string, run func(context.Context)) bool {
			return rt.Workers.Enqueue(queue.Job{Name: name, Run: run})
		})
	}
	webhookHandler := developer.NewWebhookHandler(webhookService, logger)

	// 7. Administration module (5.1 - 5.4)
	systemRepo := admin.NewPostgresSystemRepository(pool)
	systemService := admin.NewSystemService(systemRepo, logger)
	systemService.SetSSESubscriberCounter(analyticsHub.ActiveSubscribers)
	systemHandler := admin.NewSystemHandler(systemService, logger)

	userAdminRepo := admin.NewPostgresUserAdminRepository(pool)
	userAdminService := admin.NewUserAdminService(userAdminRepo)
	userAdminService.SetAuditRecorder(systemService.RecordAudit)
	userAdminHandler := admin.NewUserAdminHandler(userAdminService, logger)

	linkModRepo := admin.NewPostgresLinkModerationRepository(pool)
	linkModService := admin.NewLinkModerationService(linkModRepo)
	linkModService.SetAuditRecorder(systemService.RecordAudit)
	if redisStore != nil {
		linkModService.SetCacheInvalidator(func(invCtx context.Context, domainHost, code string) {
			redisStore.Delete(invCtx, cache.ShortURLKey(domainHost, code))
		})
	}
	linkModHandler := admin.NewLinkModerationHandler(linkModService, logger)

	abuseRepo := admin.NewPostgresAbuseRepository(pool)
	abuseService := admin.NewAbuseService(abuseRepo, linkModService)
	abuseService.SetAuditRecorder(systemService.RecordAudit)
	abuseHandler := admin.NewAbuseHandler(abuseService, logger)

	// 8. Cross-module event & status adapters (wired once)
	shortenerService.SetClickRecorder(clickRecorderAdapter{
		svc:      analyticsService,
		webhooks: webhookService,
		dedup:    reliability.NewDeduplicator(2*time.Second, 50000),
		logger:   logger,
	})
	shortenerHandler := shortener.NewHandler(shortenerService, logger)

	publicAPIHandler := developer.NewPublicAPIHandler(apiKeyService, shortenerService, analyticsService, logger)
	publicAPIHandler.SetUserStatusChecker(userAdminService.GetUserStatus)
	publicAPIHandler.SetUsageHook(usageService)
	publicAPIHandler.SetEventEmitter(webhookService.DispatchAsync)

	pingDB := func(pingCtx context.Context) error {
		bounded, cancel := context.WithTimeout(pingCtx, 2*time.Second)
		defer cancel()
		return pool.Ping(bounded)
	}

	metrics := observability.NewMetrics()
	if rt.Workers != nil {
		metrics.SetQueueStatsProvider(func() (int, int, uint64, uint64, uint64, uint64) {
			st := rt.Workers.Stats()
			return st.Workers, st.QueueDepth, st.Enqueued, st.Processed, st.Dropped, st.Panics
		})
	}
	errorTracker := observability.NewErrorTracker(100)

	return &Container{
		Config:           cfg,
		Logger:           logger,
		PingDB:           pingDB,
		CacheActive:      redisStore != nil,
		Workers:          rt.Workers,
		Metrics:          metrics,
		ErrorTracker:     errorTracker,
		RequireAuth:      auth.RequireRole(tokenManager, cfg.CookieName, accessService.ResolveRole, auth.RoleUser, auth.RoleAdmin),
		OptionalAuth:     auth.OptionalAuth(tokenManager, cfg.CookieName, accessService.ResolveRole),
		RequireAdmin:     auth.RequireRole(tokenManager, cfg.CookieName, accessService.ResolveRole, auth.RoleAdmin),
		IPRateLimit:      httpx.NewIPRateLimiter(),
		AuthHandler:      authHandler,
		ProfileHandler:   profileHandler,
		AccessHandler:    accessHandler,
		ShortenerHandler: shortenerHandler,
		DomainHandler:    domainHandler,
		AnalyticsHandler: analyticsHandler,
		APIKeyHandler:    apiKeyHandler,
		UsageHandler:     usageHandler,
		WebhookHandler:   webhookHandler,
		PublicAPIHandler: publicAPIHandler,
		SystemHandler:    systemHandler,
		UserAdminHandler: userAdminHandler,
		LinkModHandler:   linkModHandler,
		AbuseHandler:     abuseHandler,
	}, nil
}

func collectSelfHosts(cfg config.Config) []string {
	hosts := []string{"localhost:" + cfg.Port, "127.0.0.1:" + cfg.Port}
	for _, origin := range cfg.CORSAllowedOrigins {
		if parsed, err := url.Parse(origin); err == nil && parsed.Host != "" {
			hosts = append(hosts, parsed.Host)
		}
	}
	return hosts
}
