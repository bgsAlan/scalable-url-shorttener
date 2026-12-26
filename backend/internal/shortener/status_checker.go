package shortener

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

var (
	errTooManyRedirects = errors.New("terlalu banyak redirect")
	cgnatPrefix         = netip.MustParsePrefix("100.64.0.0/10")
)

type LinkChecker interface {
	Check(ctx context.Context, rawURL string) LinkStatusResult
}

type LinkStatusResult struct {
	FinalURL       string
	Status         LinkStatus
	Healthy        bool
	HTTPStatus     *int
	Redirected     bool
	RedirectCount  int
	ResponseTimeMs int
	MethodUsed     string
	Error          string
	CheckedAt      time.Time
}

type HTTPLinkChecker struct {
	timeout      time.Duration
	maxRedirects int
	allowPrivate bool
	transport    http.RoundTripper
}

func NewHTTPLinkChecker(timeout time.Duration) *HTTPLinkChecker {
	if timeout <= 0 {
		timeout = DefaultStatusTimeout
	}
	checker := &HTTPLinkChecker{
		timeout:      timeout,
		maxRedirects: MaxStatusRedirects,
		allowPrivate: false,
	}
	checker.transport = &http.Transport{
		Proxy:                 nil,
		DialContext:           checker.safeDialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   4 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		DisableKeepAlives:     true,
	}
	return checker
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		cgnatPrefix.Contains(addr) {
		return true
	}
	return false
}

func (c *HTTPLinkChecker) safeDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("%w: alamat tujuan tidak valid", ErrUnsafeTarget)
	}

	if !c.allowPrivate && strings.EqualFold(host, "localhost") {
		return nil, fmt.Errorf("%w: akses ke host lokal tidak diizinkan", ErrUnsafeTarget)
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}

	if !c.allowPrivate {
		for _, ipAddr := range ips {
			if isBlockedIP(ipAddr.IP) {
				return nil, fmt.Errorf("%w: URL mengarah ke alamat jaringan internal atau lokal yang diblokir", ErrUnsafeTarget)
			}
		}
	}

	dialer := &net.Dialer{
		Timeout:   4 * time.Second,
		KeepAlive: -1,
	}

	// Dial the resolved IP directly to prevent DNS rebinding between check and connect.
	var lastErr error
	for _, ipAddr := range ips {
		target := net.JoinHostPort(ipAddr.IP.String(), port)
		conn, dialErr := dialer.DialContext(ctx, network, target)
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

func (c *HTTPLinkChecker) precheckHost(hostname string) error {
	if c.allowPrivate {
		return nil
	}
	if strings.EqualFold(hostname, "localhost") {
		return fmt.Errorf("%w: akses ke host lokal tidak diizinkan", ErrUnsafeTarget)
	}
	if ip := net.ParseIP(hostname); ip != nil && isBlockedIP(ip) {
		return fmt.Errorf("%w: URL mengarah ke alamat jaringan internal atau lokal yang diblokir", ErrUnsafeTarget)
	}
	return nil
}

func (c *HTTPLinkChecker) Check(ctx context.Context, rawURL string) LinkStatusResult {
	checkedAt := time.Now().UTC()
	start := time.Now()

	parsed, err := parseSafeTarget(rawURL)
	if err != nil {
		return LinkStatusResult{
			Status:         LinkStatusUnsafe,
			Healthy:        false,
			ResponseTimeMs: elapsedMs(start),
			Error:          "URL tujuan tidak aman atau tidak menggunakan protokol http/https.",
			CheckedAt:      checkedAt,
		}
	}

	if err := c.precheckHost(parsed.Hostname()); err != nil {
		return LinkStatusResult{
			Status:         LinkStatusUnsafe,
			Healthy:        false,
			ResponseTimeMs: elapsedMs(start),
			Error:          "URL mengarah ke alamat jaringan internal atau lokal yang diblokir.",
			CheckedAt:      checkedAt,
		}
	}

	checkCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	method := http.MethodHead
	resp, redirectCount, finalURL, err := c.doProbe(checkCtx, method, parsed.String())
	if err == nil && resp != nil && shouldFallbackToGET(resp.StatusCode) {
		closeBody(resp.Body)
		method = http.MethodGet
		resp, redirectCount, finalURL, err = c.doProbe(checkCtx, method, parsed.String())
	}

	if resp != nil {
		defer closeBody(resp.Body)
	}

	result := LinkStatusResult{
		FinalURL:       finalURL,
		Redirected:     redirectCount > 0,
		RedirectCount:  redirectCount,
		ResponseTimeMs: elapsedMs(start),
		MethodUsed:     method,
		CheckedAt:      checkedAt,
	}

	if err != nil {
		if resp != nil {
			code := resp.StatusCode
			result.HTTPStatus = &code
		}
		status, msg := classifyProbeError(err, c.maxRedirects)
		result.Status = status
		result.Healthy = false
		result.Error = msg
		return result
	}

	code := resp.StatusCode
	result.HTTPStatus = &code
	if result.FinalURL == "" && resp.Request != nil && resp.Request.URL != nil {
		result.FinalURL = resp.Request.URL.String()
	}

	switch {
	case code >= 200 && code < 300:
		result.Status = LinkStatusActive
		result.Healthy = true
	case code >= 300 && code < 400:
		result.Status = LinkStatusRedirect
		result.Healthy = false
		result.Error = fmt.Sprintf("URL mengembalikan status redirect HTTP %d tanpa halaman tujuan akhir.", code)
	default:
		result.Status = LinkStatusBroken
		result.Healthy = false
		if text := http.StatusText(code); text != "" {
			result.Error = fmt.Sprintf("URL mengembalikan status HTTP %d (%s).", code, text)
		} else {
			result.Error = fmt.Sprintf("URL mengembalikan status HTTP %d.", code)
		}
	}

	return result
}

func (c *HTTPLinkChecker) doProbe(ctx context.Context, method, targetURL string) (*http.Response, int, string, error) {
	redirectCount := 0
	finalURL := targetURL

	client := &http.Client{
		Transport: c.transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= c.maxRedirects {
				return errTooManyRedirects
			}
			parsed, err := parseSafeTarget(req.URL.String())
			if err != nil {
				return fmt.Errorf("%w: redirect mengarah ke URL yang tidak aman", ErrUnsafeTarget)
			}
			if err := c.precheckHost(parsed.Hostname()); err != nil {
				return err
			}
			redirectCount = len(via)
			finalURL = parsed.String()
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, nil)
	if err != nil {
		return nil, redirectCount, finalURL, err
	}
	req.Header.Set("User-Agent", StatusUserAgent)
	req.Header.Set("Accept", "*/*")

	resp, err := client.Do(req)
	return resp, redirectCount, finalURL, err
}

func shouldFallbackToGET(statusCode int) bool {
	return statusCode == http.StatusMethodNotAllowed ||
		statusCode == http.StatusNotImplemented ||
		statusCode == http.StatusForbidden
}

func classifyProbeError(err error, maxRedirects int) (LinkStatus, string) {
	if errors.Is(err, ErrUnsafeTarget) {
		return LinkStatusUnsafe, "URL mengarah ke alamat jaringan internal atau lokal yang diblokir."
	}
	if errors.Is(err, errTooManyRedirects) {
		return LinkStatusRedirect, fmt.Sprintf("Terlalu banyak redirect (maksimal %d kali).", maxRedirects)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return LinkStatusTimeout, "Waktu koneksi habis saat memeriksa URL tujuan."
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return LinkStatusTimeout, "Waktu koneksi habis saat memeriksa URL tujuan."
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return LinkStatusUnreachable, "Domain tujuan tidak ditemukan atau gagal di-resolve."
	}
	return LinkStatusUnreachable, "URL tujuan tidak dapat dijangkau."
}

func closeBody(body io.ReadCloser) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 512))
	_ = body.Close()
}

func elapsedMs(start time.Time) int {
	ms := int(time.Since(start).Milliseconds())
	if ms < 0 {
		return 0
	}
	return ms
}
