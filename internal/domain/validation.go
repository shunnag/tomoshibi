// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package domain

import "strings"

// FieldError describes one invalid member of an input object. Field is the
// JSON member name ("" for the object as a whole), Code a stable
// machine-readable reason (too_long, required, invalid, not_supported ...).
type FieldError struct {
	Field   string
	Code    string
	Message string
}

// InvalidError is an input validation failure with per-member details. The
// native API answers it with 400 and code invalid_input.
type InvalidError struct {
	Fields []FieldError
}

func (e *InvalidError) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.Field + ": " + f.Code
	}
	return "invalid input: " + strings.Join(parts, ", ")
}

// Invalid returns an *InvalidError with one member error.
func Invalid(field, code, message string) *InvalidError {
	return &InvalidError{Fields: []FieldError{{Field: field, Code: code, Message: message}}}
}
