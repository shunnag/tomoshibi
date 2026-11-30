// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package mailer

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"

	"github.com/shunnag/tomoshibi/internal/config"
)

// messageID returns a random Message-ID in the sender's domain (go-mail's
// default would carry the host name of the server).
func messageID(from string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	domain := "tomoshibi.invalid"
	if a, err := mail.ParseAddress(from); err == nil {
		if _, d, ok := strings.Cut(a.Address, "@"); ok && d != "" {
			domain = d
		}
	}
	return hex.EncodeToString(b) + "@" + domain
}

// DefaultTimeout bounds connecting to the SMTP server and each exchange.
const DefaultTimeout = 15 * time.Second

// SMTPOptions configure NewSMTP.
type SMTPOptions struct {
	// Open turns the stored smtp.password into the password (the value is
	// encrypted at rest, DESIGN 11.4); nil uses the stored value as is.
	Open func(stored string) (string, error)
	// TLSConfig is the base TLS configuration (tests trust their own
	// certificate); nil = the system roots. ServerName is always the host.
	TLSConfig *tls.Config
	// Timeout defaults to DefaultTimeout.
	Timeout time.Duration
}

// SMTP sends mail through the server of the smtp.* runtime settings
// (DESIGN 13.2). The settings are read at every Send, so that a change in
// the admin settings takes effect at once.
type SMTP struct {
	settings func() config.Snapshot
	o        SMTPOptions
}

var _ Mailer = (*SMTP)(nil)

// NewSMTP returns the mailer; settings returns the current runtime
// settings.
func NewSMTP(settings func() config.Snapshot, o SMTPOptions) *SMTP {
	if o.Timeout <= 0 {
		o.Timeout = DefaultTimeout
	}
	return &SMTP{settings: settings, o: o}
}

// Configured reports whether a server and a valid sender address are set.
func (m *SMTP) Configured() bool {
	s := m.settings()
	if s.String(config.KeySMTPHost) == "" {
		return false
	}
	_, err := mail.ParseAddress(s.String(config.KeySMTPFrom))
	return err == nil
}

// Send delivers msg. Errors never contain the password.
func (m *SMTP) Send(ctx context.Context, msg Message) error {
	if !m.Configured() {
		return ErrNotConfigured
	}
	if len(msg.To) == 0 {
		return errors.New("mailer: no recipient")
	}
	s := m.settings()
	host := s.String(config.KeySMTPHost)
	opts := []gomail.Option{gomail.WithPort(int(s.Int(config.KeySMTPPort))), gomail.WithTimeout(m.o.Timeout)}
	switch s.String(config.KeySMTPTLS) {
	case "tls":
		opts = append(opts, gomail.WithSSL())
	case "none":
		opts = append(opts, gomail.WithTLSPolicy(gomail.NoTLS))
	default: // starttls
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSMandatory))
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12}
	if m.o.TLSConfig != nil {
		tc = m.o.TLSConfig.Clone()
	}
	tc.ServerName = host
	opts = append(opts, gomail.WithTLSConfig(tc))
	if user := s.String(config.KeySMTPUser); user != "" {
		pw := s.String(config.KeySMTPPassword)
		if m.o.Open != nil && pw != "" {
			var err error
			if pw, err = m.o.Open(pw); err != nil {
				return fmt.Errorf("mailer: the stored SMTP password cannot be read; enter it again: %w", err)
			}
		}
		// PLAIN is sent only over TLS or to a local server (go-mail
		// refuses it otherwise); LOGIN covers servers without PLAIN.
		opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover), gomail.WithUsername(user), gomail.WithPassword(pw))
	}
	c, err := gomail.NewClient(host, opts...)
	if err != nil {
		return fmt.Errorf("mailer: %w", err)
	}
	em := gomail.NewMsg()
	if err := em.From(s.String(config.KeySMTPFrom)); err != nil {
		return fmt.Errorf("mailer: sender address: %w", err)
	}
	if err := em.To(msg.To...); err != nil {
		return fmt.Errorf("mailer: recipient address: %w", err)
	}
	em.Subject(msg.Subject)
	em.SetDate()
	em.SetMessageIDWithValue(messageID(s.String(config.KeySMTPFrom)))
	em.SetBodyString(gomail.TypeTextPlain, msg.Text)
	if err := c.DialAndSendWithContext(ctx, em); err != nil {
		return fmt.Errorf("mailer: %w", err)
	}
	return nil
}
