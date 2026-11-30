// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package boards

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// Service is the part of the board service these handlers use.
type Service interface {
	View(ctx context.Context, a domain.Actor, id int64) (core.BoardView, error)
	ChartViews(ctx context.Context, a domain.Actor, board int64) ([]core.ChartView, error)
	ChartData(ctx context.Context, a domain.Actor, id int64, q core.SeriesQuery) (core.Series, error)
	Manager // board and chart management (manage.go)
}

// Handlers serves GET /boards/{id}, GET /boards/{id}/charts and
// GET /charts/{id}/data, readable without a session when the board's
// visibility allows it (DESIGN 11.6), and board and chart management
// (manage.go).
type Handlers struct {
	Boards Service
}

// Register adds the routes to r.
func (h *Handlers) Register(r *httpx.Router) {
	r.Handle("GET", "/boards/{id}", h.board)
	r.Handle("GET", "/boards/{id}/charts", h.charts)
	r.Handle("GET", "/charts/{id}/data", h.data)
	h.registerManage(r)
}

// pathID reads the {id} path value; a malformed id names no object.
func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, core.ErrNotFound
	}
	return id, nil
}

// boardJSON is components/schemas/Board.
type boardJSON struct {
	ID          int64  `json:"id"`
	Owner       int64  `json:"owner"`
	OwnerName   string `json:"ownerName"`
	Channel     *int64 `json:"channel"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Visibility  string `json:"visibility"`
	Background  string `json:"background"`
	ChartHeight int    `json:"chartHeight"`
	FirstTime   *bool  `json:"firstTime,omitempty"`
	Charts      int    `json:"charts"`
	Score       int64  `json:"score"`
	Created     string `json:"created"`
	Modified    string `json:"modified"`
	Editable    bool   `json:"editable"`
}

func (h *Handlers) board(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.Boards.View(r.Context(), httpx.PrincipalOf(r).Actor, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, boardOf(v))
}

type fieldJSON struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

// chartJSON is components/schemas/Chart.
type chartJSON struct {
	ID             int64           `json:"id"`
	Board          int64           `json:"board"`
	Channel        int64           `json:"channel"`
	ChannelMissing bool            `json:"channelMissing"`
	ChannelName    *string         `json:"channelName,omitempty"`
	Fields         []fieldJSON     `json:"fields,omitempty"`
	InfoType       string          `json:"infotype"`
	Type           string          `json:"type"`
	Name           string          `json:"name"`
	Left           int             `json:"left"`
	Top            int             `json:"top"`
	Width          int             `json:"width"`
	Options        json.RawMessage `json:"options"`
	Created        string          `json:"created"`
	Modified       string          `json:"modified"`
}

func (h *Handlers) charts(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	views, err := h.Boards.ChartViews(r.Context(), httpx.PrincipalOf(r).Actor, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]chartJSON, 0, len(views))
	for _, v := range views {
		out = append(out, chartOf(v))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) data(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q, err := httpx.ParseSeriesQuery(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s, err := h.Boards.ChartData(r.Context(), httpx.PrincipalOf(r).Actor, id, q)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, httpx.SeriesOf(s))
}
