package analytics

import (
	"errors"
	"time"
)

const (
	MaxExportRows       = 10000
	DefaultActivitySize = 20
	MaxActivitySize     = 100
	DefaultTopLinks     = 10
	DefaultBreakdownTop = 10
)

var (
	ErrLinkNotFound = errors.New("short URL tidak ditemukan")
	ErrForbidden    = errors.New("anda tidak memiliki izin untuk melihat analitik tautan ini")
)

// ClickEvent is a recorded redirect/unlock click event stored in PostgreSQL.
type ClickEvent struct {
	ID             string    `json:"id"`
	ShortURLID     string    `json:"shortUrlId"`
	OwnerID        *string   `json:"ownerId,omitempty"`
	Code           string    `json:"code"`
	VisitorHash    string    `json:"-"`
	IsBot          bool      `json:"isBot"`
	BotName        string    `json:"botName,omitempty"`
	Country        string    `json:"country"`
	City           string    `json:"city,omitempty"`
	DeviceType     string    `json:"deviceType"`
	Browser        string    `json:"browser"`
	OS             string    `json:"os"`
	ReferrerURL    string    `json:"referrerUrl,omitempty"`
	ReferrerHost   string    `json:"referrerHost,omitempty"`
	TrafficSource  string    `json:"trafficSource"`
	UTMSource      string    `json:"utmSource,omitempty"`
	UTMMedium      string    `json:"utmMedium,omitempty"`
	UTMCampaign    string    `json:"utmCampaign,omitempty"`
	UTMTerm        string    `json:"utmTerm,omitempty"`
	UTMContent     string    `json:"utmContent,omitempty"`
	RedirectStatus int       `json:"redirectStatus"`
	ClickedAt      time.Time `json:"clickedAt"`
}

// RecordInput contains raw HTTP metadata passed from the shortener layer.
type RecordInput struct {
	ShortURLID     string
	OwnerID        *string
	Code           string
	DestinationURL string
	RedirectStatus int
	ClientIP       string
	UserAgent      string
	Referrer       string
	RawQuery       string
	CountryHeader  string
	CityHeader     string
	ClickedAt      time.Time
}

type DateRange struct {
	Preset string     `json:"preset"`
	From   *time.Time `json:"from,omitempty"`
	To     *time.Time `json:"to,omitempty"`
	Bucket string     `json:"bucket"` // "hour" | "day"
}

type Filter struct {
	OwnerID     string // empty means all users (admin scope=all)
	ShortURLID  string // empty means all links
	From        *time.Time
	To          *time.Time
	IncludeBots bool
	Bucket      string // "hour" | "day"
	Limit       int
}

type Query struct {
	Range       string
	From        string
	To          string
	IncludeBots bool
	Scope       string
}

type Summary struct {
	TotalClicks    int64   `json:"totalClicks"`
	HumanClicks    int64   `json:"humanClicks"`
	BotClicks      int64   `json:"botClicks"`
	UniqueVisitors int64   `json:"uniqueVisitors"`
	ActiveLinks    int64   `json:"activeLinks"`
	BotPercentage  float64 `json:"botPercentage"`
}

type TimeSeriesPoint struct {
	Bucket         string `json:"bucket"`
	Clicks         int64  `json:"clicks"`
	UniqueVisitors int64  `json:"uniqueVisitors"`
	BotClicks      int64  `json:"botClicks"`
}

type BreakdownItem struct {
	Label      string  `json:"label"`
	Count      int64   `json:"count"`
	Percentage float64 `json:"percentage"`
}

type TopLinkItem struct {
	ShortURLID     string     `json:"shortUrlId"`
	Code           string     `json:"code"`
	OriginalURL    string     `json:"originalUrl"`
	Domain         string     `json:"domain,omitempty"`
	Clicks         int64      `json:"clicks"`
	UniqueVisitors int64      `json:"uniqueVisitors"`
	LastClickedAt  *time.Time `json:"lastClickedAt,omitempty"`
}

type DashboardResponse struct {
	Range          DateRange         `json:"range"`
	IncludeBots    bool              `json:"includeBots"`
	Summary        Summary           `json:"summary"`
	Trends         []TimeSeriesPoint `json:"trends"`
	TopLinks       []TopLinkItem     `json:"topLinks"`
	Devices        []BreakdownItem   `json:"devices"`
	Browsers       []BreakdownItem   `json:"browsers"`
	OS             []BreakdownItem   `json:"os"`
	Countries      []BreakdownItem   `json:"countries"`
	Referrers      []BreakdownItem   `json:"referrers"`
	TrafficSources []BreakdownItem   `json:"trafficSources"`
	UTMCampaigns   []BreakdownItem   `json:"utmCampaigns"`
	UTMSources     []BreakdownItem   `json:"utmSources"`
	UTMMediums     []BreakdownItem   `json:"utmMediums"`
	RecentActivity []ClickEvent      `json:"recentActivity"`
}

type LinkAnalyticsResponse struct {
	ShortURLID     string            `json:"shortUrlId"`
	Code           string            `json:"code"`
	OriginalURL    string            `json:"originalUrl"`
	Domain         string            `json:"domain,omitempty"`
	Range          DateRange         `json:"range"`
	IncludeBots    bool              `json:"includeBots"`
	Summary        Summary           `json:"summary"`
	Trends         []TimeSeriesPoint `json:"trends"`
	Devices        []BreakdownItem   `json:"devices"`
	Browsers       []BreakdownItem   `json:"browsers"`
	OS             []BreakdownItem   `json:"os"`
	Countries      []BreakdownItem   `json:"countries"`
	Referrers      []BreakdownItem   `json:"referrers"`
	TrafficSources []BreakdownItem   `json:"trafficSources"`
	UTMCampaigns   []BreakdownItem   `json:"utmCampaigns"`
	UTMSources     []BreakdownItem   `json:"utmSources"`
	UTMMediums     []BreakdownItem   `json:"utmMediums"`
	RecentActivity []ClickEvent      `json:"recentActivity"`
}

type LiveSnapshotResponse struct {
	ServerTime     time.Time    `json:"serverTime"`
	Summary        Summary      `json:"summary"`
	RecentActivity []ClickEvent `json:"recentActivity"`
}

type LiveEvent struct {
	Event ClickEvent `json:"event"`
}

// LinkInfo represents link ownership metadata returned by the link lookup callback.
type LinkInfo struct {
	ID          string
	UserID      *string
	Code        string
	OriginalURL string
	Domain      string
}
