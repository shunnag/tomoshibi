// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package httpx

import (
	"net/http"
	"sort"
	"strings"
)

// Router dispatches native-API requests by path pattern (net/http
// ServeMux syntax, e.g. "/channels/{ch}") and method. A known path with an
// unknown method gets 405 with Allow as a problem document; paths nobody
// registered go to the fallback.
type Router struct {
	prefix  string
	mux     *http.ServeMux
	methods map[string]map[string]http.Handler
}

// NewRouter returns a router for paths below prefix (e.g. "/api/t1").
func NewRouter(prefix string, fallback http.Handler) *Router {
	rt := &Router{prefix: prefix, mux: http.NewServeMux(), methods: map[string]map[string]http.Handler{}}
	rt.mux.Handle(prefix+"/", fallback)
	return rt
}

// Handle registers h for method and path (relative to the prefix).
func (rt *Router) Handle(method, path string, h http.HandlerFunc) {
	m, ok := rt.methods[path]
	if !ok {
		m = map[string]http.Handler{}
		rt.methods[path] = m
		rt.mux.Handle(rt.prefix+path, rt.dispatch(m))
	}
	if _, dup := m[method]; dup {
		panic("httpx: duplicate route " + method + " " + path)
	}
	m[method] = h
}

func (rt *Router) dispatch(m map[string]http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.Method
		if method == http.MethodHead {
			method = http.MethodGet
		}
		if h, ok := m[method]; ok {
			h.ServeHTTP(w, r)
			return
		}
		allow := make([]string, 0, len(m))
		for k := range m {
			allow = append(allow, k)
		}
		sort.Strings(allow)
		w.Header().Set("Allow", strings.Join(allow, ", "))
		WriteProblem(w, NewProblem(http.StatusMethodNotAllowed, CodeMethodNotAllowed, ""))
	})
}

// ServeHTTP implements http.Handler.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) { rt.mux.ServeHTTP(w, r) }
