package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv              string
	Port                string
	PublicBaseURL       string
	DatabaseURL         string
	JWTSecret           string
	JWTIssuer           string
	JWTExpiresIn        time.Duration
	RefreshTokenTTL     time.Duration
	RedisURL            string
	RedisCacheTTL       time.Duration
	AnalyticsHashSalt   string
	BlockedDomains      []string
	InstanceID          string
	WorkerCount         int
	WorkerQueueSize     int
	TrustProxyHeaders   bool
	MetricsToken        string
	CookieName          string
	CookieSecure        bool
	CORSAllowedOrigins  []string
	AdminEmails         []string
	DBMaxConns          int32
	DBMinConns          int32
	DBMaxConnLifetime   time.Duration
	DBMaxConnIdleTime   time.Duration
	DBHealthCheckPeriod time.Duration
	ReadTimeout         time.Duration
	WriteTimeout        time.Duration
	IdleTimeout         time.Duration
}

func Load() (Config, error) {
	if err := loadDotEnv(".env"); err != nil {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}

	appEnv := getEnv("APP_ENV", "development")

	jwtExpiresIn, err := time.ParseDuration(getEnv("JWT_EXPIRES_IN", "24h"))
	if err != nil || jwtExpiresIn <= 0 {
		return Config{}, errors.New("JWT_EXPIRES_IN must be a positive duration (e.g. 24h)")
	}

	refreshTTL, err := parseDurationEnv("REFRESH_TOKEN_EXPIRES_IN", 7*24*time.Hour)
	if err != nil {
		return Config{}, err
	}

	cookieSecure, err := parseBoolEnv("COOKIE_SECURE", appEnv == "production")
	if err != nil {
		return Config{}, err
	}

	dbMaxConns, err := parseInt32Env("DB_MAX_CONNS", 25)
	if err != nil {
		return Config{}, err
	}
	dbMinConns, err := parseInt32Env("DB_MIN_CONNS", 2)
	if err != nil {
		return Config{}, err
	}
	dbMaxConnLifetime, err := parseDurationEnv("DB_MAX_CONN_LIFETIME", 30*time.Minute)
	if err != nil {
		return Config{}, err
	}
	dbMaxConnIdleTime, err := parseDurationEnv("DB_MAX_CONN_IDLE_TIME", 5*time.Minute)
	if err != nil {
		return Config{}, err
	}
	dbHealthCheckPeriod, err := parseDurationEnv("DB_HEALTH_CHECK_PERIOD", 1*time.Minute)
	if err != nil {
		return Config{}, err
	}

	redisCacheTTL, err := parseDurationEnv("REDIS_CACHE_TTL", 5*time.Minute)
	if err != nil {
		return Config{}, err
	}

	workerCount, err := parseInt32Env("WORKER_COUNT", 4)
	if err != nil {
		return Config{}, err
	}
	workerQueueSize, err := parseInt32Env("WORKER_QUEUE_SIZE", 1024)
	if err != nil {
		return Config{}, err
	}
	trustProxyHeaders, err := parseBoolEnv("TRUST_PROXY_HEADERS", false)
	if err != nil {
		return Config{}, err
	}
	instanceID := getEnv("INSTANCE_ID", "")
	if instanceID == "" {
		if host, hErr := os.Hostname(); hErr == nil {
			instanceID = host
		}
	}

	port := getEnv("PORT", "8080")
	cfg := Config{
		AppEnv:              appEnv,
		Port:                port,
		PublicBaseURL:       strings.TrimRight(getEnv("PUBLIC_BASE_URL", "http://localhost:"+port), "/"),
		DatabaseURL:         getEnv("DATABASE_URL", "postgres://app_user:dev_secret_change_me@localhost:5432/urlshortener?sslmode=disable"),
		JWTSecret:           os.Getenv("JWT_SECRET"),
		JWTIssuer:           getEnv("JWT_ISSUER", "scalable-url-shortener"),
		JWTExpiresIn:        jwtExpiresIn,
		RefreshTokenTTL:     refreshTTL,
		AnalyticsHashSalt:   strings.TrimSpace(os.Getenv("ANALYTICS_HASH_SALT")),
		BlockedDomains:      parseLowerCSVEnv("BLOCKED_DOMAINS"),
		InstanceID:          instanceID,
		WorkerCount:         int(workerCount),
		WorkerQueueSize:     int(workerQueueSize),
		TrustProxyHeaders:   trustProxyHeaders,
		MetricsToken:        strings.TrimSpace(os.Getenv("METRICS_TOKEN")),
		CookieName:          "access_token",
		CookieSecure:        cookieSecure,
		CORSAllowedOrigins:  parseCSVEnv("CORS_ALLOWED_ORIGINS", []string{"http://localhost:5173"}),
		AdminEmails:         parseLowerCSVEnv("ADMIN_EMAILS"),
		DBMaxConns:          dbMaxConns,
		DBMinConns:          dbMinConns,
		DBMaxConnLifetime:   dbMaxConnLifetime,
		DBMaxConnIdleTime:   dbMaxConnIdleTime,
		DBHealthCheckPeriod: dbHealthCheckPeriod,
		ReadTimeout:         10 * time.Second,
		WriteTimeout:        15 * time.Second,
		IdleTimeout:         60 * time.Second,
		RedisURL:            strings.TrimSpace(os.Getenv("REDIS_URL")),
		RedisCacheTTL:       redisCacheTTL,
	}

	if cfg.JWTSecret == "" {
		if cfg.AppEnv == "production" {
			return Config{}, errors.New("JWT_SECRET is required in production")
		}
		cfg.JWTSecret = "dev-only-jwt-secret-change-me-at-least-32-chars"
	}

	if len(cfg.JWTSecret) < 32 {
		return Config{}, errors.New("JWT_SECRET must be at least 32 characters")
	}

	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	val, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(val) == "" {
		return fallback
	}
	return strings.TrimSpace(val)
}

func parseBoolEnv(key string, fallback bool) (bool, error) {
	val, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(val) == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(val))
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean: %w", key, err)
	}
	return parsed, nil
}

func parseInt32Env(key string, fallback int32) (int32, error) {
	val, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(val) == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(val), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return int32(parsed), nil
}

func parseDurationEnv(key string, fallback time.Duration) (time.Duration, error) {
	val, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(val) == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(val))
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration (e.g. 5m)", key)
	}
	return parsed, nil
}

func parseCSVEnv(key string, fallback []string) []string {
	val, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(val) == "" {
		return fallback
	}
	parts := strings.Split(val, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}

func parseLowerCSVEnv(key string) []string {
	raw := parseCSVEnv(key, nil)
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		out = append(out, strings.ToLower(item))
	}
	return out
}

// loadDotEnv loads key=value pairs from path if the file exists, without overriding existing env vars.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, val); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}
