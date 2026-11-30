// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// dist holds the copied bundle; the directory always contains .gitkeep so
// that the pattern matches even without a bundle.
//
//go:embed all:dist
var dist embed.FS

//go:embed stub.html
var stub []byte

// HasBundle reports whether a built SPA bundle is embedded.
func HasBundle() bool {
	_, err := fs.Stat(dist, "dist/index.html")
	return err == nil
}

// Handler serves the embedded SPA (or the stub page).
func Handler() http.Handler {
	sub, _ := fs.Sub(dist, "dist")
	return handler{files: sub, bundle: HasBundle()}
}

type handler struct {
	files  fs.FS
	bundle bool
}

var started = time.Now()

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	setSecurityHeaders(w.Header())
	if !h.bundle {
		h.serveBytes(w, r, "index.html", stub, false)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if data, err := fs.ReadFile(h.files, name); err == nil && name != ".gitkeep" {
		h.serveBytes(w, r, name, data, strings.HasPrefix(name, "assets/"))
		return
	}
	if path.Ext(name) != "" {
		http.NotFound(w, r)
		return
	}
	// Client-side route: the SPA decides.
	data, err := fs.ReadFile(h.files, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h.serveBytes(w, r, "index.html", data, false)
}

func (h handler) serveBytes(w http.ResponseWriter, r *http.Request, name string, data []byte, immutable bool) {
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if immutable {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, started, bytes.NewReader(data))
}

// setSecurityHeaders applies the browser hardening of DESIGN 11.4 (the map
// tile host is added to img-src once map tiles exist, M3).
func setSecurityHeaders(h http.Header) {
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https:; style-src 'self'; frame-ancestors 'self'; base-uri 'self'; form-action 'self'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
}
