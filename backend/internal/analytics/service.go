package analytics

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"scalable-url-shortener/backend/internal/auth"
)

type Service struct {
	repo              Repository
	hub               *Hub
	visitorHashSecret string
	linkLookup        func(ctx context.Context, linkID string) (LinkInfo, error)
}

func NewService(repo Repository, hub *Hub) *Service {
	if hub == nil {
		hub = NewHub()
	}
	return &Service{
		repo: repo,
		hub:  hub,
	}
}

// SetVisitorHashSecret configures the server-side HMAC key used to anonymize visitor fingerprints.
func (s *Service) SetVisitorHashSecret(secret string) {
	s.visitorHashSecret = strings.TrimSpace(secret)
}

func (s *Service) SetLinkLookup(fn func(ctx context.Context, linkID string) (LinkInfo, error)) {
	s.linkLookup = fn
}

func (s *Service) Hub() *Hub {
	return s.hub
}

// RecordClick parses metadata, persists the click event, and publishes it to the live SSE hub.
func (s *Service) RecordClick(ctx context.Context, input RecordInput) (ClickEvent, error) {
	clickedAt := input.ClickedAt.UTC()
	if clickedAt.IsZero() {
		clickedAt = time.Now().UTC()
	}

	isBot, botName := DetectBot(input.UserAgent)
	deviceType, browser, os := ParseUserAgent(input.UserAgent)
	country, city := ResolveGeo(input.CountryHeader, input.CityHeader, input.ClientIP)
	refURL, refHost := ParseReferrer(input.Referrer)
	utm := ExtractUTM(input.RawQuery, input.DestinationURL)
	trafficSource := ClassifyTrafficSource(refHost, utm)
	visitorHash := ComputeVisitorHashWithSecret(input.ClientIP, input.UserAgent, clickedAt, s.visitorHashSecret)
	status := input.RedirectStatus
	if status == 0 {
		status = 302
	}

	event := ClickEvent{
		ShortURLID:     input.ShortURLID,
		OwnerID:        input.OwnerID,
		Code:           input.Code,
		VisitorHash:    visitorHash,
		IsBot:          isBot,
		BotName:        botName,
		Country:        country,
		City:           city,
		DeviceType:     deviceType,
		Browser:        browser,
		OS:             os,
		ReferrerURL:    refURL,
		ReferrerHost:   refHost,
		TrafficSource:  trafficSource,
		UTMSource:      utm.Source,
		UTMMedium:      utm.Medium,
		UTMCampaign:    utm.Campaign,
		UTMTerm:        utm.Term,
		UTMContent:     utm.Content,
		RedirectStatus: status,
		ClickedAt:      clickedAt,
	}

	saved, err := s.repo.InsertEvent(ctx, event)
	if err != nil {
		return ClickEvent{}, err
	}

	s.hub.Publish(saved)
	return saved, nil
}

// ParseDateRange resolves preset ("24h", "7d", "30d", "90d", "all") or explicit from/to dates into UTC bounds.
func ParseDateRange(preset, rawFrom, rawTo string, now time.Time) (DateRange, error) {
	nowUTC := now.UTC()
	cleanPreset := strings.ToLower(strings.TrimSpace(preset))

	if strings.TrimSpace(rawFrom) != "" || strings.TrimSpace(rawTo) != "" {
		var fromPtr, toPtr *time.Time
		if strings.TrimSpace(rawFrom) != "" {
			t, err := parseFlexibleTime(rawFrom, false)
			if err != nil {
				return DateRange{}, errors.New("Format tanggal 'from' tidak valid. Gunakan YYYY-MM-DD atau RFC3339.")
			}
			fromPtr = &t
		}
		if strings.TrimSpace(rawTo) != "" {
			t, err := parseFlexibleTime(rawTo, true)
			if err != nil {
				return DateRange{}, errors.New("Format tanggal 'to' tidak valid. Gunakan YYYY-MM-DD atau RFC3339.")
			}
			toPtr = &t
		}
		if fromPtr != nil && toPtr != nil && fromPtr.After(*toPtr) {
			return DateRange{}, errors.New("Tanggal mulai ('from') tidak boleh melebihi tanggal akhir ('to').")
		}
		bucket := "day"
		if fromPtr != nil && toPtr != nil && toPtr.Sub(*fromPtr) <= 48*time.Hour {
			bucket = "hour"
		}
		return DateRange{Preset: "custom", From: fromPtr, To: toPtr, Bucket: bucket}, nil
	}

	switch cleanPreset {
	case "24h":
		from := nowUTC.Add(-24 * time.Hour)
		return DateRange{Preset: "24h", From: &from, To: &nowUTC, Bucket: "hour"}, nil
	case "", "7d":
		from := nowUTC.AddDate(0, 0, -7)
		return DateRange{Preset: "7d", From: &from, To: &nowUTC, Bucket: "day"}, nil
	case "30d":
		from := nowUTC.AddDate(0, 0, -30)
		return DateRange{Preset: "30d", From: &from, To: &nowUTC, Bucket: "day"}, nil
	case "90d":
		from := nowUTC.AddDate(0, 0, -90)
		return DateRange{Preset: "90d", From: &from, To: &nowUTC, Bucket: "day"}, nil
	case "all":
		return DateRange{Preset: "all", Bucket: "day"}, nil
	default:
		return DateRange{}, errors.New("Parameter range tidak valid. Gunakan 24h, 7d, 30d, 90d, atau all.")
	}
}

func parseFlexibleTime(raw string, endOfDay bool) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", trimmed); err == nil {
		if endOfDay {
			return t.UTC().Add(23*time.Hour + 59*time.Minute + 59*time.Second), nil
		}
		return t.UTC(), nil
	}
	return time.Time{}, errors.New("invalid time")
}

func (s *Service) buildFilter(actorID string, actorRole auth.Role, query Query, shortURLID string) (Filter, DateRange, error) {
	dr, err := ParseDateRange(query.Range, query.From, query.To, time.Now().UTC())
	if err != nil {
		return Filter{}, DateRange{}, &auth.ValidationError{
			Message: err.Error(),
			Fields:  map[string]string{"range": err.Error()},
		}
	}

	ownerID := actorID
	if actorRole == auth.RoleAdmin && strings.EqualFold(strings.TrimSpace(query.Scope), "all") {
		ownerID = ""
	}
	if shortURLID != "" {
		ownerID = ""
	}

	return Filter{
		OwnerID:     ownerID,
		ShortURLID:  shortURLID,
		From:        dr.From,
		To:          dr.To,
		IncludeBots: query.IncludeBots,
		Bucket:      dr.Bucket,
	}, dr, nil
}

type reportData struct {
	summary        Summary
	trends         []TimeSeriesPoint
	devices        []BreakdownItem
	browsers       []BreakdownItem
	os             []BreakdownItem
	countries      []BreakdownItem
	referrers      []BreakdownItem
	trafficSources []BreakdownItem
	utmCampaigns   []BreakdownItem
	utmSources     []BreakdownItem
	utmMediums     []BreakdownItem
	recent         []ClickEvent
}

func (s *Service) collectReport(ctx context.Context, filter Filter) (reportData, error) {
	var (
		data reportData
		err  error
	)
	if data.summary, err = s.repo.GetSummary(ctx, filter); err != nil {
		return reportData{}, err
	}
	if data.trends, err = s.repo.GetTrends(ctx, filter); err != nil {
		return reportData{}, err
	}
	if data.devices, err = s.repo.GetBreakdown(ctx, filter, "device", DefaultBreakdownTop); err != nil {
		return reportData{}, err
	}
	if data.browsers, err = s.repo.GetBreakdown(ctx, filter, "browser", DefaultBreakdownTop); err != nil {
		return reportData{}, err
	}
	if data.os, err = s.repo.GetBreakdown(ctx, filter, "os", DefaultBreakdownTop); err != nil {
		return reportData{}, err
	}
	if data.countries, err = s.repo.GetBreakdown(ctx, filter, "country", DefaultBreakdownTop); err != nil {
		return reportData{}, err
	}
	if data.referrers, err = s.repo.GetBreakdown(ctx, filter, "referrer", DefaultBreakdownTop); err != nil {
		return reportData{}, err
	}
	if data.trafficSources, err = s.repo.GetBreakdown(ctx, filter, "traffic_source", DefaultBreakdownTop); err != nil {
		return reportData{}, err
	}
	if data.utmCampaigns, err = s.repo.GetBreakdown(ctx, filter, "utm_campaign", DefaultBreakdownTop); err != nil {
		return reportData{}, err
	}
	if data.utmSources, err = s.repo.GetBreakdown(ctx, filter, "utm_source", DefaultBreakdownTop); err != nil {
		return reportData{}, err
	}
	if data.utmMediums, err = s.repo.GetBreakdown(ctx, filter, "utm_medium", DefaultBreakdownTop); err != nil {
		return reportData{}, err
	}
	if data.recent, err = s.repo.GetRecentActivity(ctx, filter, DefaultActivitySize); err != nil {
		return reportData{}, err
	}
	return data, nil
}

func (s *Service) GetDashboard(ctx context.Context, actorID string, actorRole auth.Role, query Query) (DashboardResponse, error) {
	filter, dr, err := s.buildFilter(actorID, actorRole, query, "")
	if err != nil {
		return DashboardResponse{}, err
	}
	data, err := s.collectReport(ctx, filter)
	if err != nil {
		return DashboardResponse{}, err
	}
	topLinks, err := s.repo.GetTopLinks(ctx, filter, DefaultTopLinks)
	if err != nil {
		return DashboardResponse{}, err
	}
	return DashboardResponse{
		Range:          dr,
		IncludeBots:    query.IncludeBots,
		Summary:        data.summary,
		Trends:         data.trends,
		TopLinks:       topLinks,
		Devices:        data.devices,
		Browsers:       data.browsers,
		OS:             data.os,
		Countries:      data.countries,
		Referrers:      data.referrers,
		TrafficSources: data.trafficSources,
		UTMCampaigns:   data.utmCampaigns,
		UTMSources:     data.utmSources,
		UTMMediums:     data.utmMediums,
		RecentActivity: data.recent,
	}, nil
}

func (s *Service) GetLinkAnalytics(ctx context.Context, actorID string, actorRole auth.Role, linkID string, query Query) (LinkAnalyticsResponse, error) {
	info, err := s.authorizeLink(ctx, actorID, actorRole, linkID)
	if err != nil {
		return LinkAnalyticsResponse{}, err
	}
	filter, dr, err := s.buildFilter(actorID, actorRole, query, info.ID)
	if err != nil {
		return LinkAnalyticsResponse{}, err
	}
	data, err := s.collectReport(ctx, filter)
	if err != nil {
		return LinkAnalyticsResponse{}, err
	}
	return LinkAnalyticsResponse{
		ShortURLID:     info.ID,
		Code:           info.Code,
		OriginalURL:    info.OriginalURL,
		Domain:         info.Domain,
		Range:          dr,
		IncludeBots:    query.IncludeBots,
		Summary:        data.summary,
		Trends:         data.trends,
		Devices:        data.devices,
		Browsers:       data.browsers,
		OS:             data.os,
		Countries:      data.countries,
		Referrers:      data.referrers,
		TrafficSources: data.trafficSources,
		UTMCampaigns:   data.utmCampaigns,
		UTMSources:     data.utmSources,
		UTMMediums:     data.utmMediums,
		RecentActivity: data.recent,
	}, nil
}

func (s *Service) GetLiveSnapshot(ctx context.Context, actorID string, actorRole auth.Role, linkID string, scope string, includeBots bool) (LiveSnapshotResponse, error) {
	targetLink := strings.TrimSpace(linkID)
	if targetLink != "" {
		info, err := s.authorizeLink(ctx, actorID, actorRole, targetLink)
		if err != nil {
			return LiveSnapshotResponse{}, err
		}
		targetLink = info.ID
	}

	now := time.Now().UTC()
	from := now.Add(-24 * time.Hour)
	ownerID := actorID
	if actorRole == auth.RoleAdmin && strings.EqualFold(strings.TrimSpace(scope), "all") {
		ownerID = ""
	}
	if targetLink != "" {
		ownerID = ""
	}

	filter := Filter{
		OwnerID:     ownerID,
		ShortURLID:  targetLink,
		From:        &from,
		To:          &now,
		IncludeBots: includeBots,
	}
	summary, err := s.repo.GetSummary(ctx, filter)
	if err != nil {
		return LiveSnapshotResponse{}, err
	}
	recent, err := s.repo.GetRecentActivity(ctx, filter, DefaultActivitySize)
	if err != nil {
		return LiveSnapshotResponse{}, err
	}
	return LiveSnapshotResponse{
		ServerTime:     now,
		Summary:        summary,
		RecentActivity: recent,
	}, nil
}

func (s *Service) authorizeLink(ctx context.Context, actorID string, actorRole auth.Role, linkID string) (LinkInfo, error) {
	trimmed := strings.TrimSpace(linkID)
	if trimmed == "" || s.linkLookup == nil {
		return LinkInfo{}, ErrLinkNotFound
	}
	info, err := s.linkLookup(ctx, trimmed)
	if err != nil {
		return LinkInfo{}, err
	}
	if actorRole != auth.RoleAdmin && (info.UserID == nil || *info.UserID != actorID) {
		return LinkInfo{}, ErrForbidden
	}
	return info, nil
}

// csvSafe neutralizes spreadsheet formula injection (CWE-1236).
func csvSafe(val string) string {
	if val == "" {
		return ""
	}
	switch val[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + val
	}
	return val
}

func (s *Service) ExportCSV(ctx context.Context, actorID string, actorRole auth.Role, linkID string, query Query) ([]byte, string, error) {
	filename := fmt.Sprintf("analytics-report-%s.csv", time.Now().UTC().Format("20060102"))
	targetLink := strings.TrimSpace(linkID)
	if targetLink != "" {
		info, err := s.authorizeLink(ctx, actorID, actorRole, targetLink)
		if err != nil {
			return nil, "", err
		}
		targetLink = info.ID
		filename = fmt.Sprintf("analytics-%s-%s.csv", info.Code, time.Now().UTC().Format("20060102"))
	}

	filter, _, err := s.buildFilter(actorID, actorRole, query, targetLink)
	if err != nil {
		return nil, "", err
	}

	events, err := s.repo.ListEventsForCSV(ctx, filter, MaxExportRows)
	if err != nil {
		return nil, "", err
	}

	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	_ = writer.Write([]string{
		"clicked_at", "code", "is_bot", "bot_name", "country", "city",
		"device_type", "browser", "os", "traffic_source", "referrer_host",
		"referrer_url", "utm_source", "utm_medium", "utm_campaign",
		"utm_term", "utm_content", "redirect_status",
	})

	for _, e := range events {
		_ = writer.Write([]string{
			e.ClickedAt.UTC().Format(time.RFC3339),
			csvSafe(e.Code),
			strconv.FormatBool(e.IsBot),
			csvSafe(e.BotName),
			csvSafe(e.Country),
			csvSafe(e.City),
			csvSafe(e.DeviceType),
			csvSafe(e.Browser),
			csvSafe(e.OS),
			csvSafe(e.TrafficSource),
			csvSafe(e.ReferrerHost),
			csvSafe(e.ReferrerURL),
			csvSafe(e.UTMSource),
			csvSafe(e.UTMMedium),
			csvSafe(e.UTMCampaign),
			csvSafe(e.UTMTerm),
			csvSafe(e.UTMContent),
			strconv.Itoa(e.RedirectStatus),
		})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, "", fmt.Errorf("write analytics csv: %w", err)
	}
	return buf.Bytes(), filename, nil
}
