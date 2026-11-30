// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package email

import (
	"mime"
	"net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/shunnag/tomoshibi/internal/notify"
)

// Message is ready for the SMTP adapter. Headers include the MIME-encoded
// subject and addresses. Body is UTF-8 text with mail line endings.
type Message struct {
	Header mail.Header
	Body   string
}

func Build(event notify.Event, from, to string) (Message, error) {
	for _, v := range []string{from, to, event.Title} {
		if strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return Message{}, notify.ErrInvalidTarget
		}
	}
	sender, err := mail.ParseAddress(from)
	if err != nil {
		return Message{}, notify.ErrInvalidTarget
	}
	recipient, err := mail.ParseAddress(to)
	if err != nil {
		return Message{}, notify.ErrInvalidTarget
	}
	header := mail.Header{
		"From": {sender.String()}, "To": {recipient.String()},
		"Subject":      {mime.QEncoding.Encode("UTF-8", event.Title)},
		"Date":         {event.Time.Format(time.RFC1123Z)},
		"Mime-Version": {"1.0"}, "Content-Type": {"text/plain; charset=UTF-8"},
		"Content-Transfer-Encoding": {"8bit"},
	}
	body := strings.ReplaceAll(event.Body(), "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	return Message{Header: header, Body: strings.ReplaceAll(body, "\n", "\r\n")}, nil
}
