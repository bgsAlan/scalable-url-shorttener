package analytics

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"scalable-url-shortener/backend/internal/auth"
)

type memAnalyticsRepo struct {
	mu     sync.Mutex
	events []ClickEvent
}

func (m *memAnalyticsRepo) InsertEvent(_ context.Context, e ClickEvent) (ClickEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.ID = fmt.Sprintf("evt-%d", len(m.events)+1)
	m.events = append(m.events, e)
	return e, nil
}

func (m *memAnalyticsRepo) filterLocked(f Filter, includeBotFilter bool) []ClickEvent {
	out := make([]ClickEvent, 0)
	for _, e := range m.events {
		if f.OwnerID != "" && (e.OwnerID == nil || *e.OwnerID != f.OwnerID) {
			continue
		}
		if f.ShortURLID != "" && e.ShortURLID != f.ShortURLID {
			continue
		}
		if f.From != nil && e.ClickedAt.Before(*f.From) {
			continue
		}
		if f.To != nil && e.ClickedAt.After(*f.To) {
			continue
		}
		if includeBotFilter && !f.IncludeBots && e.IsBot {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (m *memAnalyticsRepo) GetSummary(_ context.Context, f Filter) (Summary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.filterLocked(f, false)
	var s Summary
	visitors := make(map[string]struct{})
	links := make(map[string]struct{})
	for _, e := range list {
		s.TotalClicks++
		links[e.ShortURLID] = struct{}{}
		if e.IsBot {
			s.BotClicks++
		} else {
			s.HumanClicks++
			visitors[e.VisitorHash] = struct{}{}
		}
	}
	s.UniqueVisitors = int64(len(visitors))
	s.ActiveLinks = int64(len(links))
	if s.TotalClicks > 0 {
		s.BotPercentage = float64(int((float64(s.BotClicks)/float64(s.TotalClicks))*10000+0.5)) / 100
	}
	return s, nil
}

func (m *memAnalyticsRepo) GetTrends(_ context.Context, f Filter) ([]TimeSeriesPoint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.filterLocked(f, false)
	buckets := make(map[string]*TimeSeriesPoint)
	for _, e := range list {
		b := e.ClickedAt.UTC().Format("2006-01-02")
		if f.Bucket == "hour" {
			b = e.ClickedAt.UTC().Format("2006-01-02T15:00Z")
		}
		pt, ok := buckets[b]
		if !ok {
			pt = &TimeSeriesPoint{Bucket: b}
			buckets[b] = pt
		}
		if e.IsBot {
			pt.BotClicks++
			if f.IncludeBots {
				pt.Clicks++
			}
		} else {
			pt.Clicks++
			pt.UniqueVisitors++
		}
	}
	out := make([]TimeSeriesPoint, 0, len(buckets))
	for _, pt := range buckets {
		out = append(out, *pt)
	}
	return out, nil
}

func (m *memAnalyticsRepo) GetBreakdown(_ context.Context, f Filter, dimension string, _ int) ([]BreakdownItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.filterLocked(f, true)
	counts := make(map[string]int64)
	var total int64
	for _, e := range list {
		var label string
		switch dimension {
		case "device":
			label = e.DeviceType
		case "browser":
			label = e.Browser
		case "os":
			label = e.OS
		case "country":
			label = e.Country
		case "traffic_source":
			label = e.TrafficSource
		case "utm_campaign":
			label = e.UTMCampaign
		}
		if label == "" {
			continue
		}
		counts[label]++
		total++
	}
	out := make([]BreakdownItem, 0, len(counts))
	for label, count := range counts {
		pct := 0.0
		if total > 0 {
			pct = float64(int((float64(count)/float64(total))*1000+0.5)) / 10
		}
		out = append(out, BreakdownItem{Label: label, Count: count, Percentage: pct})
	}
	return out, nil
}

func (m *memAnalyticsRepo) GetTopLinks(_ context.Context, f Filter, _ int) ([]TopLinkItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.filterLocked(f, true)
	byLink := make(map[string]*TopLinkItem)
	for _, e := range list {
		item, ok := byLink[e.ShortURLID]
		if !ok {
			item = &TopLinkItem{ShortURLID: e.ShortURLID, Code: e.Code}
			byLink[e.ShortURLID] = item
		}
		item.Clicks++
		ts := e.ClickedAt
		item.LastClickedAt = &ts
	}
	out := make([]TopLinkItem, 0, len(byLink))
	for _, item := range byLink {
		out = append(out, *item)
	}
	return out, nil
}

func (m *memAnalyticsRepo) GetRecentActivity(_ context.Context, f Filter, limit int) ([]ClickEvent, error) {
	return m.ListEventsForCSV(context.Background(), f, limit)
}

func (m *memAnalyticsRepo) ListEventsForCSV(_ context.Context, f Filter, limit int) ([]ClickEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.filterLocked(f, true)
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func TestUserAgentAndBotParsing(t *testing.T) {
	cases := []struct {
		ua         string
		wantBot    bool
		wantDevice string
		wantOS     string
	}{
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1", false, "mobile", "iOS"},
		{"Mozilla/5.0 (iPad; CPU OS 16_0 like Mac OS X) AppleWebKit/605.1.15 Safari/604.1", false, "tablet", "iOS"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/122.0.0.0 Safari/537.36 Edg/122.0.0.0", false, "desktop", "Windows"},
		{"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", true, "bot", "Unknown"},
		{"curl/8.5.0", true, "bot", "Unknown"},
	}
	for _, tc := range cases {
		isBot, _ := DetectBot(tc.ua)
		device, _, osName := ParseUserAgent(tc.ua)
		if isBot != tc.wantBot || device != tc.wantDevice || osName != tc.wantOS {
			t.Errorf("UA %q -> bot=%v device=%q os=%q (want %v, %q, %q)", tc.ua, isBot, device, osName, tc.wantBot, tc.wantDevice, tc.wantOS)
		}
	}
}

func TestGeoUTMAndTrafficSource(t *testing.T) {
	c, city := ResolveGeo("ID", "Jakarta", "103.1.2.3")
	if c != "ID" || city != "Jakarta" {
		t.Fatalf("unexpected geo: %q %q", c, city)
	}
	c2, city2 := ResolveGeo("", "", "127.0.0.1")
	if c2 != "LOCAL" || city2 != "Localhost" {
		t.Fatalf("expected LOCAL for loopback, got %q %q", c2, city2)
	}

	utm := ExtractUTM("utm_source=ig&utm_campaign=launch", "https://example.com?utm_source=fallback&utm_medium=social")
	if utm.Source != "ig" || utm.Campaign != "launch" || utm.Medium != "social" {
		t.Fatalf("unexpected UTM: %+v", utm)
	}
	if got := ClassifyTrafficSource("instagram.com", UTMParams{}); got != "social" {
		t.Fatalf("expected social, got %q", got)
	}
	if got := ClassifyTrafficSource("google.com", UTMParams{}); got != "search" {
		t.Fatalf("expected search, got %q", got)
	}
	if got := ClassifyTrafficSource("", UTMParams{}); got != "direct" {
		t.Fatalf("expected direct, got %q", got)
	}
	if got := ClassifyTrafficSource("", UTMParams{Medium: "email"}); got != "email" {
		t.Fatalf("expected email, got %q", got)
	}
	if got := ClassifyTrafficSource("", UTMParams{Campaign: "ramadan"}); got != "campaign" {
		t.Fatalf("expected campaign, got %q", got)
	}
}

func TestVisitorHashPrivacyAndHubScoping(t *testing.T) {
	day1 := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	day2 := day1.Add(24 * time.Hour)
	h1 := ComputeVisitorHash("203.0.113.10", "Chrome", day1)
	h1Again := ComputeVisitorHash("203.0.113.10", "Chrome", day1.Add(time.Hour))
	h2 := ComputeVisitorHash("203.0.113.10", "Chrome", day2)
	if h1 != h1Again || h1 == h2 {
		t.Fatalf("unexpected visitor hash behavior: %q %q %q", h1, h1Again, h2)
	}
	if strings.Contains(h1, "203.0.113.10") {
		t.Fatal("visitor hash must not contain raw IP")
	}
	keyed1 := ComputeVisitorHashWithSecret("203.0.113.10", "Chrome", day1, "server-secret-a")
	keyed2 := ComputeVisitorHashWithSecret("203.0.113.10", "Chrome", day1, "server-secret-b")
	if keyed1 == h1 || keyed1 == keyed2 {
		t.Fatal("expected keyed HMAC visitor hash to differ from unkeyed and other secret")
	}

	hub := NewHub()
	user1Ch, unsub1 := hub.Subscribe("user-1", false, "")
	defer unsub1()
	user2Ch, unsub2 := hub.Subscribe("user-2", false, "")
	defer unsub2()
	adminCh, unsubAdmin := hub.Subscribe("admin-1", true, "")
	defer unsubAdmin()

	owner := "user-1"
	hub.Publish(ClickEvent{ID: "e1", ShortURLID: "link-1", OwnerID: &owner, Code: "abc"})

	select {
	case got := <-user1Ch:
		if got.ID != "e1" {
			t.Fatalf("unexpected event for user-1: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("user-1 did not receive event")
	}
	select {
	case got := <-adminCh:
		if got.ID != "e1" {
			t.Fatalf("unexpected event for admin: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("admin did not receive event")
	}
	select {
	case got := <-user2Ch:
		t.Fatalf("user-2 must NOT receive user-1 event, got %+v", got)
	default:
	}
}

func TestDashboardLinkAuthAndCSVExport(t *testing.T) {
	repo := &memAnalyticsRepo{}
	svc := NewService(repo, NewHub())
	owner := "user-1"
	svc.SetLinkLookup(func(_ context.Context, linkID string) (LinkInfo, error) {
		if linkID == "link-1" {
			return LinkInfo{ID: "link-1", UserID: &owner, Code: "promo", OriginalURL: "https://example.com"}, nil
		}
		return LinkInfo{}, ErrLinkNotFound
	})

	ctx := context.Background()
	now := time.Now().UTC()

	// Record 2 human clicks (same visitor) + 1 bot click + 1 formula injection campaign
	_, err := svc.RecordClick(ctx, RecordInput{
		ShortURLID: "link-1", OwnerID: &owner, Code: "promo",
		ClientIP: "127.0.0.1", UserAgent: "Mozilla/5.0 (Windows NT 10.0) Chrome/122.0",
		Referrer: "https://instagram.com/story", RawQuery: "utm_campaign==SUM(1,2)",
		ClickedAt: now.Add(-2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("record 1: %v", err)
	}
	_, _ = svc.RecordClick(ctx, RecordInput{
		ShortURLID: "link-1", OwnerID: &owner, Code: "promo",
		ClientIP: "127.0.0.1", UserAgent: "Mozilla/5.0 (Windows NT 10.0) Chrome/122.0",
		ClickedAt: now.Add(-1 * time.Minute),
	})
	_, _ = svc.RecordClick(ctx, RecordInput{
		ShortURLID: "link-1", OwnerID: &owner, Code: "promo",
		ClientIP: "10.0.0.1", UserAgent: "Googlebot/2.1",
		ClickedAt: now.Add(-30 * time.Second),
	})

	dash, err := svc.GetDashboard(ctx, "user-1", auth.RoleUser, Query{Range: "7d"})
	if err != nil {
		t.Fatalf("GetDashboard failed: %v", err)
	}
	if dash.Summary.TotalClicks != 3 || dash.Summary.HumanClicks != 2 || dash.Summary.BotClicks != 1 || dash.Summary.UniqueVisitors != 1 {
		t.Fatalf("unexpected summary: %+v", dash.Summary)
	}

	// Non-owner cannot view per-link analytics
	if _, err := svc.GetLinkAnalytics(ctx, "user-2", auth.RoleUser, "link-1", Query{Range: "7d"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}

	// Export CSV neutralizes formula injection
	rawCSV, filename, err := svc.ExportCSV(ctx, "user-1", auth.RoleUser, "link-1", Query{Range: "7d"})
	if err != nil {
		t.Fatalf("ExportCSV failed: %v", err)
	}
	if !strings.HasPrefix(filename, "analytics-promo-") {
		t.Fatalf("unexpected filename: %q", filename)
	}
	rows, err := csv.NewReader(strings.NewReader(string(rawCSV))).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 3 { // header + 2 human clicks (bot filtered out)
		t.Fatalf("expected 3 csv rows, got %d", len(rows))
	}
	if rows[1][14] != "'=SUM(1,2)" {
		t.Fatalf("expected neutralized formula cell, got %q", rows[1][14])
	}
}
