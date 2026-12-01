// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// MaxJSONBytes bounds native-API request bodies.
const MaxJSONBytes = 64 << 10

var (
	errUnsupportedMediaType = errors.New("httpx: unsupported media type")
	errUnauthenticated      = errors.New("httpx: no session")
)

// WriteJSON sends v as application/json with status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		WriteProblem(w, NewProblem(http.StatusInternalServerError, CodeInternal, ""))
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// hasBody reports whether the request announces a body.
func hasBody(r *http.Request) bool {
	return r.ContentLength > 0 || r.ContentLength < 0 && r.Body != nil && r.Body != http.NoBody
}

// isJSON reports whether the Content-Type is application/json (any
// parameters, e.g. charset).
func isJSON(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

// isMultipart reports whether the Content-Type is multipart/form-data.
func isMultipart(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "multipart/form-data"
}

// DecodeJSON reads a required JSON object into v: application/json only,
// at most MaxJSONBytes, no unknown members, no trailing data. Errors are
// answered by Error (415, 413 or 400 with the offending member).
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	ok, err := DecodeOptionalJSON(w, r, v)
	if err == nil && !ok {
		return domain.Invalid("", "required", "a JSON body is required")
	}
	return err
}

// DecodeOptionalJSON is DecodeJSON for an optional body; present is false
// when the request has none.
func DecodeOptionalJSON(w http.ResponseWriter, r *http.Request, v any) (present bool, err error) {
	if !hasBody(r) {
		return false, nil
	}
	if !isJSON(r) {
		return false, errUnsupportedMediaType
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxJSONBytes))
	if err != nil {
		return false, err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return false, nil
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return true, jsonProblem(err)
	}
	if dec.More() {
		return true, domain.Invalid("", "syntax", "unexpected data after the JSON value")
	}
	if _, err := dec.Token(); err != io.EOF {
		return true, domain.Invalid("", "syntax", "unexpected data after the JSON value")
	}
	return true, nil
}

// jsonProblem turns a decoding error into a field error.
func jsonProblem(err error) error {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	var inv *domain.InvalidError
	switch {
	case errors.As(err, &inv):
		return inv
	case errors.As(err, &syntax), errors.Is(err, io.ErrUnexpectedEOF):
		return domain.Invalid("", "syntax", "the body is not valid JSON")
	case errors.As(err, &typ):
		field := typ.Field
		if field == "" {
			return domain.Invalid("", "type", "a JSON object is required")
		}
		return domain.Invalid(field, "type", fmt.Sprintf("must be %s", typ.Type.Kind()))
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		name := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), "\"")
		return domain.Invalid(name, "unknown", "unknown member")
	}
	return domain.Invalid("", "invalid", err.Error())
}

// Optional is a JSON member that distinguishes absent (Set false), null
// (Null true) and a value, for PATCH bodies.
type Optional[T any] struct {
	Set   bool
	Null  bool
	Value T
}

// UnmarshalJSON implements json.Unmarshaler.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Null = true
		return nil
	}
	return json.Unmarshal(b, &o.Value)
}

// Time formats t as ISO-8601 UTC with milliseconds (the native API's
// timestamp form).
func Time(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// TimeMs formats epoch milliseconds like Time.
func TimeMs(ms int64) string { return Time(time.UnixMilli(ms)) }
