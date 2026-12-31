package analytics

import (
	"testing"
	"time"
)

func BenchmarkParseUserAgent(b *testing.B) {
	ua := "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	b.ReportAllocs()
	for b.Loop() {
		_, _, _ = ParseUserAgent(ua)
	}
}

func BenchmarkDetectBot(b *testing.B) {
	ua := "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
	b.ReportAllocs()
	for b.Loop() {
		_, _ = DetectBot(ua)
	}
}

func BenchmarkComputeVisitorHashWithSecret(b *testing.B) {
	ts := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	ua := "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"
	b.ReportAllocs()
	for b.Loop() {
		_ = ComputeVisitorHashWithSecret("203.0.113.42", ua, ts, "benchmark-hmac-secret-key-32-chars")
	}
}
