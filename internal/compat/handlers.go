// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"context"
	"net/http"

	"github.com/shunnag/tomoshibi/internal/core"
)

// Handlers serves the class-K routes over a core.Device.
type Handlers struct {
	Device core.Device
	// Config returns the current handler settings; called once per request.
	Config func() Config
}

// Serve dispatches one /api/v2 request (the entry point of the wire layer).
func (h *Handlers) Serve(ctx context.Context, r *Request) Response {
	route, ch := Match(r.Method, r.Path)
	if route == RouteOptions {
		return h.Options(ctx, r)
	}
	if r.BodyTooLarge && (route == RoutePostData || route == RoutePostDataArray ||
		route == RoutePostURLDataArray || route == RoutePutData) {
		// I7: the body size is checked first.
		return Text(http.StatusRequestEntityTooLarge)
	}
	switch route {
	case RoutePostData:
		return h.PostData(ctx, r, ch)
	case RoutePostDataArray:
		return h.PostDataArray(ctx, r, ch)
	case RoutePostURLDataArray:
		return h.PostURLDataArray(ctx, r, ch)
	case RoutePutData:
		return h.PutData(ctx, r, ch)
	case RouteGetData:
		return h.GetData(ctx, r, ch)
	case RouteDeleteData:
		return h.DeleteData(ctx, r, ch)
	case RouteGetChannel:
		return h.GetChannel(ctx, r, ch)
	case RouteListChannels:
		return h.ListChannels(ctx, r)
	}
	return Text(http.StatusNotFound)
}

// Options answers a CORS preflight (SPEC T10).
func (h *Handlers) Options(ctx context.Context, r *Request) Response { return Preflight() }

// PostData handles POST /channels/<ch>/data (SPEC 1.3; a body with a "data"
// array is processed as bulk, a form body by the 1.5 rules: I1, C-18).
func (h *Handlers) PostData(ctx context.Context, r *Request, ch int64) Response {
	return NotImplemented() // M1 W7
}

// PostDataArray handles POST /channels/<ch>/dataarray (SPEC 1.4).
func (h *Handlers) PostDataArray(ctx context.Context, r *Request, ch int64) Response {
	return NotImplemented() // M1 W7
}

// PostURLDataArray handles POST /channels/<ch>/urldataarray (SPEC 1.5).
func (h *Handlers) PostURLDataArray(ctx context.Context, r *Request, ch int64) Response {
	return NotImplemented() // M1 W7
}

// PutData handles PUT /channels/<ch>/data (SPEC 1.9).
func (h *Handlers) PutData(ctx context.Context, r *Request, ch int64) Response {
	return NotImplemented() // M1 W7
}

// GetData handles GET /channels/<ch>/data (SPEC 1.7).
func (h *Handlers) GetData(ctx context.Context, r *Request, ch int64) Response {
	return NotImplemented() // M1 W7
}

// DeleteData handles DELETE /channels/<ch>/data (SPEC 1.10).
func (h *Handlers) DeleteData(ctx context.Context, r *Request, ch int64) Response {
	return NotImplemented() // M1 W7
}

// GetChannel handles GET /channels/<ch> (SPEC 1.8 getprop).
func (h *Handlers) GetChannel(ctx context.Context, r *Request, ch int64) Response {
	return NotImplemented() // M1 W7
}

// ListChannels handles GET /channels/ with userKey (list) or with userKey
// and devKey (getchannel, optional level=1) (SPEC 1.8).
func (h *Handlers) ListChannels(ctx context.Context, r *Request) Response {
	return NotImplemented() // M1 W7
}
