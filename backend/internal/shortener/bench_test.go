package shortener

import (
	"net/url"
	"testing"
	"time"
)

func BenchmarkGenerateRandomCode(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, err := GenerateRandomCode(7); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCheckURLSafety(b *testing.B) {
	parsed, err := url.Parse("https://go.dev/doc/effective_go")
	if err != nil {
		b.Fatal(err)
	}
	blocked := normalizeBlockedDomains([]string{"phish.example", "malware.example", "scam.test"})
	b.ReportAllocs()
	for b.Loop() {
		if err := CheckURLSafety(parsed, false, blocked); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCachedRedirectRoundTrip(b *testing.B) {
	now := time.Now().UTC().Add(24 * time.Hour)
	item := ShortURL{
		ID:            "url-bench-1",
		Code:          "bench01",
		NormalizedURL: "https://example.com/landing-page",
		RedirectCode:  302,
		ExpiresAt:     &now,
		IsActive:      true,
	}
	b.ReportAllocs()
	for b.Loop() {
		raw, err := toCachedRedirect(item)
		if err != nil {
			b.Fatal(err)
		}
		if _, ok := fromCachedRedirect(raw); !ok {
			b.Fatal("decode failed")
		}
	}
}
