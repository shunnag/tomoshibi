// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"

	"github.com/shunnag/tomoshibi/internal/notify"
)

// Params holds the decrypted webhook configuration. For ntfy, URL is the
// topic URL. Secret optionally signs the exact generic JSON request body.
type Params struct {
	URL, Preset string
	Secret      []byte
}

const SignatureHeader = "X-Tomoshibi-Signature"

var topicName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func Build(ctx context.Context, event notify.Event, params Params, policy notify.URLPolicy) (*http.Request, error) {
	endpoint := params.URL
	var payload any
	switch params.Preset {
	case "", "generic":
		payload = event
	case "discord":
		payload = map[string]any{"content": event.Text(), "allowed_mentions": map[string]any{"parse": []string{}}}
	case "teams":
		card := map[string]any{"type": "AdaptiveCard", "version": "1.2", "body": []map[string]any{
			{"type": "TextBlock", "text": event.Text(), "wrap": true},
		}}
		payload = map[string]any{"type": "message", "attachments": []map[string]any{
			{"contentType": "application/vnd.microsoft.card.adaptive", "content": card},
		}}
	case "ntfy":
		u, err := policy.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		// ntfy accepts JSON at the server root with the topic in the body.
		dir, topic := path.Split(strings.TrimSuffix(u.Path, "/"))
		if !topicName.MatchString(topic) {
			return nil, notify.ErrInvalidTarget
		}
		u.Path, u.RawPath = dir, ""
		endpoint = u.String()
		payload = map[string]string{"topic": topic, "title": event.Title, "message": event.Body()}
	default:
		return nil, notify.ErrInvalidTarget
	}
	req, err := notify.JSONRequest(ctx, policy, endpoint, payload)
	if err != nil {
		return nil, err
	}
	if len(params.Secret) != 0 && (params.Preset == "" || params.Preset == "generic") {
		body, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		mac := hmac.New(sha256.New, params.Secret)
		_, err = io.Copy(mac, body)
		_ = body.Close()
		if err != nil {
			return nil, err
		}
		req.Header.Set(SignatureHeader, "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	return req, nil
}
