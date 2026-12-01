// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package legacyurl

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/internal/domain"
)

func TestRedirects(t *testing.T) {
	owner := domain.Actor{UserID: 7, Role: domain.RoleMember, Session: domain.SessionFull}
	other := domain.Actor{UserID: 8, Role: domain.RoleMember, Session: domain.SessionFull}
	boards := map[int64]domain.Board{
		50: {ID: 50, UserID: 7, Visibility: domain.VisibilityPrivate},
		60: {ID: 60, UserID: 7, Visibility: domain.VisibilityPublic},
	}
	d := Deps{
		Actor: func(r *http.Request) domain.Actor {
			switch r.Header.Get("X-Test-User") {
			case "owner":
				return owner
			case "other":
				return other
			}
			return domain.Actor{}
		},
		Channel: func(_ context.Context, id int64) (domain.Channel, error) {
			switch id {
			case 5:
				return domain.Channel{ID: 5, UserID: 7, DefaultBoard: 50}, nil
			case 6:
				return domain.Channel{ID: 6, UserID: 7, DefaultBoard: 60}, nil
			}
			return domain.Channel{}, errors.New("not found")
		},
		Board: func(_ context.Context, a domain.Actor, id int64) (domain.Board, error) {
			b, ok := boards[id]
			if !ok || b.Visibility != domain.VisibilityPublic && a.UserID != b.UserID {
				return domain.Board{}, errors.New("not found")
			}
			return b, nil
		},
	}
	mux := http.NewServeMux()
	Register(mux, d)
	for _, tc := range []struct {
		target, user, want string
	}{
		{"/bd/board.html?id=12", "", "/boards/12"},
		{"/bd/board.html?id=12&lang=ja", "", "/boards/12?lang=ja"},
		{"/bd/board.html?id=x", "", "/"},
		{"/bd/chart.html?bd=12&chart=34&n=50&skip=10", "", "/boards/12/tiles/34?n=50&skip=10"},
		{"/bd/number.html?bd=12&chart=34&date=2026-11-30", "", "/boards/12/tiles/34?date=2026-11-30"},
		{"/bd/map.html?bd=12", "", "/private"},
		{"/bd/openBoard.html", "", "/gallery"},
		{"/ch/publicChannels.html", "", "/gallery"},
		{"/bd/boards.html", "owner", "/boards"},
		{"/bd/bdSetting.html?id=9", "owner", "/boards/9/settings"},
		{"/ch/chSetting.html?id=9", "owner", "/channels/9/settings"},
		{"/ch/chSetting.html", "owner", "/channels"},
		{"/ch/devKey.html", "owner", "/device-keys"},
		{"/ch/alive.html", "owner", "/monitors/alive"},
		{"/ch/dmon.html", "owner", "/monitors/data"},
		{"/ntf/notify.html", "owner", "/notify"},
		{"/usr/reset.html?t=abc", "", "/password/reset?t=abc"},
		{"/usr/activate.html?t=abc", "", "/activate?t=abc"},
		{"/usr/logout.html", "owner", "/logout"},
		{"/ch/channel.html?id=5", "owner", "/boards/50"},
		{"/ch/channel.html?id=5&private=true", "other", "/private"},
		{"/ch/channel.html?id=5", "", "/login?next=%2Fch%2Fchannel.html%3Fid%3D5"},
		{"/ch/channel.html?id=6", "", "/boards/60"},
		{"/ch/channel.html?id=999", "other", "/private"},
		{"/usr/login.html", "", "/login"},
		{"/usr/login.html?boardId=12", "", "/login?next=%2Fboards%2F12"},
		{"/usr/login.html?board=13", "", "/login?next=%2Fboards%2F13"},
		{"/usr/login.html?email=a%40example.invalid&password=hunter2&boardId=12", "", "/login?next=%2Fboards%2F12"},
	} {
		req := httptest.NewRequest("GET", tc.target, nil)
		if tc.user != "" {
			req.Header.Set("X-Test-User", tc.user)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != tc.want {
			t.Errorf("%s (%s) = %d %q, want %q", tc.target, tc.user, rec.Code, rec.Header().Get("Location"), tc.want)
		}
		if strings.Contains(rec.Header().Get("Location"), "hunter2") || strings.Contains(rec.Header().Get("Location"), "example.invalid") {
			t.Errorf("%s: credentials carried over", tc.target)
		}
	}
	// HEAD works too; other methods are not redirected.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("HEAD", "/bd/board.html?id=3", nil))
	if rec.Code != http.StatusFound {
		t.Errorf("HEAD = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/bd/board.html?id=3", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d", rec.Code)
	}
}
