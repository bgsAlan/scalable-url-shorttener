package reliability

import (
	"context"
	"math/rand"
	"time"
)

// RetryConfig controls exponential backoff retry behavior.
type RetryConfig struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	Jitter      bool
}

// DefaultRetryConfig returns balanced retry settings for transient outbound failures.
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxAttempts: 3,
		BaseDelay:   150 * time.Millisecond,
		MaxDelay:    2 * time.Second,
		Jitter:      true,
	}
}

// DoRetry invokes fn until it succeeds, a non-retryable error occurs, attempts are exhausted,
// or ctx is cancelled. It returns the number of attempts executed and the last error.
func DoRetry(ctx context.Context, cfg RetryConfig, isRetryable func(error) bool, fn func(attempt int) error) (int, error) {
	maxAttempts := cfg.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	base := cfg.BaseDelay
	if base <= 0 {
		base = 100 * time.Millisecond
	}
	maxDelay := cfg.MaxDelay
	if maxDelay < base {
		maxDelay = base
	}

	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return attempt - 1, err
		}
		lastErr = fn(attempt)
		if lastErr == nil {
			return attempt, nil
		}
		if isRetryable != nil && !isRetryable(lastErr) {
			return attempt, lastErr
		}
		if attempt == maxAttempts {
			return attempt, lastErr
		}

		delay := base << (attempt - 1)
		if delay > maxDelay || delay <= 0 {
			delay = maxDelay
		}
		if cfg.Jitter {
			half := delay / 2
			if half > 0 {
				delay = half + time.Duration(rand.Int63n(int64(half)))
			}
		}

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return attempt, ctx.Err()
		case <-timer.C:
		}
	}
	return maxAttempts, lastErr
}
