// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/shunnag/tomoshibi/internal/compat/encode"
	"github.com/shunnag/tomoshibi/internal/compat/qsform"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// Handlers serves the class-K routes over a core.Device.
type Handlers struct {
	Device core.Device
	// Config returns the current handler settings; called once per request.
	Config func() Config
	// Log receives internal failures (nil = slog.Default()).
	Log *slog.Logger
}

// Serve dispatches one /api/v2 request (the entry point of the wire layer).
//
// For the routes that change data (Detached) the request context's
// cancellation is dropped: a device that sends its request and half-closes
// the connection (net/http then cancels the context) must still have its
// data stored and answered. Reads keep the context: when the client is
// gone or the caller's deadline passes, the query stops and the answer is
// Abort. Every call is bounded by the body limit, the point limit and the
// row caps.
func (h *Handlers) Serve(ctx context.Context, r *Request) Response {
	route, ch := Match(r.Method, r.Path)
	if Detached(route) {
		ctx = context.WithoutCancel(ctx)
	}
	if route == RouteOptions {
		return h.Options(ctx, r)
	}
	if route == RouteNone {
		return h.fail(http.StatusNotFound)
	}
	if h.Device == nil {
		return h.fail(http.StatusNotImplemented)
	}
	if r.BodyTooLarge && (route == RoutePostData || route == RoutePostDataArray ||
		route == RoutePostURLDataArray || route == RoutePutData) {
		// I7: the body size is checked first.
		h.Device.NoteRejected(ctx, ch, "too_large", r.source())
		return h.fail(http.StatusRequestEntityTooLarge)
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
	return h.fail(http.StatusNotFound)
}

// Options answers a CORS preflight (SPEC T10).
func (h *Handlers) Options(ctx context.Context, r *Request) Response { return Preflight() }

// PostData handles POST /channels/<ch>/data (SPEC 1.3; a body with a "data"
// array is processed as bulk, a form body by the 1.5 rules: I1, C-18).
func (h *Handlers) PostData(ctx context.Context, r *Request, ch int64) Response {
	return h.ingest(ctx, r, ch, RoutePostData)
}

// PostDataArray handles POST /channels/<ch>/dataarray (SPEC 1.4).
func (h *Handlers) PostDataArray(ctx context.Context, r *Request, ch int64) Response {
	return h.ingest(ctx, r, ch, RoutePostDataArray)
}

// PostURLDataArray handles POST /channels/<ch>/urldataarray (SPEC 1.5).
func (h *Handlers) PostURLDataArray(ctx context.Context, r *Request, ch int64) Response {
	return h.ingest(ctx, r, ch, RoutePostURLDataArray)
}

// ingest checks the body (400, then 413 for too many points:
// ingest.max_points_per_request) and hands it to the device service, which
// builds the points only after the channel and the write key were accepted.
func (h *Handlers) ingest(ctx context.Context, r *Request, ch int64, route RouteID) Response {
	body, status := parseIngest(r.Body, route, h.config().MaxPoints)
	switch status {
	case http.StatusBadRequest:
		h.Device.NoteRejected(ctx, ch, "bad_json", r.source())
		return h.fail(http.StatusBadRequest)
	case http.StatusRequestEntityTooLarge:
		h.Device.NoteRejected(ctx, ch, "too_large", r.source())
		return h.fail(http.StatusRequestEntityTooLarge)
	}
	res, err := h.Device.Ingest(ctx, core.IngestRequest{Channel: ch, WriteKey: body.writeKey, Decode: body.points,
		Received: r.Received, Source: r.source()})
	if err != nil {
		return h.internal(ctx, "ingest", ch, err)
	}
	if res.Outcome != core.OK {
		return h.status(res.Outcome)
	}
	return OK()
}

// PutData handles PUT /channels/<ch>/data (SPEC 1.9).
func (h *Handlers) PutData(ctx context.Context, r *Request, ch int64) Response {
	body, ok := parsePut(r.Body)
	if !ok {
		h.Device.NoteRejected(ctx, ch, "bad_json", r.source())
		return h.fail(http.StatusBadRequest)
	}
	res, err := h.Device.Annotate(ctx, core.AnnotateRequest{Channel: ch, WriteKey: body.writeKey, Created: body.created,
		Cmnt: body.cmnt, Hide: body.hide, Received: r.Received, Source: r.source()})
	if err != nil {
		return h.internal(ctx, "annotate", ch, err)
	}
	if res.Outcome != core.OK {
		return h.status(res.Outcome)
	}
	return OK()
}

// GetData handles GET /channels/<ch>/data (SPEC 1.7). Rows are encoded
// as the database cursor delivers them; the body is complete before the
// response starts, so Content-Length stays exact (T4).
func (h *Handlers) GetData(ctx context.Context, r *Request, ch int64) Response {
	q := qsform.ParseQuery(r.RawQuery)
	body := append(make([]byte, 0, 4096), '[')
	rows := 0
	res, err := h.Device.Read(ctx, core.ReadRequest{
		Channel:  ch,
		Creds:    credentials(q),
		Date:     timeParam(q, "date"),
		Start:    timeParam(q, "start"),
		End:      timeParam(q, "end"),
		N:        param(q, "n"),
		Skip:     param(q, "skip"),
		Received: r.Received,
		Source:   r.source(),
		Each: func(p domain.Point) error {
			if rows > 0 {
				body = append(body, ',')
			}
			body = encode.AppendPoint(body, p)
			rows++
			return nil
		},
	})
	if err != nil {
		return h.internal(ctx, "read", ch, err)
	}
	if res.Outcome != core.OK {
		return h.status(res.Outcome)
	}
	for _, p := range res.Points { // a Device that ignores Each
		if rows > 0 {
			body = append(body, ',')
		}
		body = encode.AppendPoint(body, p)
		rows++
	}
	return JSON(append(body, ']'), h.config().TrailingNewline)
}

// DeleteData handles DELETE /channels/<ch>/data (SPEC 1.10).
func (h *Handlers) DeleteData(ctx context.Context, r *Request, ch int64) Response {
	q := qsform.ParseQuery(r.RawQuery)
	res, err := h.Device.DeleteData(ctx, core.DeleteRequest{Channel: ch, UserKey: param(q, "userKey"), Received: r.Received, Source: r.source()})
	if err != nil {
		return h.internal(ctx, "delete", ch, err)
	}
	if res.Outcome != core.OK {
		return h.status(res.Outcome)
	}
	return OK()
}

// GetChannel handles GET /channels/<ch> (SPEC 1.8 getprop).
func (h *Handlers) GetChannel(ctx context.Context, r *Request, ch int64) Response {
	q := qsform.ParseQuery(r.RawQuery)
	res, err := h.Device.ChannelProps(ctx, core.PropsRequest{Channel: ch, Creds: credentials(q), Received: r.Received, Source: r.source()})
	if err != nil {
		return h.internal(ctx, "getprop", ch, err)
	}
	if res.Outcome != core.OK {
		return h.status(res.Outcome)
	}
	return JSON(encode.AppendChannel(nil, res.View, res.Owner), h.config().TrailingNewline)
}

// ListChannels handles GET /channels/ with userKey (list) or with userKey
// and devKey (getchannel, optional level=1) (SPEC 1.8).
func (h *Handlers) ListChannels(ctx context.Context, r *Request) Response {
	q := qsform.ParseQuery(r.RawQuery)
	userKey := param(q, "userKey")
	if devKey := param(q, "devKey"); devKey.Present {
		res, err := h.Device.LookupDevice(ctx, core.LookupRequest{UserKey: userKey, DevKey: devKey, Received: r.Received, Source: r.source()})
		if err != nil {
			return h.internal(ctx, "getchannel", 0, err)
		}
		if res.Outcome != core.OK {
			return h.status(res.Outcome)
		}
		if level, ok := q.Get("level"); ok && level.Value == "1" {
			return JSON(encode.AppendLevel1(nil, res.View.Channel.WriteKey, res.View.Channel.ID), h.config().TrailingNewline)
		}
		return JSON(encode.AppendChannel(nil, res.View, true), h.config().TrailingNewline)
	}
	res, err := h.Device.ListChannels(ctx, core.ListRequest{UserKey: userKey, Received: r.Received, Source: r.source()})
	if err != nil {
		return h.internal(ctx, "list", 0, err)
	}
	if res.Outcome != core.OK {
		return h.status(res.Outcome)
	}
	return JSON(encode.AppendChannels(nil, res.Channels), h.config().TrailingNewline)
}

func (h *Handlers) config() Config {
	if h.Config == nil {
		return Config{TrailingNewline: true, DailyCapStatus: http.StatusTooManyRequests}
	}
	return h.Config()
}

// status maps a non-OK outcome to its fixed response (SPEC 1.11).
func (h *Handlers) status(o core.Outcome) Response {
	cfg := h.config()
	switch o {
	case core.NotFound:
		return Error(http.StatusNotFound, cfg.TrailingNewline)
	case core.Forbidden, core.TooFast:
		return Error(http.StatusForbidden, cfg.TrailingNewline)
	case core.DailyCap:
		if cfg.DailyCapStatus == http.StatusRequestEntityTooLarge {
			return Error(http.StatusRequestEntityTooLarge, cfg.TrailingNewline)
		}
		return Error(http.StatusTooManyRequests, cfg.TrailingNewline)
	case core.InsufficientStorage:
		return Error(http.StatusInsufficientStorage, cfg.TrailingNewline)
	}
	return Error(http.StatusInternalServerError, cfg.TrailingNewline)
}

// fail is the error response of status with the configured trailing
// newline (SPEC T8 as amended by A1).
func (h *Handlers) fail(status int) Response {
	return Error(status, h.config().TrailingNewline)
}

// internal answers an internal failure with 500 and logs it; a read whose
// context ended (client gone, deadline passed) is aborted instead, without
// a log line.
func (h *Handlers) internal(ctx context.Context, op string, ch int64, err error) Response {
	if ctx.Err() != nil {
		return Response{Abort: true}
	}
	log := h.Log
	if log == nil {
		log = slog.Default()
	}
	log.Error("/api/v2 request failed", "op", op, "ch", ch, "err", err)
	return h.fail(http.StatusInternalServerError)
}

// param returns a query parameter as it arrived: raw, and percent-decoded
// without reading "+" as a space (SPEC T12).
func param(q qsform.Query, name string) core.Param {
	p, ok := q.Get(name)
	if !ok {
		return core.Param{}
	}
	return core.Param{Present: true, Raw: p.Raw, Value: p.Value}
}

// timeParam returns start, end or date: "+" is read as a space (SPEC T12).
func timeParam(q qsform.Query, name string) core.Param {
	p, ok := q.Get(name)
	if !ok {
		return core.Param{}
	}
	return core.Param{Present: true, Raw: p.Raw, Value: qsform.DecodeTime(p.Raw)}
}

func credentials(q qsform.Query) core.Credentials {
	return core.Credentials{ReadKey: param(q, "readKey"), UserKey: param(q, "userKey")}
}
