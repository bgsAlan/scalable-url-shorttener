package shortener

import (
	"net/url"
	"testing"
)

func TestCheckURLSafety(t *testing.T) {
	blocked := normalizeBlockedDomains([]string{"phish.example", ".bad.test"})

	parse := func(raw string) *url.URL {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		return u
	}

	// Embedded credentials phishing trick
	if err := CheckURLSafety(parse("https://google.com@evil.example/login"), true, blocked); err == nil {
		t.Fatal("expected userinfo URL to be rejected")
	}

	// Default blocked malware test domain & subdomain
	if err := CheckURLSafety(parse("https://malware.testing.google.test/page"), true, blocked); err == nil {
		t.Fatal("expected default blocked domain to be rejected")
	}
	if err := CheckURLSafety(parse("https://sub.phish.example/a"), true, blocked); err == nil {
		t.Fatal("expected configured blocked subdomain to be rejected")
	}

	// Production mode rejects localhost & cloud metadata / private IPs
	for _, raw := range []string{
		"http://localhost:8080/admin",
		"http://127.0.0.1/secret",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.5/internal",
		"http://service.internal/api",
	} {
		if err := CheckURLSafety(parse(raw), false, blocked); err == nil {
			t.Fatalf("expected %s to be rejected when allowLocalhost=false", raw)
		}
	}

	// Development mode still permits localhost for local testing
	if err := CheckURLSafety(parse("http://localhost:5173/demo"), true, blocked); err != nil {
		t.Fatalf("expected localhost allowed in dev mode, got %v", err)
	}

	// Safe public URL passes
	if err := CheckURLSafety(parse("https://go.dev/doc/"), false, blocked); err != nil {
		t.Fatalf("expected safe public URL to pass, got %v", err)
	}
}
