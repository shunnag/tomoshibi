// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package boards

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// Service is the part of the board service these handlers use.
type Service interface {
	View(ctx context.Context, a domain.Actor, id int64) (core.BoardView, error)
	ChartViews(ctx context.Context, a domain.Actor, board int64) ([]core.ChartView, error)
	ChartData(ctx context.Context, a domain.Actor, id int64, q core.SeriesQuery) (core.Series, error)
}

// Handlers serves GET /boards/{id}, GET /boards/{id}/charts and
// GET /charts/{id}/data. All three are readable without a session when
// the board's visibility allows it (DESIGN 11.6).
type Handlers struct {
	Boards Service
}

// Register adds the routes to r.
func (h *Handlers) Register(r *httpx.Router) {
	r.Handle("GET", "/boards/{id}", h.board)
	r.Handle("GET", "/boards/{id}/charts", h.charts)
	r.Handle("GET", "/charts/{id}/data", h.data)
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
	httpx.WriteJSON(w, http.StatusOK, out)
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
		c := v.Chart
		opts := c.Opts
		if len(opts) == 0 || opts[0] != '{' {
			opts = json.RawMessage("{}")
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
		out = append(out, j)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// pointJSON is components/schemas/Point.
type pointJSON struct {
	TS       int64              `json:"ts"`
	Seq      int64              `json:"seq"`
	Created  string             `json:"created"`
	Values   map[string]float64 `json:"values"`
	Location *[2]float64        `json:"location,omitempty"`
	Comment  string             `json:"comment,omitempty"`
	Hidden   *bool              `json:"hidden,omitempty"`
}

type seriesJSON struct {
	Rows       []pointJSON        `json:"rows"`
	Buckets    []httpx.BucketJSON `json:"buckets,omitempty"`
	LastSeq    int64              `json:"lastSeq"`
	Thresholds map[string]float64 `json:"thresholds,omitempty"`
	Location   *[2]float64        `json:"location,omitempty"`
	Photo      string             `json:"photo,omitempty"`
}

func pointOf(p domain.Point) pointJSON {
	out := pointJSON{TS: p.Created, Seq: p.Seq, Created: httpx.TimeMs(p.Created), Values: map[string]float64{}, Comment: p.Cmnt}
	for i := 0; i < 8; i++ {
		if v, ok := p.Value(i); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
			out.Values["d"+strconv.Itoa(i+1)] = v
		}
	}
	if p.HasLoc {
		out.Location = &[2]float64{p.Lng, p.Lat}
	}
	switch p.Hide {
	case domain.HideTrue, domain.HideFalse:
		hidden := p.Hide == domain.HideTrue
		out.Hidden = &hidden
	}
	return out
}

// seriesQuery reads the query parameters of GET /charts/{id}/data.
func seriesQuery(r *http.Request) (core.SeriesQuery, error) {
	q := r.URL.Query()
	var bad []domain.FieldError
	intParam := func(name string, min int64) int64 {
		s := q.Get(name)
		if s == "" {
			return 0
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < min || v > math.MaxInt32 && name != "after_seq" {
			bad = append(bad, domain.FieldError{Field: name, Code: "invalid", Message: "an integer of at least " + strconv.FormatInt(min, 10)})
			return 0
		}
		return v
	}
	timeParam := func(name string) *time.Time {
		s := q.Get(name)
		if s == "" {
			return nil
		}
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			bad = append(bad, domain.FieldError{Field: name, Code: "invalid", Message: "an RFC 3339 date-time"})
			return nil
		}
		return &t
	}
	out := core.SeriesQuery{Mode: q.Get("mode"), Date: q.Get("date"), TZ: q.Get("tz"), Agg: q.Get("agg"),
		N: int(intParam("n", 1)), Skip: int(intParam("skip", 0)), AfterSeq: intParam("after_seq", 0),
		BucketMin: int(intParam("bucket_min", 1)), From: timeParam("start"), To: timeParam("end")}
	if f := q.Get("fields"); f != "" {
		for _, part := range strings.Split(f, ",") {
			n, err := strconv.Atoi(part)
			if err != nil || n < 1 || n > 8 {
				bad = append(bad, domain.FieldError{Field: "fields", Code: "invalid", Message: "comma-separated field numbers 1..8"})
				break
			}
			out.Fields = append(out.Fields, n)
		}
	}
	if len(bad) > 0 {
		return out, &domain.InvalidError{Fields: bad}
	}
	return out, nil
}

func (h *Handlers) data(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q, err := seriesQuery(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s, err := h.Boards.ChartData(r.Context(), httpx.PrincipalOf(r).Actor, id, q)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := seriesJSON{Rows: make([]pointJSON, 0, len(s.Rows)), LastSeq: s.LastSeq, Buckets: httpx.BucketsOf(s.Buckets),
		Thresholds: s.Thresholds, Location: s.Location, Photo: s.Photo}
	for _, p := range s.Rows {
		out.Rows = append(out.Rows, pointOf(p))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
