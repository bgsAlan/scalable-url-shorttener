package developer

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
	"scalable-url-shortener/backend/internal/reliability"
)

var (
	ValidWebhookEvents = []string{EventLinkCreated, EventLinkUpdated, EventLinkDeleted, EventLinkClicked}

	ErrWebhookNotFound  = errors.New("webhook tidak ditemukan")
	ErrWebhookForbidden = errors.New("anda tidak memiliki izin untuk mengelola webhook ini")
	ErrWebhookURLUnsafe = errors.New("URL webhook tidak valid atau mengarah ke jaringan internal/privat")
)

type Webhook struct {
	ID              string     `json:"id"`
	UserID          string     `json:"userId"`
	Name            string     `json:"name"`
	URL             string     `json:"url"`
	Secret          string     `json:"secret,omitempty"`
	Events          []string   `json:"events"`
	IsActive        bool       `json:"isActive"`
	LastTriggeredAt *time.Time `json:"lastTriggeredAt,omitempty"`
	LastStatusCode  *int       `json:"lastStatusCode,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

type WebhookDelivery struct {
	ID             string          `json:"id"`
	WebhookID      string          `json:"webhookId"`
	EventType      string          `json:"eventType"`
	Payload        json.RawMessage `json:"payload"`
	StatusCode     *int            `json:"statusCode,omitempty"`
	Success        bool            `json:"success"`
	ResponseTimeMs int             `json:"responseTimeMs"`
	ErrorMessage   string          `json:"errorMessage,omitempty"`
	DeliveredAt    time.Time       `json:"deliveredAt"`
}

type CreateWebhookRequest struct {
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Events []string `json:"events,omitempty"`
}

type UpdateWebhookRequest struct {
	Name     *string   `json:"name,omitempty"`
	URL      *string   `json:"url,omitempty"`
	Events   *[]string `json:"events,omitempty"`
	IsActive *bool     `json:"isActive,omitempty"`
}

type WebhookRepository interface {
	Create(ctx context.Context, wh Webhook) (Webhook, error)
	ListByUser(ctx context.Context, userID string) ([]Webhook, error)
	ListActiveByUserAndEvent(ctx context.Context, userID string, eventType string) ([]Webhook, error)
	FindByID(ctx context.Context, id string) (Webhook, error)
	Update(ctx context.Context, wh Webhook) (Webhook, error)
	Delete(ctx context.Context, id string) error
	RecordDelivery(ctx context.Context, d WebhookDelivery) (WebhookDelivery, error)
	ListDeliveries(ctx context.Context, webhookID string, limit int) ([]WebhookDelivery, error)
}

type PostgresWebhookRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresWebhookRepository(pool *pgxpool.Pool) *PostgresWebhookRepository {
	return &PostgresWebhookRepository{pool: pool}
}

func (r *PostgresWebhookRepository) Create(ctx context.Context, wh Webhook) (Webhook, error) {
	const query = `
		INSERT INTO webhooks (user_id, name, url, secret, events, is_active)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, user_id, name, url, secret, events, is_active, last_triggered_at, last_status_code, created_at, updated_at
	`
	var out Webhook
	err := r.pool.QueryRow(ctx, query, wh.UserID, wh.Name, wh.URL, wh.Secret, wh.Events, wh.IsActive).Scan(
		&out.ID, &out.UserID, &out.Name, &out.URL, &out.Secret, &out.Events,
		&out.IsActive, &out.LastTriggeredAt, &out.LastStatusCode, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return Webhook{}, fmt.Errorf("insert webhook: %w", err)
	}
	return out, nil
}

func (r *PostgresWebhookRepository) ListByUser(ctx context.Context, userID string) ([]Webhook, error) {
	const query = `
		SELECT id, user_id, name, url, events, is_active, last_triggered_at, last_status_code, created_at, updated_at
		FROM webhooks
		WHERE user_id = $1
		ORDER BY created_at DESC
	`
	rows, err := r.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list webhooks: %w", err)
	}
	defer rows.Close()

	out := make([]Webhook, 0)
	for rows.Next() {
		var w Webhook
		if err := rows.Scan(
			&w.ID, &w.UserID, &w.Name, &w.URL, &w.Events,
			&w.IsActive, &w.LastTriggeredAt, &w.LastStatusCode, &w.CreatedAt, &w.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan webhook: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *PostgresWebhookRepository) ListActiveByUserAndEvent(ctx context.Context, userID string, eventType string) ([]Webhook, error) {
	const query = `
		SELECT id, user_id, name, url, secret, events, is_active, last_triggered_at, last_status_code, created_at, updated_at
		FROM webhooks
		WHERE user_id = $1 AND is_active = TRUE AND $2 = ANY(events)
	`
	rows, err := r.pool.Query(ctx, query, userID, eventType)
	if err != nil {
		return nil, fmt.Errorf("list active webhooks: %w", err)
	}
	defer rows.Close()

	out := make([]Webhook, 0)
	for rows.Next() {
		var w Webhook
		if err := rows.Scan(
			&w.ID, &w.UserID, &w.Name, &w.URL, &w.Secret, &w.Events,
			&w.IsActive, &w.LastTriggeredAt, &w.LastStatusCode, &w.CreatedAt, &w.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan active webhook: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *PostgresWebhookRepository) FindByID(ctx context.Context, id string) (Webhook, error) {
	const query = `
		SELECT id, user_id, name, url, secret, events, is_active, last_triggered_at, last_status_code, created_at, updated_at
		FROM webhooks
		WHERE id = $1
	`
	var w Webhook
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&w.ID, &w.UserID, &w.Name, &w.URL, &w.Secret, &w.Events,
		&w.IsActive, &w.LastTriggeredAt, &w.LastStatusCode, &w.CreatedAt, &w.UpdatedAt,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "22P02") {
			return Webhook{}, ErrWebhookNotFound
		}
		return Webhook{}, fmt.Errorf("find webhook: %w", err)
	}
	return w, nil
}

func (r *PostgresWebhookRepository) Update(ctx context.Context, wh Webhook) (Webhook, error) {
	const query = `
		UPDATE webhooks
		SET name = $2, url = $3, events = $4, is_active = $5, updated_at = NOW()
		WHERE id = $1
		RETURNING id, user_id, name, url, events, is_active, last_triggered_at, last_status_code, created_at, updated_at
	`
	var out Webhook
	err := r.pool.QueryRow(ctx, query, wh.ID, wh.Name, wh.URL, wh.Events, wh.IsActive).Scan(
		&out.ID, &out.UserID, &out.Name, &out.URL, &out.Events,
		&out.IsActive, &out.LastTriggeredAt, &out.LastStatusCode, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return Webhook{}, fmt.Errorf("update webhook: %w", err)
	}
	return out, nil
}

func (r *PostgresWebhookRepository) Delete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM webhooks WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete webhook: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrWebhookNotFound
	}
	return nil
}

func (r *PostgresWebhookRepository) RecordDelivery(ctx context.Context, d WebhookDelivery) (WebhookDelivery, error) {
	var errMsg *string
	if strings.TrimSpace(d.ErrorMessage) != "" {
		m := strings.TrimSpace(d.ErrorMessage)
		errMsg = &m
	}
	const query = `
		INSERT INTO webhook_deliveries (webhook_id, event_type, payload, status_code, success, response_time_ms, error_message, delivered_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id
	`
	if err := r.pool.QueryRow(ctx, query, d.WebhookID, d.EventType, d.Payload, d.StatusCode, d.Success, d.ResponseTimeMs, errMsg, d.DeliveredAt.UTC()).Scan(&d.ID); err != nil {
		return WebhookDelivery{}, fmt.Errorf("insert webhook delivery: %w", err)
	}
	_, _ = r.pool.Exec(ctx, `
		UPDATE webhooks SET last_triggered_at = $2, last_status_code = $3, updated_at = NOW() WHERE id = $1
	`, d.WebhookID, d.DeliveredAt.UTC(), d.StatusCode)
	return d, nil
}

func (r *PostgresWebhookRepository) ListDeliveries(ctx context.Context, webhookID string, limit int) ([]WebhookDelivery, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	const query = `
		SELECT id, webhook_id, event_type, payload, status_code, success, response_time_ms, COALESCE(error_message, ''), delivered_at
		FROM webhook_deliveries
		WHERE webhook_id = $1
		ORDER BY delivered_at DESC
		LIMIT $2
	`
	rows, err := r.pool.Query(ctx, query, webhookID, limit)
	if err != nil {
		return nil, fmt.Errorf("list webhook deliveries: %w", err)
	}
	defer rows.Close()

	out := make([]WebhookDelivery, 0)
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(
			&d.ID, &d.WebhookID, &d.EventType, &d.Payload,
			&d.StatusCode, &d.Success, &d.ResponseTimeMs, &d.ErrorMessage, &d.DeliveredAt,
		); err != nil {
			return nil, fmt.Errorf("scan webhook delivery: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// SignWebhookPayload computes the legacy HMAC-SHA256 hex digest formatted as "sha256=<hex>".
func SignWebhookPayload(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// SignWebhookPayloadAt computes a replay-resistant HMAC-SHA256 digest over "<timestamp>.<body>".
func SignWebhookPayloadAt(secret string, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

var webhookCGNATPrefix = netip.MustParsePrefix("100.64.0.0/10")

func isBlockedWebhookIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	return addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		webhookCGNATPrefix.Contains(addr)
}

func safeWebhookDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, ErrWebhookURLUnsafe
	}
	lowerHost := strings.ToLower(strings.TrimSpace(host))
	if lowerHost == "localhost" || strings.HasSuffix(lowerHost, ".local") {
		return nil, ErrWebhookURLUnsafe
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, ErrWebhookURLUnsafe
	}
	for _, ipAddr := range ips {
		if isBlockedWebhookIP(ipAddr.IP) {
			return nil, ErrWebhookURLUnsafe
		}
	}

	dialer := &net.Dialer{Timeout: 4 * time.Second, KeepAlive: -1}
	var lastErr error
	for _, ipAddr := range ips {
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, ErrWebhookURLUnsafe
}

func generateWebhookSecret() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "whsec_" + hex.EncodeToString(buf), nil
}

func validateWebhookURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", ErrWebhookURLUnsafe
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return "", ErrWebhookURLUnsafe
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedWebhookIP(ip) {
			return "", ErrWebhookURLUnsafe
		}
	}
	return parsed.String(), nil
}

func normalizeWebhookEvents(events []string) ([]string, error) {
	if len(events) == 0 {
		return append([]string(nil), ValidWebhookEvents...), nil
	}
	out := make([]string, 0, len(events))
	seen := make(map[string]struct{})
	for _, ev := range events {
		clean := strings.ToLower(strings.TrimSpace(ev))
		if clean == "" {
			continue
		}
		if !slices.Contains(ValidWebhookEvents, clean) {
			return nil, fmt.Errorf("event webhook %q tidak valid. Gunakan: %s", clean, strings.Join(ValidWebhookEvents, ", "))
		}
		if _, dup := seen[clean]; !dup {
			seen[clean] = struct{}{}
			out = append(out, clean)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), ValidWebhookEvents...), nil
	}
	return out, nil
}

type WebhookService struct {
	repo      WebhookRepository
	dlq       reliability.DeadLetterStore
	enqueueBg func(name string, run func(context.Context)) bool
	client    *http.Client
	logger    *slog.Logger
}

// SetDeadLetterStore enables persisting exhausted webhook deliveries for inspection and replay.
func (s *WebhookService) SetDeadLetterStore(store reliability.DeadLetterStore) {
	s.dlq = store
}

// SetBackgroundDispatcher routes outbound webhook fan-out & retries through a bounded worker pool.
func (s *WebhookService) SetBackgroundDispatcher(fn func(name string, run func(context.Context)) bool) {
	s.enqueueBg = fn
}

func NewWebhookService(repo WebhookRepository, logger *slog.Logger) *WebhookService {
	transport := &http.Transport{
		Proxy:               nil,
		DialContext:         safeWebhookDialContext,
		TLSHandshakeTimeout: 4 * time.Second,
		DisableKeepAlives:   true,
	}
	return &WebhookService{
		repo: repo,
		client: &http.Client{
			Timeout:   5 * time.Second,
			Transport: transport,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		logger: logger,
	}
}

func (s *WebhookService) Create(ctx context.Context, userID string, req CreateWebhookRequest) (Webhook, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return Webhook{}, &auth.ValidationError{Message: "Nama webhook wajib diisi."}
	}
	safeURL, err := validateWebhookURL(req.URL)
	if err != nil {
		return Webhook{}, &auth.ValidationError{Message: err.Error(), Fields: map[string]string{"url": err.Error()}}
	}
	events, err := normalizeWebhookEvents(req.Events)
	if err != nil {
		return Webhook{}, &auth.ValidationError{Message: err.Error(), Fields: map[string]string{"events": err.Error()}}
	}
	secret, err := generateWebhookSecret()
	if err != nil {
		return Webhook{}, err
	}
	return s.repo.Create(ctx, Webhook{
		UserID:   userID,
		Name:     name,
		URL:      safeURL,
		Secret:   secret,
		Events:   events,
		IsActive: true,
	})
}

func (s *WebhookService) List(ctx context.Context, userID string) ([]Webhook, error) {
	return s.repo.ListByUser(ctx, userID)
}

func (s *WebhookService) Update(ctx context.Context, actorID string, actorRole auth.Role, id string, req UpdateWebhookRequest) (Webhook, error) {
	wh, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return Webhook{}, err
	}
	if actorRole != auth.RoleAdmin && wh.UserID != actorID {
		return Webhook{}, ErrWebhookForbidden
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return Webhook{}, &auth.ValidationError{Message: "Nama webhook tidak boleh kosong."}
		}
		wh.Name = name
	}
	if req.URL != nil {
		safeURL, err := validateWebhookURL(*req.URL)
		if err != nil {
			return Webhook{}, &auth.ValidationError{Message: err.Error()}
		}
		wh.URL = safeURL
	}
	if req.Events != nil {
		events, err := normalizeWebhookEvents(*req.Events)
		if err != nil {
			return Webhook{}, &auth.ValidationError{Message: err.Error()}
		}
		wh.Events = events
	}
	if req.IsActive != nil {
		wh.IsActive = *req.IsActive
	}
	return s.repo.Update(ctx, wh)
}

func (s *WebhookService) Delete(ctx context.Context, actorID string, actorRole auth.Role, id string) error {
	wh, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if actorRole != auth.RoleAdmin && wh.UserID != actorID {
		return ErrWebhookForbidden
	}
	return s.repo.Delete(ctx, wh.ID)
}

func (s *WebhookService) ListDeliveries(ctx context.Context, actorID string, actorRole auth.Role, id string) ([]WebhookDelivery, error) {
	wh, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if actorRole != auth.RoleAdmin && wh.UserID != actorID {
		return nil, ErrWebhookForbidden
	}
	return s.repo.ListDeliveries(ctx, wh.ID, 30)
}

func (s *WebhookService) TestWebhook(ctx context.Context, actorID string, actorRole auth.Role, id string) (WebhookDelivery, error) {
	wh, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return WebhookDelivery{}, err
	}
	if actorRole != auth.RoleAdmin && wh.UserID != actorID {
		return WebhookDelivery{}, ErrWebhookForbidden
	}
	return s.deliver(ctx, wh, EventWebhookTest, map[string]any{
		"message":   "Ping dari Ringkas Webhook System",
		"webhookId": wh.ID,
		"sentAt":    time.Now().UTC(),
	}), nil
}

// DispatchAsync fans out an event to all active matching webhooks via the bounded worker pool when configured.
func (s *WebhookService) DispatchAsync(userID string, eventType string, data map[string]any) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(eventType) == "" {
		return
	}
	run := func(ctx context.Context) {
		hooks, err := s.repo.ListActiveByUserAndEvent(ctx, userID, eventType)
		if err != nil || len(hooks) == 0 {
			return
		}
		for _, wh := range hooks {
			s.deliver(ctx, wh, eventType, data)
		}
	}
	if s.enqueueBg != nil {
		s.enqueueBg("webhook:"+eventType, run)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		run(ctx)
	}()
}

func (s *WebhookService) deliver(ctx context.Context, wh Webhook, eventType string, data map[string]any) WebhookDelivery {
	now := time.Now().UTC()
	envelope := map[string]any{
		"event":     eventType,
		"timestamp": now.Format(time.RFC3339),
		"data":      data,
	}
	body, _ := json.Marshal(envelope)

	delivery := WebhookDelivery{
		WebhookID:   wh.ID,
		EventType:   eventType,
		Payload:     body,
		DeliveredAt: now,
	}

	ts := strconv.FormatInt(now.Unix(), 10)
	sig := SignWebhookPayloadAt(wh.Secret, ts, body)
	retryCfg := reliability.RetryConfig{
		MaxAttempts: 2,
		BaseDelay:   150 * time.Millisecond,
		MaxDelay:    500 * time.Millisecond,
		Jitter:      true,
	}

	start := time.Now()
	var lastStatus *int
	var lastErr error
	attempts, _ := reliability.DoRetry(ctx, retryCfg, func(err error) bool {
		if lastStatus != nil && *lastStatus >= 400 && *lastStatus < 500 && *lastStatus != http.StatusTooManyRequests {
			return false
		}
		return err != nil
	}, func(_ int) error {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, wh.URL, bytes.NewReader(body))
		if reqErr != nil {
			lastStatus = nil
			lastErr = reqErr
			return reqErr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Ringkas-Webhook/1.0")
		req.Header.Set("X-Ringkas-Event", eventType)
		req.Header.Set("X-Ringkas-Timestamp", ts)
		req.Header.Set("X-Ringkas-Signature", sig)

		resp, doErr := s.client.Do(req)
		if doErr != nil {
			lastStatus = nil
			lastErr = doErr
			return doErr
		}
		defer resp.Body.Close()
		code := resp.StatusCode
		lastStatus = &code
		if code >= 200 && code < 300 {
			lastErr = nil
			return nil
		}
		lastErr = fmt.Errorf("HTTP %d", code)
		return lastErr
	})
	delivery.ResponseTimeMs = int(time.Since(start).Milliseconds())
	delivery.StatusCode = lastStatus
	delivery.Success = lastErr == nil
	if lastErr != nil {
		delivery.ErrorMessage = lastErr.Error()
		if s.dlq != nil {
			_, _ = s.dlq.Record(ctx, reliability.FailedEvent{
				Source:       "webhook",
				EventType:    eventType,
				EventKey:     wh.ID + ":" + ts,
				Payload:      body,
				ErrorMessage: lastErr.Error(),
				Attempts:     attempts,
				MaxAttempts:  retryCfg.MaxAttempts,
				Status:       reliability.StatusExhausted,
			})
		}
	}

	saved, recErr := s.repo.RecordDelivery(ctx, delivery)
	if recErr != nil && s.logger != nil {
		s.logger.Warn("failed to record webhook delivery", "error", recErr)
		return delivery
	}
	return saved
}

type WebhookHandler struct {
	service *WebhookService
	logger  *slog.Logger
}

func NewWebhookHandler(service *WebhookService, logger *slog.Logger) *WebhookHandler {
	return &WebhookHandler{service: service, logger: logger}
}

func (h *WebhookHandler) Create(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	var req CreateWebhookRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	wh, err := h.service.Create(r.Context(), actorID, req)
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"message": "Webhook berhasil dibuat.",
		"webhook": wh,
	})
}

func (h *WebhookHandler) List(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	hooks, err := h.service.List(r.Context(), actorID)
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"webhooks": hooks})
}

func (h *WebhookHandler) Update(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	var req UpdateWebhookRequest
	if err := httpx.DecodeJSON(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	wh, err := h.service.Update(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"), req)
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"message": "Webhook berhasil diperbarui.",
		"webhook": wh,
	})
}

func (h *WebhookHandler) Delete(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	if err := h.service.Delete(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id")); err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"message": "Webhook berhasil dihapus."})
}

func (h *WebhookHandler) Test(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	delivery, err := h.service.TestWebhook(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"message":  "Test webhook selesai dikirim.",
		"delivery": delivery,
	})
}

func (h *WebhookHandler) Deliveries(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	list, err := h.service.ListDeliveries(r.Context(), actorID, auth.UserRoleFromContext(r.Context()), r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"deliveries": list})
}

func (h *WebhookHandler) writeError(w http.ResponseWriter, err error) {
	var validationErr *auth.ValidationError
	switch {
	case errors.As(err, &validationErr):
		httpx.WriteValidationError(w, validationErr.Message, validationErr.Fields)
	case errors.Is(err, ErrWebhookNotFound):
		httpx.WriteError(w, http.StatusNotFound, ErrWebhookNotFound.Error())
	case errors.Is(err, ErrWebhookForbidden):
		httpx.WriteError(w, http.StatusForbidden, ErrWebhookForbidden.Error())
	default:
		h.logger.Error("webhook handler error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
	}
}
