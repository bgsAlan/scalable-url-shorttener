package cache

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Store defines a minimal fail-open key-value cache contract.
type Store interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration)
	Delete(ctx context.Context, keys ...string)
}

type RedisStore struct {
	client *redis.Client
	logger *slog.Logger
}

func NewRedisStore(client *redis.Client, logger *slog.Logger) *RedisStore {
	return &RedisStore{client: client, logger: logger}
}

func (s *RedisStore) Get(ctx context.Context, key string) ([]byte, bool) {
	val, err := s.client.Get(ctx, key).Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) && s.logger != nil {
			s.logger.Warn("redis cache get failed", "key", key, "error", err)
		}
		return nil, false
	}
	return val, true
}
func (s *RedisStore) Set(ctx context.Context, key string, value []byte, ttl time.Duration) {
	if err := s.client.Set(ctx, key, value, ttl).Err(); err != nil && s.logger != nil {
		s.logger.Warn("redis cache set failed", "key", key, "error", err)
	}
}

func (s *RedisStore) Delete(ctx context.Context, keys ...string) {
	if len(keys) == 0 {
		return
	}
	if err := s.client.Del(ctx, keys...).Err(); err != nil && s.logger != nil {
		s.logger.Warn("redis cache delete failed", "keys", keys, "error", err)
	}
}

// ShortURLKey builds a normalized Redis key for redirect lookups.
func ShortURLKey(domainHost, code string) string {
	host := strings.ToLower(strings.TrimSpace(domainHost))
	if host == "" {
		host = "default"
	}
	return "shorturl:" + host + ":" + strings.ToLower(strings.TrimSpace(code))
}
