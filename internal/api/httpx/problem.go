// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Problem is an RFC 9457 problem document with the stable code of
// api/openapi.yaml (components/schemas/Problem).
type Problem struct {
	Type   string       `json:"type"`
	Title  string       `json:"title"`
	Status int          `json:"status"`
	Detail string       `json:"detail,omitempty"`
	Code   string       `json:"code"`
	Errors []FieldError `json:"errors,omitempty"`
	Limit  string       `json:"limit,omitempty"`
	Max    *int64       `json:"max,omitempty"`
}

// FieldError is one member of Problem.errors.
type FieldError struct {
	Field   string `json:"field,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// Stable problem codes.
const (
	CodeInvalidInput         = "invalid_input"
	CodeUnauthenticated      = "unauthenticated"
	CodeInvalidCredentials   = "invalid_credentials"
	CodeForbidden            = "forbidden"
	CodeInvalidSetupCode     = "invalid_setup_code"
	CodeNotFound             = "not_found"
	CodeConflict             = "conflict"
	CodeSetupDone            = "setup_done"
	CodeQuotaExceeded        = "quota_exceeded"
	CodeTooLarge             = "too_large"
	CodeUnsupportedMediaType = "unsupported_media_type"
	CodeRateLimited          = "rate_limited"
	CodeMethodNotAllowed     = "method_not_allowed"
	CodeNotImplemented       = "not_implemented"
	CodeInternal             = "internal"
)

// NewProblem returns a problem with the standard title of status.
func NewProblem(status int, code, detail string) Problem {
	return Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Code: code, Detail: detail}
}

// WriteProblem sends p as application/problem+json.
func WriteProblem(w http.ResponseWriter, p Problem) {
	b, err := json.Marshal(p)
	if err != nil {
		b = []byte(`{"type":"about:blank","title":"Internal Server Error","status":500,"code":"internal"}`)
		p.Status = http.StatusInternalServerError
	}
	h := w.Header()
	h.Set("Content-Type", "application/problem+json")
	h.Set("Cache-Control", "no-store")
	h.Del("Content-Disposition")
	w.WriteHeader(p.Status)
	_, _ = w.Write(b)
}

// Error answers err as a problem document. The contract errors of core,
// store and auth map to their statuses; anything else is logged and
// answered 500 without details.
func Error(w http.ResponseWriter, r *http.Request, err error) {
	WriteProblem(w, ProblemFor(r, err))
}

// ProblemFor maps err to its problem document (see Error).
func ProblemFor(r *http.Request, err error) Problem {
	var inv *domain.InvalidError
	var quota *store.QuotaError
	var throttled *auth.ThrottledError
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &inv):
		p := NewProblem(http.StatusBadRequest, CodeInvalidInput, "the request has invalid members")
		for _, f := range inv.Fields {
			p.Errors = append(p.Errors, FieldError(f))
		}
		return p
	case errors.Is(err, errUnsupportedMediaType):
		return NewProblem(http.StatusUnsupportedMediaType, CodeUnsupportedMediaType, "send the body as application/json")
	case errors.As(err, &tooLarge):
		return NewProblem(http.StatusRequestEntityTooLarge, CodeTooLarge, "the request body is too large")
	case errors.Is(err, core.ErrInvalid):
		return NewProblem(http.StatusBadRequest, CodeInvalidInput, "")
	case errors.As(err, &quota):
		p := NewProblem(http.StatusConflict, CodeQuotaExceeded, "the "+quota.Limit+" quota is reached")
		p.Limit = quota.Limit
		m := quota.Max
		p.Max = &m
		return p
	case errors.Is(err, auth.ErrSetupDone):
		return NewProblem(http.StatusConflict, CodeSetupDone, "the instance already has an administrator")
	case errors.Is(err, store.ErrConflict):
		return NewProblem(http.StatusConflict, CodeConflict, "")
	case errors.Is(err, auth.ErrInvalidCredentials):
		return NewProblem(http.StatusUnauthorized, CodeInvalidCredentials, "wrong e-mail address or password")
	case errors.Is(err, auth.ErrNoSession), errors.Is(err, errUnauthenticated):
		return NewProblem(http.StatusUnauthorized, CodeUnauthenticated, "log in first")
	case errors.Is(err, auth.ErrBadSetupCode):
		return NewProblem(http.StatusForbidden, CodeInvalidSetupCode, "the setup code is not valid")
	case errors.Is(err, core.ErrForbidden):
		return NewProblem(http.StatusForbidden, CodeForbidden, "")
	case errors.Is(err, core.ErrNotFound), errors.Is(err, store.ErrNotFound):
		return NewProblem(http.StatusNotFound, CodeNotFound, "")
	case errors.As(err, &throttled):
		return NewProblem(http.StatusTooManyRequests, CodeRateLimited, "too many attempts; wait before trying again")
	case errors.Is(err, core.ErrNotImplemented), errors.Is(err, store.ErrNotImplemented):
		return NewProblem(http.StatusNotImplemented, CodeNotImplemented, "")
	}
	if errors.Is(err, context.Canceled) {
		slog.Debug("request cancelled", "method", r.Method, "path", r.URL.Path)
	} else {
		slog.Error("native API request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	}
	return NewProblem(http.StatusInternalServerError, CodeInternal, "")
}

// WriteError is Error plus the Retry-After header of throttled answers.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var throttled *auth.ThrottledError
	if errors.As(err, &throttled) {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(throttled.RetryAfter.Seconds()))))
	}
	Error(w, r, err)
}
