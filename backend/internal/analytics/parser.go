package analytics

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/url"
	"strings"
	"time"
)

type UTMParams struct {
	Source   string
	Medium   string
	Campaign string
	Term     string
	Content  string
}

var botSignatures = []struct {
	needle string
	name   string
}{
	{"googlebot", "Googlebot"},
	{"bingbot", "Bingbot"},
	{"duckduckbot", "DuckDuckBot"},
	{"baiduspider", "Baiduspider"},
	{"yandexbot", "YandexBot"},
	{"slurp", "Yahoo Slurp"},
	{"applebot", "Applebot"},
	{"facebookexternalhit", "Facebook Crawler"},
	{"facebot", "Facebook Crawler"},
	{"twitterbot", "Twitterbot"},
	{"linkedinbot", "LinkedInBot"},
	{"slackbot", "Slackbot"},
	{"telegrambot", "TelegramBot"},
	{"discordbot", "Discordbot"},
	{"whatsapp", "WhatsApp Preview"},
	{"pinterestbot", "Pinterestbot"},
	{"uptimerobot", "UptimeRobot"},
	{"pingdom", "Pingdom"},
	{"headlesschrome", "Headless Chrome"},
	{"phantomjs", "PhantomJS"},
	{"playwright", "Playwright"},
	{"puppeteer", "Puppeteer"},
	{"curl/", "curl"},
	{"wget/", "wget"},
	{"python-requests", "python-requests"},
	{"python-urllib", "python-urllib"},
	{"go-http-client", "Go HTTP Client"},
	{"axios/", "Axios"},
	{"postmanruntime", "Postman"},
	{"java/", "Java HTTP"},
	{"okhttp", "OkHttp"},
	{"libwww-perl", "libwww-perl"},
	{"ahrefsbot", "AhrefsBot"},
	{"semrushbot", "SemrushBot"},
	{"mj12bot", "MJ12bot"},
	{"dotbot", "DotBot"},
	{"bytespider", "Bytespider"},
	{"gptbot", "GPTBot"},
	{"claudebot", "ClaudeBot"},
	{"bot", "Generic Bot"},
	{"crawler", "Generic Crawler"},
	{"spider", "Generic Spider"},
	{"scraper", "Generic Scraper"},
}

// DetectBot identifies automated crawlers, preview fetchers, and CLI HTTP clients.
func DetectBot(userAgent string) (bool, string) {
	lower := strings.ToLower(strings.TrimSpace(userAgent))
	if lower == "" {
		return false, ""
	}
	for _, sig := range botSignatures {
		if strings.Contains(lower, sig.needle) {
			return true, sig.name
		}
	}
	return false, ""
}

// ParseUserAgent extracts simplified device type, browser, and OS from a User-Agent string.
func ParseUserAgent(userAgent string) (deviceType, browser, os string) {
	trimmed := strings.TrimSpace(userAgent)
	if trimmed == "" {
		return "unknown", "Unknown", "Unknown"
	}
	lower := strings.ToLower(trimmed)

	isBot, _ := DetectBot(trimmed)
	if isBot {
		deviceType = "bot"
	} else {
		switch {
		case strings.Contains(lower, "ipad") || strings.Contains(lower, "tablet") || strings.Contains(lower, "kindle") ||
			(strings.Contains(lower, "android") && !strings.Contains(lower, "mobile")):
			deviceType = "tablet"
		case strings.Contains(lower, "mobile") || strings.Contains(lower, "iphone") || strings.Contains(lower, "ipod") ||
			strings.Contains(lower, "android") || strings.Contains(lower, "blackberry") || strings.Contains(lower, "windows phone"):
			deviceType = "mobile"
		default:
			deviceType = "desktop"
		}
	}

	// Browser detection (order matters because Edge/Opera/Brave include "Chrome" and "Safari")
	switch {
	case strings.Contains(lower, "edg/") || strings.Contains(lower, "edge/"):
		browser = "Edge"
	case strings.Contains(lower, "opr/") || strings.Contains(lower, "opera"):
		browser = "Opera"
	case strings.Contains(lower, "samsungbrowser"):
		browser = "Samsung Internet"
	case strings.Contains(lower, "ucbrowser"):
		browser = "UC Browser"
	case strings.Contains(lower, "firefox/") || strings.Contains(lower, "fxios"):
		browser = "Firefox"
	case strings.Contains(lower, "brave"):
		browser = "Brave"
	case strings.Contains(lower, "chrome/") || strings.Contains(lower, "crios"):
		browser = "Chrome"
	case strings.Contains(lower, "safari/") && !strings.Contains(lower, "chrome"):
		browser = "Safari"
	case strings.Contains(lower, "msie") || strings.Contains(lower, "trident/"):
		browser = "Internet Explorer"
	case isBot:
		_, botName := DetectBot(trimmed)
		if botName != "" {
			browser = botName
		} else {
			browser = "Bot"
		}
	default:
		browser = "Other"
	}

	// OS detection
	switch {
	case strings.Contains(lower, "windows nt") || strings.Contains(lower, "windows phone") || strings.Contains(lower, "win64"):
		os = "Windows"
	case strings.Contains(lower, "android"):
		os = "Android"
	case strings.Contains(lower, "iphone") || strings.Contains(lower, "ipad") || strings.Contains(lower, "ipod"):
		os = "iOS"
	case strings.Contains(lower, "cros"):
		os = "ChromeOS"
	case strings.Contains(lower, "mac os x") || strings.Contains(lower, "macintosh"):
		os = "macOS"
	case strings.Contains(lower, "linux") || strings.Contains(lower, "ubuntu") || strings.Contains(lower, "fedora"):
		os = "Linux"
	default:
		os = "Unknown"
	}

	return deviceType, browser, os
}

// ComputeVisitorHash builds a privacy-safe daily visitor fingerprint (no raw IP is stored).
// Prefer ComputeVisitorHashWithSecret when a server secret is configured.
func ComputeVisitorHash(clientIP, userAgent string, clickedAt time.Time) string {
	return ComputeVisitorHashWithSecret(clientIP, userAgent, clickedAt, "")
}

// ComputeVisitorHashWithSecret computes a keyed HMAC-SHA256 daily fingerprint so raw IPs cannot be
// brute-forced offline from a leaked database snapshot.
func ComputeVisitorHashWithSecret(clientIP, userAgent string, clickedAt time.Time, secret string) string {
	day := clickedAt.UTC().Format("2006-01-02")
	raw := day + "|" + strings.TrimSpace(clientIP) + "|" + strings.TrimSpace(userAgent)
	if strings.TrimSpace(secret) != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(raw))
		return hex.EncodeToString(mac.Sum(nil))
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// ResolveGeo extracts country code and city from reverse proxy / CDN headers, falling back to LOCAL for loopback/private IPs.
func ResolveGeo(countryHeader, cityHeader, clientIP string) (country, city string) {
	country = strings.ToUpper(strings.TrimSpace(countryHeader))
	if len(country) > 8 {
		country = country[:8]
	}
	city = strings.TrimSpace(cityHeader)
	if len(city) > 100 {
		city = city[:100]
	}

	if country != "" && country != "XX" && country != "T1" {
		if city == "" {
			city = "Unknown"
		}
		return country, city
	}

	if ip := net.ParseIP(strings.TrimSpace(clientIP)); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() {
			return "LOCAL", "Localhost"
		}
	}

	if city == "" {
		city = "Unknown"
	}
	return "XX", city
}

// ParseReferrer normalizes a referrer header into full URL (trimmed) and lowercase hostname.
func ParseReferrer(raw string) (refURL, refHost string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", ""
	}
	host := strings.ToLower(strings.TrimPrefix(parsed.Hostname(), "www."))
	if len(host) > 255 {
		host = host[:255]
	}
	return parsed.String(), host
}

func truncate(s string, max int) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) <= max {
		return trimmed
	}
	return trimmed[:max]
}

// ExtractUTM extracts UTM parameters from request query string, falling back to destination URL query params.
func ExtractUTM(requestRawQuery, destinationURL string) UTMParams {
	var utm UTMParams

	fill := func(values url.Values) {
		if utm.Source == "" {
			utm.Source = truncate(values.Get("utm_source"), 100)
		}
		if utm.Medium == "" {
			utm.Medium = truncate(values.Get("utm_medium"), 100)
		}
		if utm.Campaign == "" {
			utm.Campaign = truncate(values.Get("utm_campaign"), 100)
		}
		if utm.Term == "" {
			utm.Term = truncate(values.Get("utm_term"), 100)
		}
		if utm.Content == "" {
			utm.Content = truncate(values.Get("utm_content"), 100)
		}
	}

	if strings.TrimSpace(requestRawQuery) != "" {
		if vals, err := url.ParseQuery(requestRawQuery); err == nil {
			fill(vals)
		}
	}
	if strings.TrimSpace(destinationURL) != "" {
		if parsed, err := url.Parse(destinationURL); err == nil {
			fill(parsed.Query())
		}
	}
	return utm
}

var searchDomains = []string{
	"google.", "bing.com", "yahoo.com", "duckduckgo.com", "yandex.", "baidu.com", "ecosia.org", "brave.com",
}

var socialDomains = []string{
	"facebook.com", "fb.com", "m.facebook.com", "l.facebook.com",
	"instagram.com", "l.instagram.com",
	"twitter.com", "x.com", "t.co",
	"linkedin.com", "lnkd.in",
	"tiktok.com", "youtube.com", "youtu.be",
	"reddit.com", "whatsapp.com", "web.whatsapp.com", "telegram.org", "t.me", "threads.net", "pinterest.com",
}

// ClassifyTrafficSource groups a click into direct, campaign, search, social, email, or referral.
func ClassifyTrafficSource(referrerHost string, utm UTMParams) string {
	medium := strings.ToLower(strings.TrimSpace(utm.Medium))
	if medium == "email" || medium == "newsletter" {
		return "email"
	}
	if strings.TrimSpace(utm.Source) != "" || strings.TrimSpace(utm.Campaign) != "" || medium != "" {
		return "campaign"
	}

	host := strings.ToLower(strings.TrimSpace(referrerHost))
	if host == "" {
		return "direct"
	}
	if strings.Contains(host, "mail.") || strings.Contains(host, "gmail.com") || strings.Contains(host, "outlook.") || strings.Contains(host, "webmail.") {
		return "email"
	}
	for _, sd := range searchDomains {
		if strings.Contains(host, sd) {
			return "search"
		}
	}
	for _, sd := range socialDomains {
		if host == sd || strings.HasSuffix(host, "."+sd) {
			return "social"
		}
	}
	return "referral"
}
