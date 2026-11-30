// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package boards

import (
	"context"
	"fmt"
	"net/http"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// Manager is the part of the board service that board and chart
// management needs (M3).
type Manager interface {
	ListViews(ctx context.Context, a domain.Actor, scope string) ([]core.BoardView, error)
	Create(ctx context.Context, a domain.Actor, in core.BoardInput) (domain.Board, bool, error)
	Update(ctx context.Context, a domain.Actor, id int64, in core.BoardInput) (domain.Board, error)
	Delete(ctx context.Context, a domain.Actor, id int64) error
	Layout(ctx context.Context, a domain.Actor, id int64, chartHeight *int, tiles []core.TileLayout) error
	ChartView(ctx context.Context, a domain.Actor, id int64) (core.ChartView, error)
	CreateChart(ctx context.Context, a domain.Actor, board int64, in core.ChartInput) (domain.Chart, error)
	UpdateChart(ctx context.Context, a domain.Actor, id int64, in core.ChartInput) (domain.Chart, error)
	DeleteChart(ctx context.Context, a domain.Actor, id int64) error
}

// registerManage adds the board and chart management routes: GET/POST
// /boards, PATCH/DELETE /boards/{id}, PATCH /boards/{id}/layout,
// POST /boards/{id}/charts and GET/PATCH/DELETE /charts/{id}. Changes need
// a full session; GET /charts/{id} follows the board's visibility.
func (h *Handlers) registerManage(r *httpx.Router) {
	r.Handle("GET", "/boards", h.list)
	r.Handle("POST", "/boards", h.create)
	r.Handle("PATCH", "/boards/{id}", h.patch)
	r.Handle("DELETE", "/boards/{id}", h.remove)
	r.Handle("PATCH", "/boards/{id}/layout", h.layout)
	r.Handle("POST", "/boards/{id}/charts", h.createChart)
	r.Handle("GET", "/charts/{id}", h.chart)
	r.Handle("PATCH", "/charts/{id}", h.patchChart)
	r.Handle("DELETE", "/charts/{id}", h.removeChart)
}

// boardOf is the Board object of a board view.
func boardOf(v core.BoardView) boardJSON {
	b := v.Board
	out := boardJSON{ID: b.ID, Owner: b.UserID, OwnerName: v.OwnerName, Name: b.Name, Description: b.Desc,
		Visibility: string(b.Visibility), Background: b.BgImage, ChartHeight: b.ChartHeight, Charts: v.Charts,
		Score: b.Score, Created: httpx.Time(b.Created), Modified: httpx.Time(b.Modified), Editable: v.Editable}
	if b.Channel != 0 {
		ch := b.Channel
		out.Channel = &ch
	}
	if v.Editable {
		ft := b.FirstTime // owner responses only (SPEC 2.6)
		out.FirstTime = &ft
	}
	return out
}

// boardInput is components/schemas/BoardInput.
type boardInput struct {
	Channel     *int64  `json:"channel"`
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Visibility  *string `json:"visibility"`
	Background  *string `json:"background"`
	ChartHeight *int    `json:"chartHeight"`
}

func (in boardInput) toCore() (core.BoardInput, error) {
	out := core.BoardInput{Name: in.Name, Desc: in.Description, BgImage: in.Background, ChartHeight: in.ChartHeight}
	if in.Channel != nil {
		if *in.Channel < 1 {
			return out, domain.Invalid("channel", "invalid", "a channel id")
		}
		out.Channel = *in.Channel
	}
	if in.Visibility != nil {
		v := domain.Visibility(*in.Visibility)
		out.Visibility = &v
	}
	return out, nil
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	views, err := h.Boards.ListViews(r.Context(), p.Actor, r.URL.Query().Get("scope"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]boardJSON, 0, len(views))
	for _, v := range views {
		out = append(out, boardOf(v))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// writeBoard answers with the board as the caller sees it.
func (h *Handlers) writeBoard(w http.ResponseWriter, r *http.Request, a domain.Actor, id int64, status int) {
	v, err := h.Boards.View(r.Context(), a, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if status == http.StatusCreated {
		w.Header().Set("Location", fmt.Sprintf("/api/t1/boards/%d", id))
	}
	httpx.WriteJSON(w, status, boardOf(v))
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	var body boardInput
	if _, err := httpx.DecodeOptionalJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in, err := body.toCore()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	b, created, err := h.Boards.Create(r.Context(), p.Actor, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	h.writeBoard(w, r, p.Actor, b.ID, status)
}

func (h *Handlers) patch(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var body boardInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in, err := body.toCore()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := h.Boards.Update(r.Context(), p.Actor, id, in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.writeBoard(w, r, p.Actor, id, http.StatusOK)
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.Boards.Delete(r.Context(), p.Actor, id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// layoutInput is components/schemas/Layout; every tile member is required.
type layoutInput struct {
	ChartHeight *int `json:"chartHeight"`
	Tiles       []struct {
		Chart *int64 `json:"chart"`
		Left  *int   `json:"left"`
		Top   *int   `json:"top"`
		Width *int   `json:"width"`
	} `json:"tiles"`
}

func (h *Handlers) layout(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var body layoutInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var bad []domain.FieldError
	tiles := make([]core.TileLayout, 0, len(body.Tiles))
	for i, t := range body.Tiles {
		if t.Chart == nil || t.Left == nil || t.Top == nil || t.Width == nil {
			bad = append(bad, domain.FieldError{Field: fmt.Sprintf("tiles/%d", i), Code: "required", Message: "chart, left, top and width are required"})
			continue
		}
		tiles = append(tiles, core.TileLayout{Chart: *t.Chart, Left: *t.Left, Top: *t.Top, Width: *t.Width})
	}
	if len(bad) > 0 {
		httpx.WriteError(w, r, &domain.InvalidError{Fields: bad})
		return
	}
	if err := h.Boards.Layout(r.Context(), p.Actor, id, body.ChartHeight, tiles); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.writeBoard(w, r, p.Actor, id, http.StatusOK)
}

// chartOf is the Chart object of a chart view.
func chartOf(v core.ChartView) chartJSON {
	c := v.Chart
	opts := c.Opts
	if len(opts) == 0 || opts[0] != '{' {
		opts = []byte("{}")
	}
	j := chartJSON{ID: c.ID, Board: c.BoardID, Channel: c.Channel, ChannelMissing: v.ChannelMissing,
		InfoType: string(c.InfoType), Type: c.Type, Name: c.Name, Left: c.Left, Top: c.Top, Width: c.Width,
		Options: opts, Created: httpx.Time(c.Created), Modified: httpx.Time(c.Modified)}
	if !v.ChannelMissing {
		name := v.ChannelName
		j.ChannelName = &name
		for _, f := range v.Fields {
			j.Fields = append(j.Fields, fieldJSON(f))
		}
	}
	return j
}

// chartInput is components/schemas/ChartInput.
type chartInput struct {
	Channel  *int64         `json:"channel"`
	InfoType *string        `json:"infotype"`
	Type     *string        `json:"type"`
	Name     *string        `json:"name"`
	Left     *int           `json:"left"`
	Top      *int           `json:"top"`
	Width    *int           `json:"width"`
	Options  map[string]any `json:"options"`
}

func (in chartInput) toCore() core.ChartInput {
	out := core.ChartInput{Channel: in.Channel, Type: in.Type, Name: in.Name, Left: in.Left, Top: in.Top, Width: in.Width, Opts: in.Options}
	if in.InfoType != nil {
		out.InfoType = domain.InfoType(*in.InfoType)
		if out.InfoType == "" {
			out.InfoType = "-" // an empty member is invalid, not absent
		}
	}
	return out
}

// writeChart answers with a chart as the caller sees it.
func (h *Handlers) writeChart(w http.ResponseWriter, r *http.Request, a domain.Actor, id int64, status int) {
	v, err := h.Boards.ChartView(r.Context(), a, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if status == http.StatusCreated {
		w.Header().Set("Location", fmt.Sprintf("/api/t1/charts/%d", id))
	}
	httpx.WriteJSON(w, status, chartOf(v))
}

func (h *Handlers) createChart(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var body chartInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.Boards.CreateChart(r.Context(), p.Actor, id, body.toCore())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.writeChart(w, r, p.Actor, c.ID, http.StatusCreated)
}

func (h *Handlers) chart(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.writeChart(w, r, httpx.PrincipalOf(r).Actor, id, http.StatusOK)
}

func (h *Handlers) patchChart(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var body chartInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := h.Boards.UpdateChart(r.Context(), p.Actor, id, body.toCore()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.writeChart(w, r, p.Actor, id, http.StatusOK)
}

func (h *Handlers) removeChart(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.Boards.DeleteChart(r.Context(), p.Actor, id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
