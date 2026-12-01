// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
)

// TestKioskSessionsBoundedPerLink: exchanging a kiosk-link token again and
// again does not grow the sessions without bound. At
// auth.MaxKioskSessionsPerLink live sessions of one link, a further
// exchange from another network waits (429) while every session is in
// use, and ends the session idle longest once it has gone unused for
// auth.KioskIdleAfter; a display that keeps reading its board is never
// ended. (A display of the same network: TestKioskDisplayReopensFullLink.)
func TestKioskSessionsBoundedPerLink(t *testing.T) {
	e := newAdminEnvWith(t, func(o *Options) { o.TrustedProxies = []string{"127.0.0.1"} })
	from := func(i int) map[string]string { return xff(fmt.Sprintf("2001:db8:%x::1", 0x400+i)) }
	var ch struct{ DefaultBoard int64 }
	e.owner.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch)
	var link struct{ URL string }
	e.owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/kiosk-links", ch.DefaultBoard), nil, nil, 201).json(t, &link)
	exchange := "/api/t1/kiosk/" + link.URL[strings.LastIndex(link.URL, "/k/")+3:] + "/session"
	first := e.client()
	first.expect("POST", exchange, nil, from(0), 200)
	var stalest *client
	for i := range auth.MaxKioskSessionsPerLink - 1 {
		c := e.client()
		c.expect("POST", exchange, nil, from(1+i), 200)
		if i == 0 {
			stalest = c
		}
	}
	// Every session is in use: the exchange waits until the one idle
	// longest has gone unused for KioskIdleAfter.
	e.clock.Advance(10 * time.Minute)
	r := e.client().expect("POST", exchange, nil, from(100), 429)
	if s, _ := strconv.Atoi(r.header.Get("Retry-After")); s < 240 || s > 300 {
		t.Fatalf("Retry-After %q, want about 5 minutes", r.header.Get("Retry-After"))
	}
	e.clock.Advance(6 * time.Minute)
	first.expect("GET", "/api/t1/session", nil, nil, 200) // the first display is in use
	last := e.client()
	last.expect("POST", exchange, nil, from(101), 200)
	last.expect("GET", "/api/t1/session", nil, nil, 200)
	first.expect("GET", "/api/t1/session", nil, nil, 200)
	stalest.expect("GET", "/api/t1/session", nil, nil, 401)
	list, err := e.a.Store.Sessions().ListByBoard(t.Context(), ch.DefaultBoard)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != auth.MaxKioskSessionsPerLink {
		t.Fatalf("%d live kiosk sessions of the link, want %d", len(list), auth.MaxKioskSessionsPerLink)
	}
}
