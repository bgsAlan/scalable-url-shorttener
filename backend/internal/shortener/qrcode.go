package shortener

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"scalable-url-shortener/backend/internal/auth"
	"scalable-url-shortener/backend/internal/httpx"
)

const (
	QRFormatPNG   = "png"
	QRFormatSVG   = "svg"
	DefaultQRSize = 256
	MinQRSize     = 128
	MaxQRSize     = 1024
)

type QROptions struct {
	Format   string
	Size     int
	Download bool
}

type QRResult struct {
	Data        []byte
	ContentType string
	Filename    string
	TargetURL   string
}

// ParseQROptions validates format, pixel size, and download flag from query parameters.
func ParseQROptions(rawFormat, rawSize, rawDownload string) (QROptions, error) {
	format := strings.ToLower(strings.TrimSpace(rawFormat))
	if format == "" {
		format = QRFormatPNG
	}
	if format != QRFormatPNG && format != QRFormatSVG {
		return QROptions{}, &auth.ValidationError{
			Message: "Format QR code tidak valid. Gunakan png atau svg.",
			Fields:  map[string]string{"format": "Format hanya mendukung png atau svg."},
		}
	}

	size := DefaultQRSize
	if trimmed := strings.TrimSpace(rawSize); trimmed != "" {
		parsed, err := strconv.Atoi(trimmed)
		if err != nil || parsed < MinQRSize || parsed > MaxQRSize {
			msg := fmt.Sprintf("Ukuran QR code harus berupa angka antara %d hingga %d piksel.", MinQRSize, MaxQRSize)
			return QROptions{}, &auth.ValidationError{
				Message: msg,
				Fields:  map[string]string{"size": msg},
			}
		}
		size = parsed
	}

	download := false
	if trimmed := strings.TrimSpace(rawDownload); trimmed != "" {
		parsed, err := strconv.ParseBool(trimmed)
		if err != nil {
			download = trimmed == "1"
		} else {
			download = parsed
		}
	}

	return QROptions{
		Format:   format,
		Size:     size,
		Download: download,
	}, nil
}

// BuildShortURL formats the absolute redirect URL for QR encoding.
func (s *Service) BuildShortURL(code string, customDomain string) string {
	cleanDomain := strings.TrimSpace(customDomain)
	if cleanDomain != "" {
		return "https://" + cleanDomain + "/s/" + code
	}
	base := strings.TrimRight(strings.TrimSpace(s.publicBaseURL), "/")
	if base == "" {
		base = "http://localhost:8080"
	}
	return base + "/s/" + code
}

// GenerateQRBytes encodes targetURL into PNG or SVG bytes.
func GenerateQRBytes(targetURL string, opts QROptions) (QRResult, error) {
	qr, err := qrcode.New(targetURL, qrcode.Medium)
	if err != nil {
		return QRResult{}, fmt.Errorf("create qr code: %w", err)
	}

	switch opts.Format {
	case QRFormatSVG:
		svg := renderQRSVG(qr.Bitmap(), opts.Size)
		return QRResult{
			Data:        svg,
			ContentType: "image/svg+xml; charset=utf-8",
			TargetURL:   targetURL,
		}, nil
	default:
		png, err := qr.PNG(opts.Size)
		if err != nil {
			return QRResult{}, fmt.Errorf("encode qr png: %w", err)
		}
		return QRResult{
			Data:        png,
			ContentType: "image/png",
			TargetURL:   targetURL,
		}, nil
	}
}

func renderQRSVG(bitmap [][]bool, size int) []byte {
	modules := len(bitmap)
	var buf bytes.Buffer
	fmt.Fprintf(&buf, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" shape-rendering="crispEdges">`, modules, modules, size, size)
	buf.WriteString(`<rect width="100%" height="100%" fill="#ffffff"/>`)
	buf.WriteString(`<path fill="#000000" d="`)
	for y, row := range bitmap {
		for x := 0; x < len(row); {
			if !row[x] {
				x++
				continue
			}
			runStart := x
			for x < len(row) && row[x] {
				x++
			}
			runLen := x - runStart
			fmt.Fprintf(&buf, "M%d %dh%dv1h-%dz", runStart, y, runLen, runLen)
		}
	}
	buf.WriteString(`"/></svg>`)
	return buf.Bytes()
}

// GenerateQRByCode returns a QR image for a public short code without incrementing clicks.
func (s *Service) GenerateQRByCode(ctx context.Context, code string, host string, opts QROptions) (QRResult, error) {
	normalized, formatErr := validateAliasFormat(code)
	if normalized == "" || formatErr != "" {
		return QRResult{}, ErrInvalidCode
	}

	domainID, domainHost, err := s.resolveHostDomain(ctx, host)
	if err != nil {
		return QRResult{}, err
	}

	item, err := s.repo.FindByCodeInDomain(ctx, normalized, domainID)
	if err != nil {
		return QRResult{}, err
	}
	if !item.IsActive {
		return QRResult{}, ErrLinkInactive
	}
	if IsExpired(item.ExpiresAt, time.Now().UTC()) {
		return QRResult{}, ErrExpired
	}

	targetDomain := item.Domain
	if targetDomain == "" {
		targetDomain = domainHost
	}
	targetURL := s.BuildShortURL(item.Code, targetDomain)
	res, err := GenerateQRBytes(targetURL, opts)
	if err != nil {
		return QRResult{}, err
	}
	res.Filename = fmt.Sprintf("qr-%s.%s", item.Code, opts.Format)
	return res, nil
}

// GenerateQRByID returns a QR image for an owned short URL (owner or admin) without incrementing clicks.
func (s *Service) GenerateQRByID(ctx context.Context, actorID string, actorRole auth.Role, targetID string, opts QROptions) (QRResult, error) {
	trimmedID := strings.TrimSpace(targetID)
	if trimmedID == "" {
		return QRResult{}, ErrNotFound
	}

	item, err := s.repo.FindByID(ctx, trimmedID)
	if err != nil {
		return QRResult{}, err
	}
	if actorRole != auth.RoleAdmin && (item.UserID == nil || *item.UserID != actorID) {
		return QRResult{}, ErrForbidden
	}

	targetURL := s.BuildShortURL(item.Code, item.Domain)
	res, err := GenerateQRBytes(targetURL, opts)
	if err != nil {
		return QRResult{}, err
	}
	res.Filename = fmt.Sprintf("qr-%s.%s", item.Code, opts.Format)
	return res, nil
}

func writeQRResponse(w http.ResponseWriter, res QRResult, download bool) {
	w.Header().Set("Content-Type", res.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=300")
	if download && res.Filename != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, res.Filename))
	} else if res.Filename != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, res.Filename))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Data)
}

func (h *Handler) QRByCode(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opts, err := ParseQROptions(q.Get("format"), q.Get("size"), q.Get("download"))
	if err != nil {
		h.writeError(w, err)
		return
	}

	res, err := h.service.GenerateQRByCode(r.Context(), r.PathValue("code"), r.Host, opts)
	if err != nil {
		if errors.Is(err, ErrInvalidCode) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrLinkInactive) || errors.Is(err, ErrExpired) {
			h.writeError(w, err)
			return
		}
		h.logger.Error("qr by code error", "error", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Gagal membuat QR code.")
		return
	}

	writeQRResponse(w, res, opts.Download)
}

func (h *Handler) QRByID(w http.ResponseWriter, r *http.Request) {
	actorID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "Autentikasi diperlukan.")
		return
	}
	actorRole := auth.UserRoleFromContext(r.Context())

	q := r.URL.Query()
	opts, err := ParseQROptions(q.Get("format"), q.Get("size"), q.Get("download"))
	if err != nil {
		h.writeError(w, err)
		return
	}

	res, err := h.service.GenerateQRByID(r.Context(), actorID, actorRole, r.PathValue("id"), opts)
	if err != nil {
		h.writeError(w, err)
		return
	}

	writeQRResponse(w, res, opts.Download)
}
