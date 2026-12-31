package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleErrorSanitizesInternalFailures(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/boom", nil)

	HandleError(rec, req, nil, errors.New("pq: password authentication failed"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "password") {
		t.Fatalf("internal error leaked to client: %s", rec.Body.String())
	}

	// Client-facing AppError preserves status & message
	rec2 := httptest.NewRecorder()
	HandleError(rec2, req, nil, NotFound("Link tidak ditemukan."))
	if rec2.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec2.Code)
	}
	var resp ErrorResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &resp); err != nil || resp.Error != "Link tidak ditemukan." {
		t.Fatalf("unexpected error response: %s", rec2.Body.String())
	}
}
