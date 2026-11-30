// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package target

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/notify"
	"github.com/shunnag/tomoshibi/internal/notify/webhook"
)

func TestHTTPBuilders(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	event := notify.TestEvent(at, "ja")
	event.BoardURL = "https://example.invalid/boards/1"
	textJSON, _ := json.Marshal(event.Text())
	bodyJSON, _ := json.Marshal(event.Body())
	titleJSON, _ := json.Marshal(event.Title)
	generic, _ := json.Marshal(event)
	const hook = "https://hooks.example.invalid/hook"
	for _, tc := range []struct {
		service                       domain.NotifyService
		preset, param, endpoint, want string
	}{
		{domain.ServiceSlack, "", hook, hook, `{"text":` + string(textJSON) + `,"mrkdwn":false}`},
		{domain.ServiceWebhook, "generic", hook, hook, string(generic)},
		{domain.ServiceWebhook, "discord", hook, hook, `{"content":` + string(textJSON) + `,"allowed_mentions":{"parse":[]}}`},
		{domain.ServiceWebhook, "teams", hook, hook, `{"type":"message","attachments":[{"contentType":"application/vnd.microsoft.card.adaptive","content":{"type":"AdaptiveCard","version":"1.2","body":[{"type":"TextBlock","text":` + string(textJSON) + `,"wrap":true}]}}]}`},
		{domain.ServiceWebhook, "ntfy", "https://example.invalid/ntfy/alerts", "https://example.invalid/ntfy/", `{"topic":"alerts","title":` + string(titleJSON) + `,"message":` + string(bodyJSON) + `}`},
		{domain.ServiceLine, "", "test-token", "https://api.line.me/v2/bot/message/push", `{"to":"recipient","messages":[{"type":"text","text":` + string(textJSON) + `}]}`},
	} {
		t.Run(string(tc.service)+"/"+tc.preset, func(t *testing.T) {
			params := Params{Param: tc.param, Recipient: "recipient", Secret: "test signing key"}
			msg, err := Build(context.Background(), domain.NotifyTarget{Service: tc.service, Preset: tc.preset}, params, event, notify.URLPolicy{}, "")
			if err != nil || msg.HTTP == nil || msg.Email != nil {
				t.Fatalf("Build: %v", err)
			}
			req := msg.HTTP
			if req.Method != "POST" || req.URL.String() != tc.endpoint || req.Header.Get("Content-Type") != "application/json" {
				t.Fatalf("wrong request %s %s %v", req.Method, req.URL, req.Header)
			}
			b, err := io.ReadAll(req.Body)
			if err != nil {
				t.Fatal(err)
			}
			if normalized(t, b) != normalized(t, []byte(tc.want)) {
				t.Fatalf("payload %s, want %s", b, tc.want)
			}
			signature := req.Header.Get(webhook.SignatureHeader)
			if tc.preset == "generic" {
				mac := hmac.New(sha256.New, []byte(params.Secret))
				mac.Write(b)
				if signature != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
					t.Error("wrong signature")
				}
			} else if signature != "" {
				t.Error("unexpected signature")
			}
			if tc.service == domain.ServiceLine {
				if req.Header.Get("Authorization") != "Bearer test-token" || strings.Contains(string(b), params.Param) {
					t.Error("LINE token placement")
				}
			} else if req.Header.Get("Authorization") != "" {
				t.Error("unexpected credential")
			}
		})
	}
}

func normalized(t *testing.T, b []byte) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func TestEmailBuilder(t *testing.T) {
	event := notify.TestEvent(time.Unix(1, 0).UTC(), "ja")
	event.BoardURL = "https://example.invalid/boards/5"
	params := Params{Param: "Reader <reader@example.invalid>"}
	msg, err := Build(context.Background(), domain.NotifyTarget{Service: domain.ServiceEmail}, params, event, notify.URLPolicy{}, "sender@example.invalid")
	if err != nil || msg.Email == nil || msg.HTTP != nil {
		t.Fatalf("email: %v", err)
	}
	h := msg.Email.Header
	title, err := new(mime.WordDecoder).DecodeHeader(h.Get("Subject"))
	if err != nil || title != event.Title || msg.Email.Body != event.Message+"\r\n"+event.BoardURL ||
		!strings.Contains(h.Get("From"), "sender@example.invalid") || !strings.Contains(h.Get("To"), "reader@example.invalid") ||
		h.Get("Date") != event.Time.Format(time.RFC1123Z) || h.Get("Content-Type") != "text/plain; charset=UTF-8" {
		t.Errorf("wrong mail: %+v, %v", msg.Email, err)
	}
	event.Title = "subject\r\nBcc: other@example.invalid"
	if _, err = Build(context.Background(), domain.NotifyTarget{Service: domain.ServiceEmail}, params, event, notify.URLPolicy{}, "sender@example.invalid"); err == nil {
		t.Fatal("accepted injected subject")
	}
}

func TestInvalidTargets(t *testing.T) {
	for _, tc := range []struct {
		service                  domain.NotifyService
		preset, param, recipient string
	}{
		{domain.ServiceLINENotify, "", "old-token", ""}, {"unknown", "", "value", ""},
		{domain.ServiceWebhook, "other", "https://example.invalid/hook", ""},
		{domain.ServiceWebhook, "ntfy", "https://example.invalid/", ""}, {domain.ServiceWebhook, "ntfy", "https://example.invalid/bad%20topic", ""},
		{domain.ServiceSlack, "", "https://127.0.0.1/hook", ""}, {domain.ServiceWebhook, "generic", "https://user@example.invalid", ""},
		{domain.ServiceEmail, "", "bad address", ""}, {domain.ServiceEmail, "", "a@example.invalid\r\nBcc: b@example.invalid", ""},
		{domain.ServiceLine, "", "token", ""}, {domain.ServiceLine, "", "bad\r\nHeader", "recipient"},
	} {
		_, err := Build(context.Background(), domain.NotifyTarget{Service: tc.service, Preset: tc.preset}, Params{Param: tc.param, Recipient: tc.recipient}, notify.Event{}, notify.URLPolicy{}, "sender@example.invalid")
		if !errors.Is(err, notify.ErrInvalidTarget) {
			t.Errorf("%s/%s: %v", tc.service, tc.preset, err)
		}
		if tc.service == domain.ServiceLINENotify && !strings.Contains(err.Error(), "discontinued") {
			t.Error("missing legacy explanation")
		}
	}
}
