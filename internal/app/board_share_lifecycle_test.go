// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"fmt"
	"net/http"
	"testing"
)

// TestBoardVisibilityLifecycle checks that the board settings (PATCH and
// POST /boards) and the share page (PUT /boards/{id}/share) keep one view
// token lifecycle (S-07): publishing anywhere issues a token, saving a
// public board again keeps it, and leaving public anywhere revokes it, so
// that the old token no longer reads the channel on /api/v2.
func TestBoardVisibilityLifecycle(t *testing.T) {
	f := newMonitorsFixture(t)
	ch, board, writeKey := f.channel(f.owner)
	f.post(ch, writeKey, `{"d1":20}`) // default charts: the board shows the channel
	bPath := fmt.Sprintf("/api/t1/boards/%d", board)
	type shareState struct {
		Visibility string
		ViewToken  *string
	}
	share := func(path string) shareState {
		t.Helper()
		var s shareState
		f.owner.expect("GET", path+"/share", nil, nil, 200).json(t, &s)
		return s
	}
	read := func(key string) int {
		t.Helper()
		resp, err := http.Get(fmt.Sprintf("%s/api/v2/channels/%d/data?readKey=%s&n=1", f.srv.URL, ch, key))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	// Published from the board settings: the share page shows a token.
	f.owner.expect("PATCH", bPath, map[string]any{"visibility": "public"}, nil, 200)
	s := share(bPath)
	if s.Visibility != "public" || s.ViewToken == nil {
		t.Fatalf("published by PATCH: %+v", s)
	}
	first := *s.ViewToken
	if code := read(first); code != 200 {
		t.Fatalf("view-token read after PATCH public: %d", code)
	}
	// Saving the settings of a public board again keeps its token.
	f.owner.expect("PATCH", bPath, map[string]any{"name": "Renamed", "visibility": "public"}, nil, 200)
	if s := share(bPath); s.ViewToken == nil || *s.ViewToken != first {
		t.Fatalf("token changed by a plain save: %+v", s)
	}
	// Members only, from the settings: the token is revoked.
	f.owner.expect("PATCH", bPath, map[string]any{"visibility": "members"}, nil, 200)
	if s := share(bPath); s.Visibility != "members" || s.ViewToken != nil {
		t.Fatalf("unpublished by PATCH: %+v", s)
	}
	if code := read(first); code != 403 {
		t.Fatalf("revoked view-token read: %d", code)
	}
	// Published on the share page, made private in the settings.
	f.owner.expect("PUT", bPath+"/share", map[string]any{"visibility": "public"}, nil, 200).json(t, &s)
	if s.ViewToken == nil || *s.ViewToken == first {
		t.Fatalf("republished with the old token: %+v", s)
	}
	second := *s.ViewToken
	if code := read(second); code != 200 {
		t.Fatalf("view-token read after PUT public: %d", code)
	}
	f.owner.expect("PATCH", bPath, map[string]any{"visibility": "private"}, nil, 200)
	if s := share(bPath); s.ViewToken != nil {
		t.Fatalf("private by PATCH: %+v", s)
	}
	if code := read(second); code != 403 {
		t.Fatalf("view-token read after PATCH private: %d", code)
	}

	// A default board created again as public (POST /boards with the
	// channel after the old one was deleted) has its token at once.
	f.owner.expect("DELETE", bPath, nil, nil, 204)
	var again struct{ ID int64 }
	f.owner.expect("POST", "/api/t1/boards", map[string]any{"channel": ch, "visibility": "public"}, nil, 201).json(t, &again)
	if s := share(fmt.Sprintf("/api/t1/boards/%d", again.ID)); s.Visibility != "public" || s.ViewToken == nil {
		t.Fatalf("default board created public: %+v", s)
	}

	// A board created public has its token at once.
	var created struct{ ID int64 }
	f.owner.expect("POST", "/api/t1/boards", map[string]any{"name": "Lobby", "visibility": "public"}, nil, 201).json(t, &created)
	if s := share(fmt.Sprintf("/api/t1/boards/%d", created.ID)); s.Visibility != "public" || s.ViewToken == nil {
		t.Fatalf("created public: %+v", s)
	}
}
