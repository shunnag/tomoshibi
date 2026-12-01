// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package channels

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// Exporter is the part of the point service the CSV export needs.
type Exporter interface {
	ExportBounds(start, end string, local bool) (from, to *time.Time, err error)
	ExportChannel(ctx context.Context, a domain.Actor, ch int64) (domain.Channel, error)
	WriteExport(ctx context.Context, c domain.Channel, q core.ExportQuery, w io.Writer) error
}

// Handlers serves the channel endpoints of the slice: GET/POST /channels,
// GET/PATCH /channels/{ch}, GET /channels/{ch}/keys and
// GET /channels/{ch}/export.csv, and channel management (manage.go).
type Handlers struct {
	Channels core.Channels
	Export   Exporter
	Points   core.Points // DELETE /channels/{ch}/points
	Log      *slog.Logger
}

// Register adds the routes to r.
func (h *Handlers) Register(r *httpx.Router) {
	r.Handle("GET", "/channels", h.list)
	r.Handle("POST", "/channels", h.create)
	r.Handle("GET", "/channels/{ch}", h.get)
	r.Handle("PATCH", "/channels/{ch}", h.patch)
	r.Handle("GET", "/channels/{ch}/keys", h.keys)
	r.Handle("GET", "/channels/{ch}/export.csv", h.export)
	h.registerManage(r)
}

// maxChannelID: channel ids stay below 2^31 (SPEC 1.2).
const maxChannelID = 1<<31 - 1

// channelID reads the {ch} path value; a malformed id names no channel.
func channelID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("ch"), 10, 64)
	if err != nil || id < 1 || id > maxChannelID {
		return 0, core.ErrNotFound
	}
	return id, nil
}

type fieldJSON struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type limitsJSON struct {
	MinIntervalMs *int64 `json:"minIntervalMs"`
	DailyCap      *int64 `json:"dailyCap"`
	RetentionDays *int64 `json:"retentionDays"`
}

type keysJSON struct {
	ReadKey  string `json:"readKey"`
	WriteKey string `json:"writeKey"`
}

// channelJSON is components/schemas/Channel.
type channelJSON struct {
	ID           int64              `json:"id"`
	Owner        int64              `json:"owner"`
	Name         string             `json:"name"`
	Description  string             `json:"description"`
	Fields       []fieldJSON        `json:"fields"`
	Thresholds   map[string]float64 `json:"thresholds"`
	Public       bool               `json:"public"`
	ShowLocation bool               `json:"showLocation"`
	Location     *[2]float64        `json:"location"`
	Photo        string             `json:"photo"`
	DefaultBoard *int64             `json:"defaultBoard"`
	CreatedZone  string             `json:"createdZone"`
	Limits       *limitsJSON        `json:"limits,omitempty"`
	DeviceKeys   []string           `json:"deviceKeys"`
	LastPost     *string            `json:"lastPost"`
	DataPerDay   int64              `json:"dataPerDay"`
	Charts       int64              `json:"charts"`
	Created      string             `json:"created"`
	Modified     string             `json:"modified"`
	KeysMasked   keysJSON           `json:"keysMasked"`
}

// mask keeps the last four characters of a key (S-02: keys are shown
// masked until revealed).
func mask(k string) string {
	if len(k) <= 4 {
		return strings.Repeat("*", len(k))
	}
	return strings.Repeat("*", len(k)-4) + k[len(k)-4:]
}

func channelOf(v domain.ChannelView, a domain.Actor) channelJSON {
	c := v.Channel
	out := channelJSON{ID: c.ID, Owner: c.UserID, Name: c.Name, Description: c.Desc, Thresholds: c.Thresh,
		Public: c.Public, ShowLocation: c.ShowLocation, Photo: c.PhotoID, CreatedZone: string(c.CreatedZone),
		DeviceKeys: c.DevKeys, DataPerDay: v.DataPerDay, Charts: v.Charts,
		Created: httpx.Time(c.Created), Modified: httpx.Time(c.Modified),
		KeysMasked: keysJSON{ReadKey: mask(c.ReadKey), WriteKey: mask(c.WriteKey)}}
	if out.Thresholds == nil {
		out.Thresholds = map[string]float64{}
	}
	if out.DeviceKeys == nil {
		out.DeviceKeys = []string{}
	}
	if out.CreatedZone == "" {
		out.CreatedZone = string(domain.ZoneAuto)
	}
	for _, f := range c.Fields {
		out.Fields = append(out.Fields, fieldJSON(f))
	}
	if c.Lat != 0 || c.Lng != 0 {
		out.Location = &[2]float64{c.Lng, c.Lat}
	}
	if c.DefaultBoard != 0 {
		bd := c.DefaultBoard
		out.DefaultBoard = &bd
	}
	if a.Role == domain.RoleAdmin {
		out.Limits = &limitsJSON{MinIntervalMs: c.MinIntervalMs, DailyCap: c.DailyCap, RetentionDays: c.RetentionDays}
	}
	if v.State.LastPost != 0 {
		t := httpx.TimeMs(v.State.LastPost)
		out.LastPost = &t
	}
	return out
}

// fieldInput is one member of ChannelInput.fields; both members are
// required.
type fieldInput struct {
	Name  *string `json:"name"`
	Color *string `json:"color"`
}

type limitsInput struct {
	MinIntervalMs httpx.Optional[int64] `json:"minIntervalMs"`
	DailyCap      httpx.Optional[int64] `json:"dailyCap"`
	RetentionDays httpx.Optional[int64] `json:"retentionDays"`
}

// channelInput is components/schemas/ChannelInput.
type channelInput struct {
	Name         *string                   `json:"name"`
	Description  *string                   `json:"description"`
	Fields       *[]fieldInput             `json:"fields"`
	Thresholds   *map[string]float64       `json:"thresholds"`
	Public       *bool                     `json:"public"`
	ShowLocation *bool                     `json:"showLocation"`
	Location     httpx.Optional[[]float64] `json:"location"`
	Photo        *string                   `json:"photo"`
	CreatedZone  *string                   `json:"createdZone"`
	Limits       *limitsInput              `json:"limits"`
}

// toCore maps the body to the service input; shape errors (array lengths,
// missing members, negative limits) are reported here, value rules by the
// service.
func (in channelInput) toCore() (core.ChannelInput, error) {
	out := core.ChannelInput{Name: in.Name, Desc: in.Description, Thresh: in.Thresholds, Public: in.Public,
		ShowLocation: in.ShowLocation, PhotoID: in.Photo}
	var bad []domain.FieldError
	if in.Fields != nil {
		if len(*in.Fields) != 8 {
			bad = append(bad, domain.FieldError{Field: "fields", Code: "invalid", Message: "exactly 8 fields"})
		} else {
			var f [8]domain.Field
			for i, x := range *in.Fields {
				if x.Name == nil || x.Color == nil {
					bad = append(bad, domain.FieldError{Field: fmt.Sprintf("fields/%d", i), Code: "required", Message: "name and color are required"})
					continue
				}
				f[i] = domain.Field{Name: *x.Name, Color: *x.Color}
			}
			out.Fields = &f
		}
	}
	if in.Location.Set {
		var lng, lat float64 // null clears the location ([0,0] = unset)
		if !in.Location.Null {
			if len(in.Location.Value) != 2 {
				bad = append(bad, domain.FieldError{Field: "location", Code: "invalid", Message: "[lng, lat] or null"})
			} else {
				lng, lat = in.Location.Value[0], in.Location.Value[1]
			}
		}
		out.Lat, out.Lng = &lat, &lng
	}
	if in.CreatedZone != nil {
		z := domain.CreatedZone(*in.CreatedZone)
		out.CreatedZone = &z
	}
	if in.Limits != nil {
		limit := func(name string, o httpx.Optional[int64]) *int64 {
			switch {
			case !o.Set:
				return nil
			case o.Null:
				v := int64(-1) // back to the instance value
				return &v
			case o.Value < 0:
				bad = append(bad, domain.FieldError{Field: "limits/" + name, Code: "invalid", Message: "0 or more, or null"})
				return nil
			}
			v := o.Value
			return &v
		}
		out.MinIntervalMs = limit("minIntervalMs", in.Limits.MinIntervalMs)
		out.DailyCap = limit("dailyCap", in.Limits.DailyCap)
		out.RetentionDays = limit("retentionDays", in.Limits.RetentionDays)
	}
	if len(bad) > 0 {
		return core.ChannelInput{}, &domain.InvalidError{Fields: bad}
	}
	return out, nil
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	views, err := h.Channels.List(r.Context(), p.Actor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]channelJSON, 0, len(views))
	for _, v := range views {
		out = append(out, channelOf(v, p.Actor))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	var body channelInput
	if _, err := httpx.DecodeOptionalJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in, err := body.toCore()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.Channels.Create(r.Context(), p.Actor, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Location", fmt.Sprintf("/api/t1/channels/%d", v.Channel.ID))
	httpx.WriteJSON(w, http.StatusCreated, channelOf(v, p.Actor))
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.Channels.Get(r.Context(), p.Actor, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, channelOf(v, p.Actor))
}

func (h *Handlers) patch(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var body channelInput
	if err := httpx.DecodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in, err := body.toCore()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.Channels.Update(r.Context(), p.Actor, id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, channelOf(v, p.Actor))
}

// keys reveals the read and write key (S-02: shown masked elsewhere). The
// reveal is logged; the audit log itself is deferred (docs/ROADMAP.md).
func (h *Handlers) keys(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.Channels.Get(r.Context(), p.Actor, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if p.Actor.Role == domain.RoleViewer {
		// The write key is a write credential: a read-only viewer account
		// does not get it, also for a channel it owns.
		httpx.WriteError(w, r, core.ErrForbidden)
		return
	}
	h.log().Info("channel keys revealed", "channel", id, "user", p.Actor.UserID)
	httpx.WriteJSON(w, http.StatusOK, keysJSON{ReadKey: v.Channel.ReadKey, WriteKey: v.Channel.WriteKey})
}

func (h *Handlers) log() *slog.Logger {
	if h.Log != nil {
		return h.Log
	}
	return slog.Default()
}

// boolParam reads a boolean query parameter (true/false/1/0; absent =
// false).
func boolParam(r *http.Request, name string, bad *[]domain.FieldError) bool {
	switch v := r.URL.Query().Get(name); v {
	case "", "false", "0":
		return false
	case "true", "1":
		return true
	}
	*bad = append(*bad, domain.FieldError{Field: name, Code: "invalid", Message: "true or false"})
	return false
}

// export streams the CSV of SPEC 4.8 as data<ch>.csv. Parameters: start
// and end (a date covers the whole day in the zone of time; or a
// date-time), time=utc|local (default utc), hide_column, spreadsheet_safe.
func (h *Handlers) export(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id, err := channelID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := r.URL.Query()
	var bad []domain.FieldError
	local := false
	switch q.Get("time") {
	case "", "utc":
	case "local":
		local = true
	default:
		bad = append(bad, domain.FieldError{Field: "time", Code: "invalid", Message: "utc or local"})
	}
	hide, safe := boolParam(r, "hide_column", &bad), boolParam(r, "spreadsheet_safe", &bad)
	if len(bad) > 0 {
		httpx.WriteError(w, r, &domain.InvalidError{Fields: bad})
		return
	}
	from, to, err := h.Export.ExportBounds(q.Get("start"), q.Get("end"), local)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.Export.ExportChannel(r.Context(), p.Actor, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/csv; charset=utf-8")
	hd.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="data%d.csv"`, c.ID))
	w.WriteHeader(http.StatusOK)
	err = h.Export.WriteExport(r.Context(), c, core.ExportQuery{Channel: c.ID, From: from, To: to, LocalTime: local,
		HideColumn: hide, SpreadsheetSafe: safe}, w)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			h.log().Error("CSV export failed after it started", "channel", c.ID, "err", err)
		}
		// The status is sent: break the connection so that the download
		// fails instead of ending as a silently truncated file.
		panic(http.ErrAbortHandler)
	}
}
