// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"strconv"
	"strings"
)

// RouteID names a class-K route.
type RouteID int

// Routes of DESIGN 8.1.
const (
	RouteNone             RouteID = iota
	RoutePostData                 // POST /api/v2/channels/<ch>/data
	RoutePostDataArray            // POST /api/v2/channels/<ch>/dataarray
	RoutePostURLDataArray         // POST /api/v2/channels/<ch>/urldataarray
	RoutePutData                  // PUT /api/v2/channels/<ch>/data
	RouteGetData                  // GET /api/v2/channels/<ch>/data
	RouteDeleteData               // DELETE /api/v2/channels/<ch>/data
	RouteGetChannel               // GET /api/v2/channels/<ch>
	RouteListChannels             // GET /api/v2/channels/ (list or getchannel)
	RouteOptions                  // OPTIONS on any /api/v2 path
)

// Route is one row of the route table.
type Route struct {
	ID      RouteID
	Method  string
	Pattern string // documentation form; every path also matches with one trailing slash (T11)
	Spec    string
}

// Routes is the class-K route table (DESIGN 8.1). Anything else under
// /api/v2 is 404 (T16).
var Routes = []Route{
	{RoutePostData, "POST", "/api/v2/channels/{ch}/data", "SPEC 1.3"},
	{RoutePostDataArray, "POST", "/api/v2/channels/{ch}/dataarray", "SPEC 1.4"},
	{RoutePostURLDataArray, "POST", "/api/v2/channels/{ch}/urldataarray", "SPEC 1.5"},
	{RoutePutData, "PUT", "/api/v2/channels/{ch}/data", "SPEC 1.9"},
	{RouteGetData, "GET", "/api/v2/channels/{ch}/data", "SPEC 1.7"},
	{RouteDeleteData, "DELETE", "/api/v2/channels/{ch}/data", "SPEC 1.10"},
	{RouteGetChannel, "GET", "/api/v2/channels/{ch}", "SPEC 1.8"},
	{RouteListChannels, "GET", "/api/v2/channels", "SPEC 1.8"},
	{RouteOptions, "OPTIONS", "/api/v2/...", "SPEC T10"},
}

// IsAPIPath reports whether a request target path belongs to /api/v2 (and
// is therefore answered by this package, never redirected: T1).
func IsAPIPath(path string) bool {
	return path == "/api/v2" || strings.HasPrefix(path, "/api/v2/")
}

// Match resolves method and path (case-sensitive, one optional trailing
// slash) to a route and, for channel routes, the channel id. A non-numeric
// channel id, a leading zero-free decimal of 2^31 or more, or any other
// path does not match (404).
func Match(method, path string) (RouteID, int64) {
	if !IsAPIPath(path) {
		return RouteNone, 0
	}
	if method == "OPTIONS" {
		return RouteOptions, 0
	}
	p := strings.TrimSuffix(path, "/")
	if p == "/api/v2/channels" {
		if method == "GET" {
			return RouteListChannels, 0
		}
		return RouteNone, 0
	}
	rest, ok := strings.CutPrefix(p, "/api/v2/channels/")
	if !ok {
		return RouteNone, 0
	}
	idText, tail, _ := strings.Cut(rest, "/")
	ch, ok := parseChannelID(idText)
	if !ok {
		return RouteNone, 0
	}
	switch tail {
	case "":
		if method == "GET" {
			return RouteGetChannel, ch
		}
	case "data":
		switch method {
		case "POST":
			return RoutePostData, ch
		case "PUT":
			return RoutePutData, ch
		case "GET":
			return RouteGetData, ch
		case "DELETE":
			return RouteDeleteData, ch
		}
	case "dataarray":
		if method == "POST" {
			return RoutePostDataArray, ch
		}
	case "urldataarray":
		if method == "POST" {
			return RoutePostURLDataArray, ch
		}
	}
	return RouteNone, 0
}

// TakesBody reports whether a route reads the request body (the ingest
// routes and PUT); the wire layer reads no body for any other request.
func TakesBody(id RouteID) bool {
	switch id {
	case RoutePostData, RoutePostDataArray, RoutePostURLDataArray, RoutePutData:
		return true
	}
	return false
}

// Detached reports whether a route runs to its end even when the client
// goes away: the routes that change data (a device that sends and then
// half-closes must still have its request carried out, SPEC T15). Reads
// stop when the client is gone.
func Detached(id RouteID) bool {
	return TakesBody(id) || id == RouteDeleteData
}

// parseChannelID accepts a decimal integer in 1..2^31-1 (SPEC 1.2).
func parseChannelID(s string) (int64, bool) {
	if s == "" || len(s) > 10 || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n >= 1<<31 {
		return 0, false
	}
	return n, true
}
