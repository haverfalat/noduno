package errors

import (
	"fmt"
	"net/http"
)

// Code is a canonical machine-readable error code shared across API, Agent, and Admin.
type Code string

const (
	ErrValidation   Code = "validation_error"
	ErrUnauthorized Code = "unauthorized"
	ErrForbidden    Code = "forbidden"
	ErrNotFound     Code = "not_found"
	ErrOffline      Code = "device_offline"
	ErrUnsupported  Code = "unsupported"
	ErrTimeout      Code = "timeout"
	ErrCancelled    Code = "cancelled"
	ErrConflict     Code = "conflict"
	ErrInternal     Code = "internal_error"
)

// AppError is the canonical structured error contract across Noduno components.
type AppError struct {
	Code      Code           `json:"code"`
	Category  string         `json:"category,omitempty"`
	Message   string         `json:"message"`
	Retryable bool           `json:"retryable,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
	Cause     error          `json:"-"`
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Code)
}

func (e *AppError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// HTTPStatus maps canonical error codes to consistent HTTP status codes.
func (e *AppError) HTTPStatus() int {
	if e == nil {
		return http.StatusOK
	}
	switch e.Code {
	case ErrValidation:
		return http.StatusBadRequest
	case ErrUnauthorized:
		return http.StatusUnauthorized
	case ErrForbidden:
		return http.StatusForbidden
	case ErrNotFound:
		return http.StatusNotFound
	case ErrOffline, ErrConflict:
		return http.StatusConflict
	case ErrUnsupported:
		return http.StatusNotImplemented
	case ErrTimeout:
		return http.StatusGatewayTimeout
	case ErrCancelled:
		return 499
	default:
		return http.StatusInternalServerError
	}
}

func Validation(format string, args ...any) *AppError {
	return &AppError{Code: ErrValidation, Category: "validation", Message: fmt.Sprintf(format, args...)}
}

func Forbidden(format string, args ...any) *AppError {
	return &AppError{Code: ErrForbidden, Category: "auth", Message: fmt.Sprintf(format, args...)}
}

func NotFound(format string, args ...any) *AppError {
	return &AppError{Code: ErrNotFound, Category: "resource", Message: fmt.Sprintf(format, args...)}
}

func Offline(format string, args ...any) *AppError {
	return &AppError{Code: ErrOffline, Category: "transport", Message: fmt.Sprintf(format, args...), Retryable: true}
}

func Unsupported(format string, args ...any) *AppError {
	return &AppError{Code: ErrUnsupported, Category: "capability", Message: fmt.Sprintf(format, args...)}
}

func Timeout(format string, args ...any) *AppError {
	return &AppError{Code: ErrTimeout, Category: "execution", Message: fmt.Sprintf(format, args...), Retryable: true}
}

func Internal(err error, format string, args ...any) *AppError {
	return &AppError{Code: ErrInternal, Category: "internal", Message: fmt.Sprintf(format, args...), Cause: err}
}
