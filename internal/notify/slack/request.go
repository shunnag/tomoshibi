// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package slack

import (
	"context"
	"net/http"

	"github.com/shunnag/tomoshibi/internal/notify"
)

// Build prepares a Slack-compatible incoming webhook.
func Build(ctx context.Context, event notify.Event, endpoint string, policy notify.URLPolicy) (*http.Request, error) {
	return notify.JSONRequest(ctx, policy, endpoint, map[string]any{"text": event.Text(), "mrkdwn": false})
}
