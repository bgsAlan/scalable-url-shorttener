package app

import (
	"context"
	"errors"
	"log/slog"

	"scalable-url-shortener/backend/internal/analytics"
	"scalable-url-shortener/backend/internal/developer"
	"scalable-url-shortener/backend/internal/reliability"
	"scalable-url-shortener/backend/internal/shortener"
)

// clickRecorderAdapter bridges shortener click events to analytics storage and developer webhooks.
type clickRecorderAdapter struct {
	svc      *analytics.Service
	webhooks *developer.WebhookService
	dedup    *reliability.Deduplicator
	logger   *slog.Logger
}

func (a clickRecorderAdapter) RecordClick(ctx context.Context, meta shortener.ClickMeta) {
	if a.dedup != nil && meta.ShortURLID != "" && !meta.ClickedAt.IsZero() {
		key := meta.ShortURLID + ":" + meta.ClientIP + ":" + meta.ClickedAt.UTC().Format("2006-01-02T15:04:05")
		if !a.dedup.Claim(key) {
			return
		}
	}
	saved, err := a.svc.RecordClick(ctx, analytics.RecordInput{
		ShortURLID:     meta.ShortURLID,
		OwnerID:        meta.OwnerID,
		Code:           meta.Code,
		DestinationURL: meta.DestinationURL,
		RedirectStatus: meta.RedirectStatus,
		ClientIP:       meta.ClientIP,
		UserAgent:      meta.UserAgent,
		Referrer:       meta.Referrer,
		RawQuery:       meta.RawQuery,
		CountryHeader:  meta.CountryHeader,
		CityHeader:     meta.CityHeader,
		ClickedAt:      meta.ClickedAt,
	})
	if err != nil {
		if a.logger != nil {
			a.logger.Warn("failed to record click analytics", "code", meta.Code, "error", err)
		}
		return
	}
	if a.webhooks != nil && meta.OwnerID != nil && *meta.OwnerID != "" {
		a.webhooks.DispatchAsync(*meta.OwnerID, developer.EventLinkClicked, map[string]any{
			"eventId":    saved.ID,
			"shortUrlId": saved.ShortURLID,
			"code":       saved.Code,
			"country":    saved.Country,
			"deviceType": saved.DeviceType,
			"browser":    saved.Browser,
			"os":         saved.OS,
			"isBot":      saved.IsBot,
			"clickedAt":  saved.ClickedAt,
		})
	}
}

// makeLinkLookupAdapter bridges analytics link ownership lookups without exposing shortener internals.
func makeLinkLookupAdapter(shortenerRepo shortener.Repository) func(context.Context, string) (analytics.LinkInfo, error) {
	return func(lookupCtx context.Context, linkID string) (analytics.LinkInfo, error) {
		item, err := shortenerRepo.FindByID(lookupCtx, linkID)
		if err != nil {
			if errors.Is(err, shortener.ErrNotFound) {
				return analytics.LinkInfo{}, analytics.ErrLinkNotFound
			}
			return analytics.LinkInfo{}, err
		}
		return analytics.LinkInfo{
			ID:          item.ID,
			UserID:      item.UserID,
			Code:        item.Code,
			OriginalURL: item.OriginalURL,
			Domain:      item.Domain,
		}, nil
	}
}
