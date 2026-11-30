// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package channels

import (
	"context"
	"net/http"
	"strconv"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// PointService is the part of the point service the point endpoints use.
type PointService interface {
	Series(ctx context.Context, a domain.Actor, q core.SeriesQuery) (core.Series, error)
	Annotate(ctx context.Context, a domain.Actor, ch, created, seq int64, cmnt *string, hide *bool) (domain.Point, error)
}

// PointHandlers serves GET /channels/{ch}/series (rows or aggregated
// buckets, SPEC 4.7) and PATCH /channels/{ch}/points/{ts}/{seq} (comment
// and hide flag of one row, edited from the list chart). Both need a full
// session of the channel's owner or an administrator; other accounts get
// 404 like for every channel they cannot see.
type PointHandlers struct {
	Points PointService
}

// Register adds the routes to r.
func (h *PointHandlers) Register(r *httpx.Router) {
	r.Handle("GET", "/channels/{ch}/series", h.series)
	r.Handle("PATCH", "/channels/{ch}/points/{ts}/{seq}", h.patch)
}

func (h *PointHandlers) series(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q, err := httpx.ParseSeriesQuery(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q.Channel = id
	s, err := h.Points.Series(r.Context(), p.Actor, q)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// Chart extras belong to board tiles; the owner reads them from the
	// channel itself.
	s.Thresholds, s.Location, s.Photo = nil, nil, ""
	httpx.WriteJSON(w, http.StatusOK, httpx.SeriesOf(s))
}

// pointPatch is components/schemas/PointPatch.
type pointPatch struct {
	Comment *string `json:"comment"`
	Hidden  *bool   `json:"hidden"`
}

// rowAddress reads {ts} and {seq}; a malformed address names no row.
func rowAddress(r *http.Request) (created, seq int64, err error) {
	created, err1 := strconv.ParseInt(r.PathValue("ts"), 10, 64)
	seq, err2 := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err1 != nil || err2 != nil || seq < 1 {
		return 0, 0, core.ErrNotFound
	}
	return created, seq, nil
}

func (h *PointHandlers) patch(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	created, seq, err := rowAddress(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var body pointPatch
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pt, err := h.Points.Annotate(r.Context(), p.Actor, id, created, seq, body.Comment, body.Hidden)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.PointOf(pt))
}
