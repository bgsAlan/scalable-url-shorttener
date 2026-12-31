package shortener

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// defaultBlockedDomains holds well-known test/placeholder malicious domains blocked by default.
// Additional domains can be configured via BLOCKED_DOMAINS env variable.
var defaultBlockedDomains = []string{
	"malware.testing.google.test",
	"testsafebrowsing.appspot.com",
}

// CheckURLSafety inspects a parsed destination URL for phishing tricks, blocked domains,
// and unsafe internal/metadata targets when allowLocalhost is false.
func CheckURLSafety(parsed *url.URL, allowLocalhost bool, blockedDomains map[string]struct{}) error {
	if parsed == nil {
		return errors.New("URL tidak valid.")
	}

	// Reject embedded userinfo (e.g. https://trusted.com@evil.example) commonly used for phishing.
	if parsed.User != nil {
		return errors.New("URL tidak boleh mengandung kredensial (user:pass@).")
	}

	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return errors.New("Nama domain pada URL tidak valid.")
	}

	if isDomainBlocked(host, blockedDomains) {
		return errors.New("Domain tujuan diblokir karena terdeteksi berbahaya atau tidak diizinkan.")
	}

	if !allowLocalhost {
		if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
			return errors.New("URL tujuan mengarah ke jaringan internal/lokal yang tidak diizinkan.")
		}
		if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
			return errors.New("URL tujuan mengarah ke alamat IP internal/privat yang tidak diizinkan.")
		}
	}

	return nil
}

func isDomainBlocked(host string, extra map[string]struct{}) bool {
	for _, blocked := range defaultBlockedDomains {
		if host == blocked || strings.HasSuffix(host, "."+blocked) {
			return true
		}
	}
	for blocked := range extra {
		if host == blocked || strings.HasSuffix(host, "."+blocked) {
			return true
		}
	}
	return false
}

func normalizeBlockedDomains(domains []string) map[string]struct{} {
	if len(domains) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(domains))
	for _, d := range domains {
		clean := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(d)), ".")
		if clean != "" {
			out[clean] = struct{}{}
		}
	}
	return out
}
