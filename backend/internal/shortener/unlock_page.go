package shortener

import (
	"errors"
	"html/template"
	"net/http"
	"strings"

	"scalable-url-shortener/backend/internal/httpx"
)

const maxUnlockFormBytes = 8 << 10 // 8 KiB

type unlockPageData struct {
	Code     string
	Error    string
	Locked   bool
	Headline string
	Message  string
}

var unlockPageTmpl = template.Must(template.New("unlock").Parse(`<!doctype html>
<html lang="id">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{if .Locked}}Tautan Dilindungi Password{{else}}{{.Headline}}{{end}}</title>
  <style>
    * { box-sizing: border-box; }
    body {
      margin: 0;
      min-height: 100vh;
      display: flex;
      align-items: center;
      justify-content: center;
      padding: 24px;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      color: #0f172a;
      background: radial-gradient(circle at top, #eef2ff 0%, #f8fafc 55%, #f1f5f9 100%);
    }
    .card {
      width: 100%;
      max-width: 420px;
      background: #ffffff;
      border: 1px solid #e2e8f0;
      border-radius: 20px;
      padding: 28px;
      box-shadow: 0 20px 45px -20px rgba(15, 23, 42, 0.18);
    }
    .badge {
      display: inline-flex;
      align-items: center;
      gap: 6px;
      padding: 4px 10px;
      border-radius: 999px;
      background: #eef2ff;
      color: #4338ca;
      font-size: 12px;
      font-weight: 600;
      margin-bottom: 14px;
    }
    h1 {
      margin: 0 0 6px;
      font-size: 20px;
      font-weight: 700;
      letter-spacing: -0.01em;
    }
    .subtitle {
      margin: 0 0 20px;
      font-size: 13px;
      line-height: 1.5;
      color: #475569;
    }
    .code {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      color: #4f46e5;
      font-weight: 600;
    }
    .alert {
      margin: 0 0 14px;
      padding: 10px 12px;
      border-radius: 10px;
      border: 1px solid #fecaca;
      background: #fef2f2;
      color: #b91c1c;
      font-size: 13px;
    }
    label {
      display: block;
      margin-bottom: 6px;
      font-size: 13px;
      font-weight: 600;
      color: #334155;
    }
    input[type="password"] {
      width: 100%;
      padding: 11px 14px;
      border: 1px solid #cbd5e1;
      border-radius: 12px;
      font-size: 14px;
      outline: none;
      transition: border-color 0.15s, box-shadow 0.15s;
    }
    input[type="password"]:focus {
      border-color: #4f46e5;
      box-shadow: 0 0 0 4px rgba(79, 70, 229, 0.12);
    }
    button {
      margin-top: 14px;
      width: 100%;
      padding: 11px 16px;
      border: 0;
      border-radius: 12px;
      background: #4f46e5;
      color: #ffffff;
      font-size: 14px;
      font-weight: 600;
      cursor: pointer;
      transition: background 0.15s;
    }
    button:hover { background: #4338ca; }
    .hint {
      margin: 16px 0 0;
      text-align: center;
      font-size: 11px;
      color: #94a3b8;
    }
  </style>
</head>
<body>
  <main class="card">
    {{if .Locked}}
      <div class="badge">&#128274; Dilindungi Password</div>
      <h1>Masukkan Password</h1>
      <p class="subtitle">
        Tautan <span class="code">/s/{{.Code}}</span> dilindungi password. Masukkan password untuk melanjutkan ke halaman tujuan.
      </p>
      {{if .Error}}
        <div class="alert" role="alert">{{.Error}}</div>
      {{end}}
      <form method="POST" action="/s/{{.Code}}" autocomplete="off">
        <label for="link-password">Password</label>
        <input id="link-password" name="password" type="password" placeholder="Masukkan password tautan" required autofocus>
        <button type="submit">Buka Tautan</button>
      </form>
      <p class="hint">URL tujuan baru akan dibuka setelah password terverifikasi.</p>
    {{else}}
      <div class="badge">Short URL</div>
      <h1>{{.Headline}}</h1>
      <p class="subtitle">{{.Message}}</p>
    {{end}}
  </main>
</body>
</html>`))

func wantsHTML(r *http.Request) bool {
	if r.Method == http.MethodHead {
		return false
	}
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html")
}

func writeUnlockSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
}

func renderUnlockPage(w http.ResponseWriter, status int, data unlockPageData) {
	writeUnlockSecurityHeaders(w)
	w.WriteHeader(status)
	_ = unlockPageTmpl.Execute(w, data)
}

func (h *Handler) UnlockFormSubmit(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	r.Body = http.MaxBytesReader(w, r.Body, maxUnlockFormBytes)
	if err := r.ParseForm(); err != nil {
		renderUnlockPage(w, http.StatusBadRequest, unlockPageData{
			Code:   code,
			Locked: true,
			Error:  "Permintaan tidak valid. Silakan coba lagi.",
		})
		return
	}

	password := r.PostFormValue("password")
	resp, err := h.service.UnlockByCodeWithHost(r.Context(), code, password, r.Host)
	if err != nil {
		switch {
		case errors.Is(err, ErrPasswordRequired), errors.Is(err, ErrInvalidPassword):
			renderUnlockPage(w, http.StatusUnauthorized, unlockPageData{
				Code:   code,
				Locked: true,
				Error:  "Password salah. Silakan coba lagi.",
			})
		case errors.Is(err, ErrNotFound), errors.Is(err, ErrInvalidCode):
			renderUnlockPage(w, http.StatusNotFound, unlockPageData{
				Headline: "Tautan Tidak Ditemukan",
				Message:  ErrNotFound.Error(),
			})
		case errors.Is(err, ErrLinkBlocked):
			renderUnlockPage(w, http.StatusUnavailableForLegalReasons, unlockPageData{
				Headline: "Tautan Diblokir",
				Message:  ErrLinkBlocked.Error(),
			})
		case errors.Is(err, ErrLinkInactive):
			renderUnlockPage(w, http.StatusLocked, unlockPageData{
				Headline: "Tautan Nonaktif",
				Message:  ErrLinkInactive.Error(),
			})
		case errors.Is(err, ErrExpired):
			renderUnlockPage(w, http.StatusGone, unlockPageData{
				Headline: "Tautan Kedaluwarsa",
				Message:  ErrExpired.Error(),
			})
		case errors.Is(err, ErrUnsafeTarget):
			renderUnlockPage(w, http.StatusUnprocessableEntity, unlockPageData{
				Headline: "Tautan Tidak Aman",
				Message:  ErrUnsafeTarget.Error(),
			})
		default:
			h.logger.Error("short url unlock form error", "code", code, "error", err)
			httpx.WriteError(w, http.StatusInternalServerError, "Terjadi kesalahan pada server.")
		}
		return
	}

	h.service.RecordClickAsync(buildClickMeta(r, resp.ShortURLID, resp.OwnerID, resp.Code, resp.NormalizedURL, http.StatusSeeOther))

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer-when-downgrade")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.Redirect(w, r, resp.NormalizedURL, http.StatusSeeOther)
}
