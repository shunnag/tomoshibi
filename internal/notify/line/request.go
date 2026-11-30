// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package line

import (
	"context"
	"net/http"
	"strings"
	"unicode"

	"github.com/shunnag/tomoshibi/internal/notify"
)

const pushURL = "https://api.line.me/v2/bot/message/push"

// Build prepares a Messaging API push to a single recipient. Credentials
// belong only in the Authorization header of the fixed LINE endpoint.
func Build(ctx context.Context, event notify.Event, token, recipient string) (*http.Request, error) {
	if token == "" || len(token) > 2048 || strings.TrimSpace(recipient) == "" || strings.IndexFunc(recipient, unicode.IsControl) >= 0 {
		return nil, notify.ErrInvalidTarget
	}
	for _, c := range token {
		if c < '!' || c > '~' {
			return nil, notify.ErrInvalidTarget
		}
	}
	body := map[string]any{"to": recipient, "messages": []map[string]string{{"type": "text", "text": event.Text()}}}
	req, err := notify.JSONRequest(ctx, notify.URLPolicy{}, pushURL, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return req, nil
}
