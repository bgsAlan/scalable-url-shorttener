package cache

import (
	"context"
	"log/slog"

	"github.com/redis/go-redis/v9"
)

// AnalyticsEventChannel is the Redis Pub/Sub channel used to fan out live SSE clicks across replicas.
const AnalyticsEventChannel = "ringkas:analytics:events"

// RedisPubSub enables cross-instance event broadcasting for horizontal scaling of SSE.
type RedisPubSub struct {
	client *redis.Client
	logger *slog.Logger
}

func NewRedisPubSub(client *redis.Client, logger *slog.Logger) *RedisPubSub {
	return &RedisPubSub{client: client, logger: logger}
}

// Publish broadcasts payload on channel without blocking or crashing on transient errors.
func (p *RedisPubSub) Publish(ctx context.Context, channel string, payload []byte) {
	if err := p.client.Publish(ctx, channel, payload).Err(); err != nil && p.logger != nil {
		p.logger.Warn("redis pubsub publish failed", "channel", channel, "error", err)
	}
}

// Subscribe listens on channel in a background goroutine until ctx is cancelled.
func (p *RedisPubSub) Subscribe(ctx context.Context, channel string, onMessage func([]byte)) {
	sub := p.client.Subscribe(ctx, channel)
	go func() {
		defer func() { _ = sub.Close() }()
		ch := sub.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-ch:
				if !ok {
					return
				}
				onMessage([]byte(msg.Payload))
			}
		}
	}()
}
