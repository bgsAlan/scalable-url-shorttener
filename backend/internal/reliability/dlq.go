package reliability

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	StatusPending   = "pending"
	StatusRetrying  = "retrying"
	StatusResolved  = "resolved"
	StatusExhausted = "exhausted"
)

// FailedEvent represents a dead-letter record persisted after retries fail.
type FailedEvent struct {
	ID           string          `json:"id"`
	Source       string          `json:"source"`
	EventType    string          `json:"eventType"`
	EventKey     string          `json:"eventKey,omitempty"`
	Payload      json.RawMessage `json:"payload"`
	ErrorMessage string          `json:"errorMessage"`
	Attempts     int             `json:"attempts"`
	MaxAttempts  int             `json:"maxAttempts"`
	Status       string          `json:"status"`
	NextRetryAt  *time.Time      `json:"nextRetryAt,omitempty"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}

type DeadLetterStore interface {
	Record(ctx context.Context, ev FailedEvent) (FailedEvent, error)
	List(ctx context.Context, status string, limit int) ([]FailedEvent, error)
	MarkResolved(ctx context.Context, id string) error
}

// MemoryDeadLetterStore is a thread-safe in-memory DLQ useful for tests and Redis-less local runs.
type MemoryDeadLetterStore struct {
	mu     sync.Mutex
	events []FailedEvent
}

func NewMemoryDeadLetterStore() *MemoryDeadLetterStore {
	return &MemoryDeadLetterStore{}
}

func (m *MemoryDeadLetterStore) Record(_ context.Context, ev FailedEvent) (FailedEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if ev.ID == "" {
		ev.ID = fmt.Sprintf("dlq-%d", len(m.events)+1)
	}
	if ev.Status == "" {
		ev.Status = StatusPending
	}
	if ev.MaxAttempts <= 0 {
		ev.MaxAttempts = 3
	}
	ev.CreatedAt = now
	ev.UpdatedAt = now
	m.events = append(m.events, ev)
	return ev, nil
}

func (m *MemoryDeadLetterStore) List(_ context.Context, status string, limit int) ([]FailedEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	out := make([]FailedEvent, 0, len(m.events))
	for i := len(m.events) - 1; i >= 0 && len(out) < limit; i-- {
		if status != "" && m.events[i].Status != status {
			continue
		}
		out = append(out, m.events[i])
	}
	return out, nil
}

func (m *MemoryDeadLetterStore) MarkResolved(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.events {
		if m.events[i].ID == id {
			m.events[i].Status = StatusResolved
			m.events[i].UpdatedAt = time.Now().UTC()
			return nil
		}
	}
	return fmt.Errorf("failed event %q not found", id)
}

// PostgresDeadLetterStore persists failed background/webhook events in PostgreSQL.
type PostgresDeadLetterStore struct {
	pool *pgxpool.Pool
}

func NewPostgresDeadLetterStore(pool *pgxpool.Pool) *PostgresDeadLetterStore {
	return &PostgresDeadLetterStore{pool: pool}
}

func (r *PostgresDeadLetterStore) Record(ctx context.Context, ev FailedEvent) (FailedEvent, error) {
	if ev.Status == "" {
		ev.Status = StatusPending
	}
	if ev.MaxAttempts <= 0 {
		ev.MaxAttempts = 3
	}
	if len(ev.Payload) == 0 {
		ev.Payload = json.RawMessage(`{}`)
	}
	var keyPtr *string
	if t := strings.TrimSpace(ev.EventKey); t != "" {
		keyPtr = &t
	}
	err := r.pool.QueryRow(ctx, `
		INSERT INTO failed_events (source, event_type, event_key, payload, error_message, attempts, max_attempts, status, next_retry_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at, updated_at
	`, ev.Source, ev.EventType, keyPtr, ev.Payload, ev.ErrorMessage, ev.Attempts, ev.MaxAttempts, ev.Status, ev.NextRetryAt).Scan(
		&ev.ID, &ev.CreatedAt, &ev.UpdatedAt,
	)
	if err != nil {
		return FailedEvent{}, fmt.Errorf("insert failed event: %w", err)
	}
	return ev, nil
}

func (r *PostgresDeadLetterStore) List(ctx context.Context, status string, limit int) ([]FailedEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var (
		query string
		args  []any
	)
	if t := strings.TrimSpace(status); t != "" {
		query = `
			SELECT id, source, event_type, COALESCE(event_key, ''), payload, error_message, attempts, max_attempts, status, next_retry_at, created_at, updated_at
			FROM failed_events
			WHERE status = $1
			ORDER BY created_at DESC
			LIMIT $2
		`
		args = []any{t, limit}
	} else {
		query = `
			SELECT id, source, event_type, COALESCE(event_key, ''), payload, error_message, attempts, max_attempts, status, next_retry_at, created_at, updated_at
			FROM failed_events
			ORDER BY created_at DESC
			LIMIT $1
		`
		args = []any{limit}
	}
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list failed events: %w", err)
	}
	defer rows.Close()

	out := make([]FailedEvent, 0)
	for rows.Next() {
		var ev FailedEvent
		if err := rows.Scan(
			&ev.ID, &ev.Source, &ev.EventType, &ev.EventKey, &ev.Payload,
			&ev.ErrorMessage, &ev.Attempts, &ev.MaxAttempts, &ev.Status,
			&ev.NextRetryAt, &ev.CreatedAt, &ev.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan failed event: %w", err)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (r *PostgresDeadLetterStore) MarkResolved(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE failed_events SET status = 'resolved', updated_at = NOW() WHERE id = $1
	`, id)
	if err != nil {
		return fmt.Errorf("resolve failed event: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("failed event %q not found", id)
	}
	return nil
}
