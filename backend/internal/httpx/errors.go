package httpx

import (
	"errors"
	"log/slog"
	"net/http"
)

// AppError provides a centralized, typed HTTP error contract across all modules.
type AppError struct {
	Status  int
	Code    string
	Message string
	Fields  map[string]string
	Err     error
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *AppError) Unwrap() error { return e.Err }

func NewAppError(status int, code, message string, err error) *AppError {
	return &AppError{Status: status, Code: code, Message: message, Err: err}
}

func BadRequest(message string) *AppError {
	return &AppError{Status: http.StatusBadRequest, Code: "bad_request", Message: message}
}

func Unauthorized(message string) *AppError {
	return &AppError{Status: http.StatusUnauthorized, Code: "unauthorized", Message: message}
}

func Forbidden(message string) *AppError {
	return &AppError{Status: http.StatusForbidden, Code: "forbidden", Message: message}
}

func NotFound(message string) *AppError {
	return &AppError{Status: http.StatusNotFound, Code: "not_found", Message: message}
}

func Conflict(message string) *AppError {
	return &AppError{Status: http.StatusConflict, Code: "conflict", Message: message}
}

func TooManyRequests(message string) *AppError {
	return &AppError{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: message}
}

func Internal(err error) *AppError {
	return &AppError{
		Status:  http.StatusInternalServerError,
		Code:    "internal_error",
		Message: "Terjadi kesalahan pada server.",
		Err:     err,
	}
}

// HandleError writes a safe JSON error response and logs 5xx failures with request correlation.
// Internal error details are never leaked to clients.
func HandleError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error) {
	var appErr *AppError
	if !errors.As(err, &appErr) {
		appErr = Internal(err)
	}

	if appErr.Status >= http.StatusInternalServerError && logger != nil {
		attrs := []any{
			"code", appErr.Code,
			"status", appErr.Status,
			"error", err,
		}
		if r != nil {
			attrs = append(attrs, "method", r.Method, "path", r.URL.Path, "request_id", RequestIDFromContext(r.Context()))
		}
		logger.Error("http handler error", attrs...)
	}

	if appErr.Status >= http.StatusInternalServerError {
		WriteError(w, appErr.Status, "Terjadi kesalahan pada server.")
		return
	}
	if len(appErr.Fields) > 0 {
		WriteJSON(w, appErr.Status, ErrorResponse{Error: appErr.Message, Fields: appErr.Fields})
		return
	}
	WriteError(w, appErr.Status, appErr.Message)
}
