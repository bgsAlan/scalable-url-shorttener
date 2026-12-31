package shortener

import (
	"context"
	"encoding/json"
	"time"
)

type RedirectCache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration)
	Delete(ctx context.Context, keys ...string)
}

type cachedRedirect struct {
	ID            string     `json:"id"`
	UserID        *string    `json:"userId,omitempty"`
	Domain        string     `json:"domain,omitempty"`
	Code          string     `json:"code"`
	NormalizedURL string     `json:"normalizedUrl"`
	RedirectCode  int        `json:"redirectCode"`
	ExpiresAt     *time.Time `json:"expiresAt,omitempty"`
	IsActive      bool       `json:"isActive"`
	IsBlocked     bool       `json:"isBlocked"`
	HasPassword   bool       `json:"hasPassword"`
}

func toCachedRedirect(item ShortURL) ([]byte, error) {
	hasPwd := item.HasPassword || (item.PasswordHash != nil && *item.PasswordHash != "")
	return json.Marshal(cachedRedirect{
		ID:            item.ID,
		UserID:        item.UserID,
		Domain:        item.Domain,
		Code:          item.Code,
		NormalizedURL: item.NormalizedURL,
		RedirectCode:  item.RedirectCode,
		ExpiresAt:     item.ExpiresAt,
		IsActive:      item.IsActive,
		IsBlocked:     item.IsBlocked,
		HasPassword:   hasPwd,
	})
}

func fromCachedRedirect(raw []byte) (ShortURL, bool) {
	var c cachedRedirect
	if err := json.Unmarshal(raw, &c); err != nil {
		return ShortURL{}, false
	}
	return ShortURL{
		ID:            c.ID,
		UserID:        c.UserID,
		Domain:        c.Domain,
		Code:          c.Code,
		NormalizedURL: c.NormalizedURL,
		RedirectCode:  c.RedirectCode,
		ExpiresAt:     c.ExpiresAt,
		IsActive:      c.IsActive,
		IsBlocked:     c.IsBlocked,
		HasPassword:   c.HasPassword,
	}, true
}
