// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package monitor

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/notify"
)

var operators = map[string]string{"lt": "<", "gt": ">", "le": "≤", "ge": "≥", "eq": "=", "ne": "≠"}

func condition(r domain.DataRule, ja bool) string {
	switch r.Eval {
	case "in":
		return fmt.Sprintf("%g < x < %g", r.Val1, r.Val2)
	case "out":
		or := "or"
		if ja {
			or = "または"
		}
		return fmt.Sprintf("x < %g %s x > %g", r.Val1, or, r.Val2)
	default:
		return fmt.Sprintf("x %s %g", operators[r.Eval], r.Val1)
	}
}

func (e Engine) message(m domain.Monitor, ch domain.Channel, now time.Time, value float64) *notify.Event {
	ja := e.Locale == "ja" || strings.HasPrefix(e.Locale, "ja-")
	zone := e.Location
	if zone == nil {
		zone = time.UTC
	}
	at := now.In(zone)
	event := &notify.Event{Kind: string(m.Kind), Channel: ch.ID, Time: at}
	if e.PublicURL != "" && ch.DefaultBoard > 0 {
		event.BoardURL = strings.TrimRight(e.PublicURL, "/") + "/boards/" + strconv.FormatInt(ch.DefaultBoard, 10)
	}
	label := ch.Name
	if label == "" {
		label = "Channel"
		if ja {
			label = "チャネル"
		}
	}
	label = fmt.Sprintf("%s (#%d)", label, ch.ID)
	timestamp := at.Format(time.RFC3339)
	if m.Kind == domain.MonitorAlive {
		event.Title = "[Tomoshibi] Receive monitor"
		event.Message = fmt.Sprintf("%s has received no data for %d minutes. %s", label, m.AliveMinutes, timestamp)
		if ja {
			event.Title = "[Tomoshibi] 受信監視"
			event.Message = fmt.Sprintf("%s は %d 分間データを受信していません。%s", label, m.AliveMinutes, timestamp)
		}
		return event
	}
	r := m.Rule
	field := r.Field
	if name := ch.Fields[r.Field[1]-'1'].Name; name != "" {
		field = name + " (" + field + ")"
	}
	calc := map[string]string{"avg": "average", "min": "minimum", "max": "maximum", "sum": "sum"}[r.Calc]
	event.Title = "[Tomoshibi] Data monitor"
	if ja {
		calc = map[string]string{"avg": "平均", "min": "最小", "max": "最大", "sum": "合計"}[r.Calc]
		event.Title = "[Tomoshibi] データ監視"
		event.Message = fmt.Sprintf("%s の %s の%s値は %g です。条件 %s を満たしました。%s", label, field, calc, value, condition(r, ja), timestamp)
	} else {
		event.Message = fmt.Sprintf("%s: the %s of %s is %g, meeting the condition %s. %s", label, calc, field, value, condition(r, ja), timestamp)
	}
	return event
}
