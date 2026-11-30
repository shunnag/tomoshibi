// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package mailer sends e-mail for account flows (activation, password reset,
// invitations) and for e-mail notification targets.
//
// Contract (orchestrator-owned, M3): account code and notification delivery
// depend only on the Mailer interface. The SMTP implementation lives in this
// package (smtp.go) and reads the smtp.* runtime settings; when smtp.host is
// empty, Configured reports false and callers fall back (for example an
// administrator-made reset link instead of a reset e-mail).
package mailer

import (
	"context"
	"errors"
)

// ErrNotConfigured is returned by Send when no SMTP server is configured.
var ErrNotConfigured = errors.New("mailer: smtp is not configured")

// Message is one plain-text UTF-8 e-mail. The From address comes from the
// smtp.from setting; implementations encode headers (RFC 2047) themselves.
type Message struct {
	To      []string
	Subject string
	Text    string
}

// Mailer sends e-mail.
type Mailer interface {
	// Configured reports whether Send can deliver mail at all.
	Configured() bool
	// Send delivers msg or returns an error; it honours ctx cancellation.
	Send(ctx context.Context, msg Message) error
}

// Disabled is a Mailer for instances without SMTP.
type Disabled struct{}

// Configured reports false.
func (Disabled) Configured() bool { return false }

// Send always fails with ErrNotConfigured.
func (Disabled) Send(context.Context, Message) error { return ErrNotConfigured }
