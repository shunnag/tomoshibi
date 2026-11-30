// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// BoardService implements Boards for the native API. Reads are authorised
// by board visibility (DESIGN 11.6): the owner and administrators always;
// any logged-in account for "members"; anyone for "public" while
// public.boards is on (logged-in accounts only with public.require_login);
// a kiosk-link session only its board. Boards the actor may not read are
// ErrNotFound ("does not exist or is private").
type BoardService struct {
	store    store.Store
	settings SettingsSource
	clock    Clock
	log      *slog.Logger
}

var _ Boards = (*BoardService)(nil)

// NewBoards returns the board service.
func NewBoards(st store.Store, settings SettingsSource, clock Clock, log *slog.Logger) *BoardService {
	if log == nil {
		log = slog.Default()
	}
	return &BoardService{store: st, settings: settings, clock: clock, log: log}
}

// BoardView is a board with the members the native API derives for the
// caller.
type BoardView struct {
	Board     domain.Board
	OwnerName string // display name ("" when unset; never the e-mail)
	Charts    int
	Editable  bool // owner or administrator
}

// ChartView is a chart with the channel names and colours a viewer needs
// to draw it (SPEC 11.6: names and colours only, never keys).
type ChartView struct {
	Chart          domain.Chart
	ChannelMissing bool // the channel was deleted ("no channel" state)
	ChannelName    string
	Fields         [8]domain.Field
}

// ownsOrAdmin reports whether a is the board's owner or an administrator.
func ownsOrAdmin(a domain.Actor, b domain.Board) bool {
	return isUser(a) && (a.UserID == b.UserID || a.Role == domain.RoleAdmin)
}

// canEdit reports whether a may change the board: its owner or an
// administrator, never a read-only viewer account (DESIGN 11.2).
func canEdit(a domain.Actor, b domain.Board) bool {
	return ownsOrAdmin(a, b) && a.Role != domain.RoleViewer
}

// canView applies the visibility rules of DESIGN 11.6.
func canView(a domain.Actor, b domain.Board, s config.Snapshot) bool {
	if a.Session == domain.SessionKioskLink {
		return a.BoardID == b.ID
	}
	switch {
	case ownsOrAdmin(a, b):
		return true
	case b.Visibility == domain.VisibilityMembers:
		return isUser(a)
	case b.Visibility == domain.VisibilityPublic:
		return s.Bool(config.KeyPublicBoards) && (isUser(a) || !s.Bool(config.KeyPublicRequireLogin))
	}
	return false
}

// board loads a board the actor may read; a first view of a default board
// generates its default charts (SPEC 4.5).
func (s *BoardService) board(ctx context.Context, a domain.Actor, id int64) (domain.Board, error) {
	b, err := s.store.Boards().Get(ctx, id)
	if errors.Is(err, store.ErrNotFound) || err == nil && !canView(a, b, s.settings.Settings()) {
		return domain.Board{}, ErrNotFound
	}
	if err != nil {
		return domain.Board{}, err
	}
	if b.FirstTime && b.Channel != 0 {
		if _, err := s.GenerateDefaultCharts(ctx, b.Channel); err != nil {
			s.log.Warn("default charts not generated", "board", b.ID, "channel", b.Channel, "err", err)
		} else if b, err = s.store.Boards().Get(ctx, id); err != nil {
			return domain.Board{}, err
		}
	}
	return b, nil
}

// Get returns a board the actor may read.
func (s *BoardService) Get(ctx context.Context, a domain.Actor, id int64) (domain.Board, error) {
	return s.board(ctx, a, id)
}

// View returns a board with its derived members.
func (s *BoardService) View(ctx context.Context, a domain.Actor, id int64) (BoardView, error) {
	b, err := s.board(ctx, a, id)
	if err != nil {
		return BoardView{}, err
	}
	v := BoardView{Board: b, Editable: canEdit(a, b)}
	if u, err := s.store.Users().Get(ctx, b.UserID); err == nil {
		v.OwnerName = u.Name
	} else if !errors.Is(err, store.ErrNotFound) {
		return BoardView{}, err
	}
	charts, err := s.store.Boards().Charts(ctx, b.ID)
	if err != nil {
		return BoardView{}, err
	}
	v.Charts = len(charts)
	return v, nil
}

// Charts returns the charts of a board the actor may read, ordered by id.
func (s *BoardService) Charts(ctx context.Context, a domain.Actor, board int64) ([]domain.Chart, error) {
	b, err := s.board(ctx, a, board)
	if err != nil {
		return nil, err
	}
	return s.store.Boards().Charts(ctx, b.ID)
}

// ChartViews returns the charts of a board with their channels' names and
// field labels.
func (s *BoardService) ChartViews(ctx context.Context, a domain.Actor, board int64) ([]ChartView, error) {
	b, err := s.board(ctx, a, board)
	if err != nil {
		return nil, err
	}
	charts, err := s.store.Boards().Charts(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	viewer := !ownsOrAdmin(a, b)
	channels := map[int64]*domain.Channel{}
	out := make([]ChartView, 0, len(charts))
	for _, c := range charts {
		ch, ok := channels[c.Channel]
		if !ok {
			x, err := s.store.Channels().Get(ctx, c.Channel)
			switch {
			case err == nil:
				ch = &x
			case !errors.Is(err, store.ErrNotFound):
				return nil, err
			}
			channels[c.Channel] = ch
		}
		v := ChartView{Chart: c, ChannelMissing: ch == nil}
		if ch != nil {
			v.ChannelName, v.Fields = ch.Name, ch.Fields
			if viewer {
				v.Fields = viewerFieldNames(c, ch.Fields)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// chartOptions are the members of a chart's option object that reads need.
type chartOptions struct {
	N        int
	Fields   []int // fields shown ("0" or "1"), ascending
	Datepick bool  // the tile reads one day at a time (SPEC 4.5)
}

// parseChartOptions reads n and d1..d8 from a stored option object, which
// may hold numbers, numeric strings, "" or null interchangeably (SPEC 2.7).
func parseChartOptions(raw json.RawMessage) chartOptions {
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	o := chartOptions{N: DefaultSeriesN}
	switch v := m["n"].(type) {
	case float64:
		if v >= 1 {
			o.N = int(v)
		}
	case string:
		if n, err := strconv.Atoi(v); err == nil && n >= 1 {
			o.N = n
		}
	}
	for i := 1; i <= 8; i++ {
		if v, _ := m["d"+strconv.Itoa(i)].(string); v == "0" || v == "1" {
			o.Fields = append(o.Fields, i)
		}
	}
	switch m["datepick"] {
	case true, "true":
		o.Datepick = true
	}
	return o
}

// ChartData reads a chart's series, authorised by the visibility of its
// board, so that viewers of a public board never need a key. Without n the
// chart's n applies, without fields the chart's fields; hidden rows are
// left out except for list charts (SPEC 2.5). A chart whose channel was
// deleted has no rows.
//
// The board's owner and administrators read what they ask for. Everyone
// else (members and anonymous visitors of a shared board, kiosk links)
// gets only what the chart shows (viewerQuery, viewerRows): its own
// fields, at most its n rows, no hidden rows, no range reads, a date only
// on a date-picker chart, locations only on a map and comments only on the
// types that draw them.
func (s *BoardService) ChartData(ctx context.Context, a domain.Actor, id int64, q SeriesQuery) (Series, error) {
	c, err := s.store.Boards().Chart(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return Series{}, ErrNotFound
	}
	if err != nil {
		return Series{}, err
	}
	b, err := s.board(ctx, a, c.BoardID)
	if err != nil {
		return Series{}, err
	}
	viewer := !ownsOrAdmin(a, b)
	ch, err := s.store.Channels().Get(ctx, c.Channel)
	if errors.Is(err, store.ErrNotFound) {
		return Series{Rows: []domain.Point{}, LastSeq: max(q.AfterSeq, 0)}, nil
	}
	if err != nil {
		return Series{}, err
	}
	switch c.InfoType {
	case domain.InfoLoc, domain.InfoPhoto:
		return tileExtras(c, ch, q), nil
	}
	o := parseChartOptions(c.Opts)
	if viewer {
		var shows bool
		if q, shows, err = viewerQuery(c.Type, o, q); err != nil {
			return Series{}, err
		}
		if !shows {
			return Series{Rows: []domain.Point{}, LastSeq: max(q.AfterSeq, 0)}, nil
		}
	} else {
		if q.N <= 0 {
			q.N = o.N
		}
		if len(q.Fields) == 0 {
			q.Fields = o.Fields
		}
	}
	q.Channel = ch.ID
	out, err := readSeries(ctx, s.store, s.settings.Settings(), s.log, ch, q, viewer || c.Type != "list")
	if err != nil {
		return Series{}, err
	}
	if viewer {
		viewerRows(c.Type, out.Rows)
	}
	if c.Type == "timeline" {
		out.Thresholds = thresholds(ch, o.Fields)
	}
	return out, nil
}

// Chart types by what their tiles draw (web/src/features/charts): pagedTypes
// page through older rows (n and skip, or a date with datepick);
// commentTypes mark comments; only the map draws the location of rows.
var (
	pagedTypes = map[string]bool{"line": true, "smooth": true, "column": true, "stackedcolumn": true, "scatter": true,
		"map": true, "timeline": true, "state": true, "list": true, "boxplot": true}
	commentTypes = map[string]bool{"line": true, "smooth": true, "column": true, "stackedcolumn": true,
		"boxplot": true, "list": true, "map": true}
)

// chartFields returns the fields a data chart draws: d1..d5 for a box
// plot, every field for a list without a selection, otherwise the fields
// set to "0" or "1".
func chartFields(typ string, o chartOptions) []int {
	switch {
	case typ == "boxplot":
		return []int{1, 2, 3, 4, 5}
	case typ == "list" && len(o.Fields) == 0:
		return []int{1, 2, 3, 4, 5, 6, 7, 8}
	}
	return o.Fields
}

// viewerQuery limits a chart read of someone who is not the board's owner
// or an administrator to what the chart shows. Requested fields outside the
// chart's fields are ignored (the web UI asks maps and scatter charts for
// every field), n is at most the chart's n, a type without paging shows
// the newest rows only, range reads are refused and a date is accepted
// only by a date-picker chart. shows is false when the chart draws no
// field.
func viewerQuery(typ string, o chartOptions, q SeriesQuery) (_ SeriesQuery, shows bool, _ error) {
	own := chartFields(typ, o)
	if len(own) == 0 {
		return q, false, nil
	}
	var keep []int
	for _, f := range q.Fields {
		if slices.Contains(own, f) && !slices.Contains(keep, f) {
			keep = append(keep, f)
		}
	}
	if len(keep) == 0 {
		keep = own
	}
	q.Fields = keep
	if len(keep) == 8 {
		q.Fields = nil // every field: rows without values stay, as for the owner
	}
	if q.N <= 0 || q.N > o.N {
		q.N = o.N
	}
	if !pagedTypes[typ] {
		q.Skip = 0
	}
	mode := q.Mode
	if mode == "" {
		switch {
		case q.Date != "":
			mode = "day"
		case q.From != nil || q.To != nil:
			mode = "range"
		}
	}
	switch mode {
	case "range":
		return q, false, domain.Invalid("mode", "invalid", "range reads of a chart need its board's owner")
	case "day":
		if !o.Datepick || !pagedTypes[typ] {
			return q, false, domain.Invalid("date", "invalid", "this chart has no date picker")
		}
	}
	return q, true, nil
}

// viewerRows strips from rows read for someone who is not the board's
// owner or an administrator what the chart type does not draw: locations
// except on a map, comments except on commentTypes, the hide flag (hidden
// rows are not read) and the values of other fields.
func viewerRows(typ string, rows []domain.Point) {
	for i := range rows {
		p := &rows[i]
		p.Hide = domain.HideUnset
		if typ != "map" {
			p.HasLoc, p.Lat, p.Lng = false, 0, 0
		}
		if !commentTypes[typ] {
			p.Cmnt = ""
		}
		for f := range p.D {
			if p.Has&(1<<uint(f)) == 0 {
				p.D[f] = 0
			}
		}
	}
}

// viewerFieldNames keeps the names of the fields a chart draws and blanks
// the others (location and photo tiles draw none); colours stay.
func viewerFieldNames(c domain.Chart, fields [8]domain.Field) [8]domain.Field {
	var own []int
	if c.InfoType == domain.InfoData {
		own = chartFields(c.Type, parseChartOptions(c.Opts))
	}
	for i := range fields {
		if !slices.Contains(own, i+1) {
			fields[i].Name = ""
		}
	}
	return fields
}

// tileExtras is the data of a location or photo tile: no rows, only the
// channel location or photo link that the tile shows (SPEC 4.7). These
// channel settings reach viewers of the board only through such a tile,
// which the board owner placed there.
func tileExtras(c domain.Chart, ch domain.Channel, q SeriesQuery) Series {
	out := Series{Rows: []domain.Point{}, LastSeq: max(q.AfterSeq, 0)}
	switch c.InfoType {
	case domain.InfoLoc:
		if ch.Lat != 0 || ch.Lng != 0 {
			out.Location = &[2]float64{ch.Lng, ch.Lat}
		}
	case domain.InfoPhoto:
		out.Photo = ch.PhotoID
	}
	return out
}

// thresholds returns the timeline threshold of each shown field (SPEC 4.7:
// the channel's thresh[dN], default 0.5). Only the shown fields are sent.
func thresholds(ch domain.Channel, fields []int) map[string]float64 {
	out := make(map[string]float64, len(fields))
	for _, f := range fields {
		k := "d" + strconv.Itoa(f)
		v, ok := ch.Thresh[k]
		if !ok {
			v = 0.5
		}
		out[k] = v
	}
	return out
}

// EnsureDefaultCharts creates the first-time default charts of a channel's
// default board (SPEC 4.5).
func (s *BoardService) EnsureDefaultCharts(ctx context.Context, ch int64) error {
	_, err := s.GenerateDefaultCharts(ctx, ch)
	return err
}

// GenerateDefaultCharts creates, once, one line chart per field present in
// the channel's newest point on its default board: three tiles of width 4
// per row, rows one tile height apart, n = 300, the field on the left axis,
// an empty name (the UI labels the tile with the field's current name).
// settled reports that nothing is left to do for the channel (the charts
// exist, the board is no longer first-time, or there is no default board);
// it is false while the channel has no point with a field.
func (s *BoardService) GenerateDefaultCharts(ctx context.Context, ch int64) (settled bool, err error) {
	c, err := s.store.Channels().Get(ctx, ch)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if c.DefaultBoard == 0 {
		return true, nil
	}
	b, err := s.store.Boards().Get(ctx, c.DefaultBoard)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !b.FirstTime {
		return true, nil
	}
	st, err := s.store.Channels().State(ctx, ch)
	if err != nil {
		return false, err
	}
	if st.LastPoint == nil || st.LastPoint.Has == 0 {
		return false, nil
	}
	height := b.ChartHeight
	if height < 2 {
		height = 3
	}
	limit := int(s.settings.Settings().Int(config.KeyQuotaMaxCharts))
	now := s.clock.Now().UTC().Truncate(time.Millisecond)
	var charts []store.ChartCreate
	for f := 1; f <= 8; f++ {
		if st.LastPoint.Has&(1<<uint(f-1)) == 0 || limit > 0 && len(charts) >= limit {
			continue
		}
		opts := map[string]any{"n": DefaultSeriesN, "datepick": false, "calc": "none", "calcrange": "none"}
		for i := 1; i <= 8; i++ {
			opts["d"+strconv.Itoa(i)] = "none"
		}
		opts[fmt.Sprintf("d%d", f)] = "0"
		raw, _ := json.Marshal(opts)
		k := len(charts)
		charts = append(charts, store.ChartCreate{UserID: c.UserID, Channel: ch, InfoType: domain.InfoData, Type: "line",
			Left: (k % 3) * 4, Top: (k / 3) * height, Width: 4, Opts: raw, Now: now})
	}
	done, err := s.store.Boards().GenerateDefaultCharts(ctx, b.ID, charts)
	if err != nil {
		return false, err
	}
	if done {
		s.log.Info("default charts created", "board", b.ID, "channel", ch, "charts", len(charts))
	}
	return true, nil
}
