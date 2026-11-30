// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package target selects a message builder for a stored notification target.
package target

import (
	"context"
	"fmt"
	"net/http"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/notify"
	"github.com/shunnag/tomoshibi/internal/notify/email"
	"github.com/shunnag/tomoshibi/internal/notify/line"
	"github.com/shunnag/tomoshibi/internal/notify/slack"
	"github.com/shunnag/tomoshibi/internal/notify/webhook"
)

// Params is the JSON object encrypted in NotifyTarget.ParamEnc. Param is the
// webhook URL, email recipient or LINE access token according to the service.
type Params struct {
	Param     string `json:"param"`
	Recipient string `json:"recipient,omitempty"`
	Secret    string `json:"secret,omitempty"`
}

// Message contains exactly one outgoing request on a successful Build.
type Message struct {
	HTTP  *http.Request
	Email *email.Message
}

// Build consumes decrypted parameters and the instance's configured sender.
func Build(ctx context.Context, t domain.NotifyTarget, p Params, e notify.Event, policy notify.URLPolicy, sender string) (Message, error) {
	if t.Service == domain.ServiceLINENotify {
		return Message{}, fmt.Errorf("%w: LINE Notify has been discontinued", notify.ErrInvalidTarget)
	}
	if len(p.Param) == 0 || len(p.Param) > 2048 {
		return Message{}, notify.ErrInvalidTarget
	}
	var req *http.Request
	var err error
	switch t.Service {
	case domain.ServiceSlack:
		req, err = slack.Build(ctx, e, p.Param, policy)
	case domain.ServiceWebhook:
		req, err = webhook.Build(ctx, e, webhook.Params{URL: p.Param, Preset: t.Preset, Secret: []byte(p.Secret)}, policy)
	case domain.ServiceLine:
		req, err = line.Build(ctx, e, p.Param, p.Recipient)
	case domain.ServiceEmail:
		m, err := email.Build(e, sender, p.Param)
		if err != nil {
			return Message{}, err
		}
		return Message{Email: &m}, nil
	default:
		return Message{}, notify.ErrInvalidTarget
	}
	return Message{HTTP: req}, err
}
