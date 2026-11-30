// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package legacyurl

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// Deps are what the redirects need to know about the viewer.
type Deps struct {
	// Actor returns the caller of a request (anonymous when none).
	Actor func(*http.Request) domain.Actor
	// Channel returns a channel by id (any error: unknown).
	Channel func(ctx context.Context, id int64) (domain.Channel, error)
	// Board returns a board the actor may read and an error otherwise
	// (core.BoardService.Get applies the visibility rules).
	Board func(ctx context.Context, a domain.Actor, id int64) (domain.Board, error)
}

// PrivatePath is the SPA page that says a board or channel is private or
// does not exist.
const PrivatePath = "/private"

// Register adds every legacy path of DESIGN 10.4 to mux (GET and HEAD).
func Register(mux *http.ServeMux, d Deps) {
	fixed := map[string]string{
		"/bd/openBoard.html":      "/gallery",
		"/ch/publicChannels.html": "/gallery",
		"/bd/boards.html":         "/boards",
		"/ch/channels.html":       "/channels",
		"/ch/devKey.html":         "/device-keys",
		"/ch/alive.html":          "/monitors/alive",
		"/ch/dmon.html":           "/monitors/data",
		"/ntf/notify.html":        "/notify",
		"/usr/signup.html":        "/signup",
		"/usr/mailsent.html":      "/signup/sent",
		"/usr/forget.html":        "/password/forgot",
		"/usr/reset.html":         "/password/reset",
		"/usr/activate.html":      "/activate",
		"/usr/update.html":        "/profile",
		"/usr/msgs.html":          "/profile",
		"/usr/logout.html":        "/logout",
	}
	for from, to := range fixed {
		mux.HandleFunc("GET "+from, func(w http.ResponseWriter, r *http.Request) {
			redirect(w, r, to, r.URL.Query())
		})
	}
	mux.HandleFunc("GET /bd/board.html", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, ok := positive(q.Get("id"))
		if !ok {
			redirect(w, r, "/", nil)
			return
		}
		q.Del("id")
		redirect(w, r, "/boards/"+id, q)
	})
	for _, page := range []string{"chart", "map", "location", "photo", "number"} {
		mux.HandleFunc("GET /bd/"+page+".html", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			bd, ok1 := positive(q.Get("bd"))
			chart, ok2 := positive(q.Get("chart"))
			if !ok1 || !ok2 {
				redirect(w, r, PrivatePath, nil)
				return
			}
			q.Del("bd")
			q.Del("chart")
			// The tile page applies the board's visibility itself
			// (public board, owner or kiosk session).
			redirect(w, r, "/boards/"+bd+"/tiles/"+chart, q)
		})
	}
	settings := map[string]string{"/bd/bdSetting.html": "/boards/", "/ch/chSetting.html": "/channels/"}
	for from, prefix := range settings {
		mux.HandleFunc("GET "+from, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			id, ok := positive(q.Get("id"))
			if !ok {
				redirect(w, r, prefix[:len(prefix)-1], nil)
				return
			}
			q.Del("id")
			redirect(w, r, prefix+id+"/settings", q)
		})
	}
	mux.HandleFunc("GET /ch/channel.html", d.channel)
	mux.HandleFunc("GET /usr/login.html", login)
}

// login sends /usr/login.html to the login page. Only a board id
// (boardId= or board=, SPEC 4.1) is carried over as the page to return
// to; every other parameter, e-mail addresses and passwords of the old
// kiosk form (S-03, deferred) included, is dropped and never logged.
func login(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, ok := positive(q.Get("boardId"))
	if !ok {
		id, ok = positive(q.Get("board"))
	}
	if !ok {
		redirect(w, r, "/login", nil)
		return
	}
	redirect(w, r, "/login", url.Values{"next": {"/boards/" + id}})
}

// channel sends the channel page of before 2020 (SPEC 4.12) to the
// channel's default board when the viewer may read it; an anonymous
// viewer is asked to log in first, anyone else gets the "private" page.
func (d Deps) channel(w http.ResponseWriter, r *http.Request) {
	a := d.Actor(r)
	id, ok := positive(r.URL.Query().Get("id"))
	if ok {
		n, _ := strconv.ParseInt(id, 10, 64)
		c, err := d.Channel(r.Context(), n)
		if err == nil && c.DefaultBoard != 0 {
			if b, err := d.Board(r.Context(), a, c.DefaultBoard); err == nil {
				redirect(w, r, "/boards/"+strconv.FormatInt(b.ID, 10), nil)
				return
			}
		}
	}
	if a.UserID == 0 && a.Session != domain.SessionKioskLink {
		redirect(w, r, "/login", url.Values{"next": {r.URL.Path + "?" + r.URL.RawQuery}})
		return
	}
	redirect(w, r, PrivatePath, nil)
}

// positive returns s when it is a decimal id of at least 1.
func positive(s string) (string, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 1 {
		return "", false
	}
	return strconv.FormatInt(n, 10), true
}

// redirect answers a same-origin 302 to path with the query q.
func redirect(w http.ResponseWriter, r *http.Request, path string, q url.Values) {
	target := path
	if s := q.Encode(); s != "" {
		target += "?" + s
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Location", target)
	w.WriteHeader(http.StatusFound)
}
