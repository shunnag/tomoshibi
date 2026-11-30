// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/internal/auth"
)

// TestKioskSessionsBoundedPerLink: exchanging a kiosk-link token again and
// again does not grow the sessions without bound: past
// auth.MaxKioskSessionsPerLink live sessions of one link, the oldest ends.
func TestKioskSessionsBoundedPerLink(t *testing.T) {
	e := newAdminEnv(t)
	var ch struct{ DefaultBoard int64 }
	e.owner.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch)
	var link struct{ URL string }
	e.owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/kiosk-links", ch.DefaultBoard), nil, nil, 201).json(t, &link)
	exchange := "/api/t1/kiosk/" + link.URL[strings.LastIndex(link.URL, "/k/")+3:] + "/session"
	first := e.client()
	first.expect("POST", exchange, nil, nil, 200)
	var last *client
	for range 3 * auth.MaxKioskSessionsPerLink {
		last = e.client()
		last.expect("POST", exchange, nil, nil, 200)
	}
	last.expect("GET", "/api/t1/session", nil, nil, 200)
	first.expect("GET", "/api/t1/session", nil, nil, 401)
	list, err := e.a.Store.Sessions().ListByBoard(t.Context(), ch.DefaultBoard)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != auth.MaxKioskSessionsPerLink {
		t.Fatalf("%d live kiosk sessions of the link, want %d", len(list), auth.MaxKioskSessionsPerLink)
	}
}
