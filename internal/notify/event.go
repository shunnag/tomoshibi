// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notify

import (
	"strings"
	"time"
)

// Event is the localized, non-secret payload saved in the outbox.
type Event struct {
	Kind     string    `json:"kind"`
	Channel  int64     `json:"channel,omitempty"`
	Time     time.Time `json:"time"`
	Title    string    `json:"title"`
	Message  string    `json:"message"`
	BoardURL string    `json:"boardUrl,omitempty"`
}

func (e Event) Body() string {
	if e.BoardURL == "" {
		return e.Message
	}
	return e.Message + "\n" + e.BoardURL
}

// Text renders an event for transports with one text field.
func (e Event) Text() string {
	return strings.TrimSpace(e.Title + "\n" + e.Body())
}

// TestEvent builds the fixed message used by a target's test action.
func TestEvent(at time.Time, locale string) Event {
	e := Event{Kind: "test", Time: at, Title: "[Tomoshibi] Test notification", Message: "Your notification target is working."}
	if locale == "ja" || strings.HasPrefix(locale, "ja-") {
		e.Title, e.Message = "[Tomoshibi] テスト通知", "通知先のテストメッセージです。"
	}
	return e
}
