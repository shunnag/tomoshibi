// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Board and chart management of the native API (M3): board list and
// settings, layout gestures and chart tiles (SPEC 2.6, 2.7, 4.5, 4.7).
// Writes need the board's owner or an administrator (canEdit); a caller who
// may read the board but not change it gets ErrForbidden, anyone else
// ErrNotFound ("does not exist or is private"). The public view token
// (S-07) is not handled here: visibility is only stored.

// Limits of SPEC 2.6, 2.7, 4.5 and 5.1.
const (
	maxBoardName     = 80
	maxBoardDesc     = 256
	maxChartName     = 32
	minChartHeight   = 2
	maxChartHeight   = 24
	gridColumns      = 12
	minTileWidth     = 2
	maxTileLeft      = gridColumns - minTileWidth
	maxTileTop       = 1000
	defaultTileWidth = 4
)

// BoardScopeMy and BoardScopeMembers are the scopes of List.
const (
	BoardScopeMy      = "my"
	BoardScopeMembers = "members"
)

func (s *BoardService) now() time.Time { return s.clock.Now().UTC().Truncate(time.Millisecond) }

// editable loads a board the actor may change.
func (s *BoardService) editable(ctx context.Context, a domain.Actor, id int64) (domain.Board, error) {
	b, err := s.store.Boards().Get(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Board{}, ErrNotFound
	}
	if err != nil {
		return domain.Board{}, err
	}
	if canEdit(a, b) {
		return b, nil
	}
	if canView(a, b, s.settings.Settings()) {
		return domain.Board{}, ErrForbidden
	}
	return domain.Board{}, ErrNotFound
}

// touch records a manual edit of b: an auto-created default board is no
// longer "untouched" (SPEC 2.11: a later import keeps it), and with
// modified the board's modification time is set.
func (s *BoardService) touch(ctx context.Context, b domain.Board, now time.Time, modified bool) error {
	if !b.AutoUntouched && !modified {
		return nil
	}
	p := store.BoardPatch{}
	if b.AutoUntouched {
		f := false
		p.AutoUntouched = &f
	}
	if modified {
		p.Now = now
	}
	_, err := s.store.Boards().Update(ctx, b.ID, p)
	return err
}

// List returns the actor's own boards ("my", ordered by id) or the boards
// of other users that logged-in accounts may read ("members": visibility
// members, and public while public.boards is on; by score, then id).
func (s *BoardService) List(ctx context.Context, a domain.Actor, scope string) ([]domain.Board, error) {
	if !isUser(a) {
		return nil, ErrForbidden
	}
	switch scope {
	case "", BoardScopeMy:
		return s.store.Boards().ListByUser(ctx, a.UserID)
	case BoardScopeMembers:
		vis := []domain.Visibility{domain.VisibilityMembers}
		if s.settings.Settings().Bool(config.KeyPublicBoards) {
			vis = append(vis, domain.VisibilityPublic)
		}
		list, _, err := s.store.Boards().ListByVisibility(ctx, vis, store.Page{})
		if err != nil {
			return nil, err
		}
		out := list[:0]
		for _, b := range list {
			if b.UserID != a.UserID {
				out = append(out, b)
			}
		}
		return out, nil
	}
	return nil, domain.Invalid("scope", "invalid", "my or members")
}

// ListViews is List with the derived members of each board.
func (s *BoardService) ListViews(ctx context.Context, a domain.Actor, scope string) ([]BoardView, error) {
	list, err := s.List(ctx, a, scope)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	out := make([]BoardView, 0, len(list))
	for _, b := range list {
		name, ok := names[b.UserID]
		if !ok {
			u, err := s.store.Users().Get(ctx, b.UserID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return nil, err
			}
			name = u.Name
			names[b.UserID] = name
		}
		charts, err := s.store.Boards().Charts(ctx, b.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, BoardView{Board: b, OwnerName: name, Charts: len(charts), Editable: canEdit(a, b)})
	}
	return out, nil
}

// validateBoard checks the settings of SPEC 2.6 and 5.1.
func validateBoard(in BoardInput) error {
	var bad []domain.FieldError
	add := func(field, code, msg string) {
		bad = append(bad, domain.FieldError{Field: field, Code: code, Message: msg})
	}
	if in.Name != nil {
		if msg := checkLine(*in.Name, maxBoardName); msg != "" {
			add("name", "invalid", msg)
		}
	}
	if in.Desc != nil {
		if msg := checkText(*in.Desc, maxBoardDesc); msg != "" {
			add("description", "invalid", msg)
		}
	}
	if in.Visibility != nil {
		switch *in.Visibility {
		case domain.VisibilityPrivate, domain.VisibilityMembers, domain.VisibilityPublic:
		default:
			add("visibility", "invalid", "private, members or public")
		}
	}
	if in.BgImage != nil && *in.BgImage != "" && !validHTTPSURL(*in.BgImage) {
		add("background", "invalid", "an https URL")
	}
	if in.ChartHeight != nil && (*in.ChartHeight < minChartHeight || *in.ChartHeight > maxChartHeight) {
		add("chartHeight", "invalid", fmt.Sprintf("%d..%d grid units", minChartHeight, maxChartHeight))
	}
	if len(bad) > 0 {
		return &domain.InvalidError{Fields: bad}
	}
	return nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// Create adds a board of the actor (quota maxBd: 409). With Channel set it
// returns the default board of that channel, creating and linking it when
// the owner had deleted it (SPEC 2.2, 3.3); created reports which
// happened. Default boards never count toward maxBd. Viewers cannot own
// boards.
func (s *BoardService) Create(ctx context.Context, a domain.Actor, in BoardInput) (domain.Board, bool, error) {
	if !isUser(a) || a.Role == domain.RoleViewer {
		return domain.Board{}, false, ErrForbidden
	}
	if in.Channel < 0 {
		return domain.Board{}, false, domain.Invalid("channel", "invalid", "a channel id")
	}
	if err := validateBoard(in); err != nil {
		return domain.Board{}, false, err
	}
	now := s.now()
	bc := store.BoardCreate{UserID: a.UserID, Name: deref(in.Name), Desc: deref(in.Desc), Visibility: deref(in.Visibility),
		BgImage: deref(in.BgImage), ChartHeight: deref(in.ChartHeight), Now: now}
	if in.Channel != 0 {
		c, err := s.store.Channels().Get(ctx, in.Channel)
		if errors.Is(err, store.ErrNotFound) || err == nil && !canManageChannel(a, c) {
			return domain.Board{}, false, ErrNotFound
		}
		if err != nil {
			return domain.Board{}, false, err
		}
		bc.FirstTime, bc.AutoUntouched = true, true
		b, created, err := s.store.Boards().EnsureDefault(ctx, c.ID, bc)
		if errors.Is(err, store.ErrNotFound) {
			return domain.Board{}, false, ErrNotFound
		}
		if err == nil && created {
			s.log.Info("default board recreated", "board", b.ID, "channel", c.ID, "user", a.UserID)
			if b.Visibility == domain.VisibilityPublic {
				b, err = s.store.Boards().Update(ctx, b.ID, VisibilityPatch(b, b.Visibility, now))
			}
		}
		return b, created, err
	}
	u, err := s.store.Users().Get(ctx, a.UserID)
	if err != nil {
		return domain.Board{}, false, err
	}
	bc.MaxPerUser = s.settings.Settings().Int(config.KeyQuotaMaxBd)
	if u.MaxBd != nil {
		bc.MaxPerUser = *u.MaxBd
	}
	b, err := s.store.Boards().Create(ctx, bc)
	if err != nil {
		return domain.Board{}, false, err
	}
	s.log.Info("board created", "board", b.ID, "user", a.UserID)
	if b.Visibility == domain.VisibilityPublic {
		// Created public: it gets its view token now, as on every other
		// path that publishes a board (VisibilityPatch).
		if b, err = s.store.Boards().Update(ctx, b.ID, VisibilityPatch(b, b.Visibility, now)); err != nil {
			return domain.Board{}, false, err
		}
	}
	return b, true, nil
}

// Update merges the non-nil settings into a board the actor may change.
// The channel of a board cannot change.
func (s *BoardService) Update(ctx context.Context, a domain.Actor, id int64, in BoardInput) (domain.Board, error) {
	b, err := s.editable(ctx, a, id)
	if err != nil {
		return domain.Board{}, err
	}
	if in.Channel != 0 {
		return domain.Board{}, domain.Invalid("channel", "immutable", "the channel of a board cannot be changed")
	}
	if err := validateBoard(in); err != nil {
		return domain.Board{}, err
	}
	f := false
	now := s.now()
	p := store.BoardPatch{Name: in.Name, Desc: in.Desc, BgImage: in.BgImage, ChartHeight: in.ChartHeight,
		AutoUntouched: &f, Now: now}
	if in.Visibility != nil {
		// The view token follows the visibility like on the share page
		// (PUT /boards/{id}/share): issued when the board becomes public,
		// revoked when it stops being public.
		vp := VisibilityPatch(b, *in.Visibility, now)
		p.Visibility, p.ViewToken = vp.Visibility, vp.ViewToken
	}
	nb, err := s.store.Boards().Update(ctx, b.ID, p)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Board{}, ErrNotFound
	}
	if err == nil && in.Visibility != nil && *in.Visibility != b.Visibility {
		s.log.Info("board visibility changed", "board", b.ID, "visibility", string(*in.Visibility), "by", a.UserID)
	}
	return nb, err
}

// Delete removes a board the actor may change with its charts; a channel
// whose default board it was keeps no default board until one is created
// again (SPEC 2.2).
func (s *BoardService) Delete(ctx context.Context, a domain.Actor, id int64) error {
	b, err := s.editable(ctx, a, id)
	if err != nil {
		return err
	}
	err = s.store.Boards().Delete(ctx, b.ID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err == nil {
		s.log.Info("board deleted", "board", b.ID, "user", a.UserID)
	}
	return err
}

// checkTile validates a tile position (SPEC 2.7, 4.5): left 0..10, width
// 2..12, ending at column 12 at the latest, top 0..maxTileTop.
func checkTile(prefix string, left, top, width int) []domain.FieldError {
	var bad []domain.FieldError
	add := func(field, msg string) {
		bad = append(bad, domain.FieldError{Field: prefix + field, Code: "invalid", Message: msg})
	}
	if left < 0 || left > maxTileLeft {
		add("left", fmt.Sprintf("0..%d", maxTileLeft))
	}
	if top < 0 || top > maxTileTop {
		add("top", fmt.Sprintf("0..%d", maxTileTop))
	}
	switch {
	case width < minTileWidth || width > gridColumns:
		add("width", fmt.Sprintf("%d..%d columns", minTileWidth, gridColumns))
	case left+width > gridColumns && left >= 0:
		add("width", "the tile must end at column 12 at the latest")
	}
	return bad
}

// Layout applies one move or resize gesture to a board the actor may
// change: tile positions and widths and, when set, the board's chart
// height, in one transaction. Every tile must be a chart of the board.
func (s *BoardService) Layout(ctx context.Context, a domain.Actor, id int64, chartHeight *int, tiles []TileLayout) error {
	b, err := s.editable(ctx, a, id)
	if err != nil {
		return err
	}
	charts, err := s.store.Boards().Charts(ctx, b.ID)
	if err != nil {
		return err
	}
	onBoard := make(map[int64]bool, len(charts))
	for _, c := range charts {
		onBoard[c.ID] = true
	}
	var bad []domain.FieldError
	if chartHeight != nil && (*chartHeight < minChartHeight || *chartHeight > maxChartHeight) {
		bad = append(bad, domain.FieldError{Field: "chartHeight", Code: "invalid", Message: fmt.Sprintf("%d..%d grid units", minChartHeight, maxChartHeight)})
	}
	seen := map[int64]bool{}
	pos := make([]store.TilePos, 0, len(tiles))
	for i, t := range tiles {
		prefix := fmt.Sprintf("tiles/%d/", i)
		switch {
		case !onBoard[t.Chart]:
			bad = append(bad, domain.FieldError{Field: prefix + "chart", Code: "invalid", Message: "not a chart of this board"})
		case seen[t.Chart]:
			bad = append(bad, domain.FieldError{Field: prefix + "chart", Code: "duplicate", Message: "the chart is listed twice"})
		}
		seen[t.Chart] = true
		bad = append(bad, checkTile(prefix, t.Left, t.Top, t.Width)...)
		pos = append(pos, store.TilePos{Chart: t.Chart, Left: t.Left, Top: t.Top, Width: t.Width})
	}
	if len(bad) > 0 {
		return &domain.InvalidError{Fields: bad}
	}
	now := s.now()
	if err := s.touch(ctx, b, now, false); err != nil {
		return err
	}
	err = s.store.Boards().SetLayout(ctx, b.ID, chartHeight, pos, now)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound // a chart was deleted meanwhile
	}
	return err
}

// firstFree returns the first position (row by row, left to right) where
// a tile of width w fits without overlapping the board's tiles, all of
// height h; below every tile when no gap fits.
func firstFree(charts []domain.Chart, w, h int) (left, top int) {
	bottom := 0
	for _, c := range charts {
		bottom = max(bottom, c.Top+h)
	}
	for top := 0; top < bottom; top++ {
		for left := 0; left+w <= gridColumns; left++ {
			free := true
			for _, c := range charts {
				if left < c.Left+c.Width && c.Left < left+w && top < c.Top+h && c.Top < top+h {
					free = false
					break
				}
			}
			if free {
				return left, top
			}
		}
	}
	return 0, bottom
}

// chartType returns the type to store for a tile kind: a data tile needs
// one of the chart types of SPEC 4.7 (and the number tile); location and
// photo tiles have no chart type (the default is stored), so the request
// may leave it out or repeat the tile kind.
func chartType(info domain.InfoType, typ *string) (string, *domain.FieldError) {
	if info != domain.InfoData {
		if typ != nil && *typ != "" && *typ != string(info) {
			return "", &domain.FieldError{Field: "type", Code: "invalid", Message: "location and photo tiles have no chart type"}
		}
		return "", nil
	}
	t := "line"
	if typ != nil {
		t = *typ
	}
	if _, ok := dataChartTypes[t]; !ok {
		return "", &domain.FieldError{Field: "type", Code: "invalid", Message: "a chart type of SPEC 4.7"}
	}
	return t, nil
}

// chartChannel checks the channel of a tile: one of the board owner's
// channels (a board may mix them, SPEC 2.7) with a location for location
// tiles and a photo for photo tiles. Field errors do not tell a missing
// channel from another user's.
func (s *BoardService) chartChannel(ctx context.Context, b domain.Board, ch int64, info domain.InfoType) (*domain.FieldError, error) {
	c, err := s.store.Channels().Get(ctx, ch)
	if errors.Is(err, store.ErrNotFound) || err == nil && c.UserID != b.UserID {
		return &domain.FieldError{Field: "channel", Code: "invalid", Message: "one of the board owner's channels"}, nil
	}
	if err != nil {
		return nil, err
	}
	switch {
	case info == domain.InfoLoc && c.Lat == 0 && c.Lng == 0:
		return &domain.FieldError{Field: "channel", Code: "no_location", Message: "the channel has no location"}, nil
	case info == domain.InfoPhoto && c.PhotoID == "":
		return &domain.FieldError{Field: "channel", Code: "no_photo", Message: "the channel has no photo"}, nil
	}
	return nil, nil
}

// CreateChart adds a tile to a board the actor may change (quota
// maxCharts: 409). Without left and top it goes to the first free area;
// the default width is 4. The first chart added by hand ends the
// first-time state of a default board, so that no default charts are
// added to it later (SPEC 4.5).
func (s *BoardService) CreateChart(ctx context.Context, a domain.Actor, board int64, in ChartInput) (domain.Chart, error) {
	b, err := s.editable(ctx, a, board)
	if err != nil {
		return domain.Chart{}, err
	}
	var bad []domain.FieldError
	info := in.InfoType
	if info == "" {
		info = domain.InfoData
	}
	var typ string
	switch info {
	case domain.InfoData, domain.InfoLoc, domain.InfoPhoto:
		var fe *domain.FieldError
		if typ, fe = chartType(info, in.Type); fe != nil {
			bad = append(bad, *fe)
		}
	default:
		bad = append(bad, domain.FieldError{Field: "infotype", Code: "invalid", Message: "data, loc or photo"})
	}
	var ch int64
	if in.Channel == nil {
		bad = append(bad, domain.FieldError{Field: "channel", Code: "required", Message: "the channel of the tile"})
	} else {
		ch = *in.Channel
		fe, err := s.chartChannel(ctx, b, ch, info)
		if err != nil {
			return domain.Chart{}, err
		}
		if fe != nil {
			bad = append(bad, *fe)
		}
	}
	name := deref(in.Name)
	if msg := checkLine(name, maxChartName); msg != "" {
		bad = append(bad, domain.FieldError{Field: "name", Code: "invalid", Message: msg})
	}
	charts, err := s.store.Boards().Charts(ctx, b.ID)
	if err != nil {
		return domain.Chart{}, err
	}
	width := defaultTileWidth
	if in.Width != nil {
		width = *in.Width
	}
	var left, top int
	if in.Left == nil && in.Top == nil {
		left, top = firstFree(charts, min(max(width, minTileWidth), gridColumns), max(b.ChartHeight, minChartHeight))
	} else {
		left, top = deref(in.Left), deref(in.Top)
	}
	bad = append(bad, checkTile("", left, top, width)...)
	opts, optBad := normalizeOptions(in.Opts)
	bad = append(bad, optBad...)
	for i := 1; i <= 8; i++ {
		if _, ok := opts[fmt.Sprintf("d%d", i)]; !ok {
			opts[fmt.Sprintf("d%d", i)] = "none"
		}
	}
	if len(optBad) == 0 {
		bad = append(bad, validateOptions(opts, optionsCheck{infoType: info, typ: typ, all: true,
			maxRows: s.settings.Settings().Int(config.KeyReadMaxRows)})...)
	}
	if len(bad) > 0 {
		return domain.Chart{}, &domain.InvalidError{Fields: bad}
	}
	raw, err := json.Marshal(opts)
	if err != nil {
		return domain.Chart{}, err
	}
	now := s.now()
	c, err := s.store.Boards().CreateChart(ctx, store.ChartCreate{BoardID: b.ID, UserID: b.UserID, Channel: ch, InfoType: info,
		Type: typ, Name: name, Left: left, Top: top, Width: width, Opts: raw,
		MaxPerBoard: s.settings.Settings().Int(config.KeyQuotaMaxCharts), Now: now})
	if errors.Is(err, store.ErrNotFound) {
		return domain.Chart{}, ErrNotFound
	}
	if err != nil {
		return domain.Chart{}, err
	}
	if b.FirstTime {
		// No charts: this only clears the first-time flag.
		if _, err := s.store.Boards().GenerateDefaultCharts(ctx, b.ID, nil); err != nil {
			return domain.Chart{}, err
		}
	}
	return c, s.touch(ctx, b, now, true)
}

// chartOf loads a chart with the board it is on, for an actor who may
// change that board.
func (s *BoardService) chartOf(ctx context.Context, a domain.Actor, id int64) (domain.Chart, domain.Board, error) {
	c, err := s.store.Boards().Chart(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Chart{}, domain.Board{}, ErrNotFound
	}
	if err != nil {
		return domain.Chart{}, domain.Board{}, err
	}
	b, err := s.editable(ctx, a, c.BoardID)
	return c, b, err
}

// Chart returns a chart of a board the actor may read.
func (s *BoardService) Chart(ctx context.Context, a domain.Actor, id int64) (domain.Chart, error) {
	v, err := s.ChartView(ctx, a, id)
	return v.Chart, err
}

// ChartView returns a chart of a board the actor may read with its
// channel's name and field labels (for others than the board's owner and
// administrators only the labels of the charted fields).
func (s *BoardService) ChartView(ctx context.Context, a domain.Actor, id int64) (ChartView, error) {
	c, err := s.store.Boards().Chart(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return ChartView{}, ErrNotFound
	}
	if err != nil {
		return ChartView{}, err
	}
	b, err := s.board(ctx, a, c.BoardID)
	if err != nil {
		return ChartView{}, err
	}
	v := ChartView{Chart: c}
	ch, err := s.store.Channels().Get(ctx, c.Channel)
	switch {
	case errors.Is(err, store.ErrNotFound):
		v.ChannelMissing = true
	case err != nil:
		return ChartView{}, err
	default:
		v.ChannelName, v.Fields = ch.Name, ch.Fields
		// Others than the owner and administrators see only the charted
		// field names, as in ChartViews.
		if !ownsOrAdmin(a, b) {
			v.Fields = viewerFieldNames(c, ch.Fields)
		}
	}
	return v, nil
}

// UpdateChart merges the non-nil members into a chart of a board the actor
// may change (SPEC 3: PATCH merges; the option object is merged member by
// member). The tile kind is fixed at creation.
func (s *BoardService) UpdateChart(ctx context.Context, a domain.Actor, id int64, in ChartInput) (domain.Chart, error) {
	c, b, err := s.chartOf(ctx, a, id)
	if err != nil {
		return domain.Chart{}, err
	}
	var bad []domain.FieldError
	if in.InfoType != "" && in.InfoType != c.InfoType {
		bad = append(bad, domain.FieldError{Field: "infotype", Code: "immutable", Message: "the kind of a tile cannot be changed"})
	}
	now := s.now()
	p := store.ChartPatch{Now: now, Name: in.Name, Left: in.Left, Top: in.Top, Width: in.Width}
	typ, typeChanged := c.Type, false
	if in.Type != nil {
		t, fe := chartType(c.InfoType, in.Type)
		switch {
		case fe != nil:
			bad = append(bad, *fe)
		case c.InfoType == domain.InfoData && t != c.Type:
			typ, typeChanged = t, true
			p.Type = &typ
		}
	}
	if in.Channel != nil && *in.Channel != c.Channel {
		fe, err := s.chartChannel(ctx, b, *in.Channel, c.InfoType)
		if err != nil {
			return domain.Chart{}, err
		}
		if fe != nil {
			bad = append(bad, *fe)
		}
		p.Channel = in.Channel
	}
	if in.Name != nil {
		if msg := checkLine(*in.Name, maxChartName); msg != "" {
			bad = append(bad, domain.FieldError{Field: "name", Code: "invalid", Message: msg})
		}
	}
	if in.Left != nil || in.Top != nil || in.Width != nil {
		left, top, width := c.Left, c.Top, c.Width
		if in.Left != nil {
			left = *in.Left
		}
		if in.Top != nil {
			top = *in.Top
		}
		if in.Width != nil {
			width = *in.Width
		}
		bad = append(bad, checkTile("", left, top, width)...)
	}
	if in.Opts != nil || typeChanged {
		merged := map[string]any{}
		if len(c.Opts) > 0 {
			_ = json.Unmarshal(c.Opts, &merged) // a stored non-object reads as empty
		}
		if merged == nil {
			merged = map[string]any{}
		}
		norm, optBad := normalizeOptions(in.Opts)
		bad = append(bad, optBad...)
		for k, v := range norm {
			merged[k] = v
		}
		if len(optBad) == 0 {
			bad = append(bad, validateOptions(merged, optionsCheck{infoType: c.InfoType, typ: typ, all: typeChanged,
				input: in.Opts, maxRows: s.settings.Settings().Int(config.KeyReadMaxRows)})...)
		}
		if in.Opts != nil {
			if p.Opts, err = json.Marshal(merged); err != nil {
				return domain.Chart{}, err
			}
		}
	}
	if len(bad) > 0 {
		return domain.Chart{}, &domain.InvalidError{Fields: bad}
	}
	c, err = s.store.Boards().UpdateChart(ctx, c.ID, p)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Chart{}, ErrNotFound
	}
	if err != nil {
		return domain.Chart{}, err
	}
	return c, s.touch(ctx, b, now, true)
}

// DeleteChart removes a chart of a board the actor may change.
func (s *BoardService) DeleteChart(ctx context.Context, a domain.Actor, id int64) error {
	c, b, err := s.chartOf(ctx, a, id)
	if err != nil {
		return err
	}
	err = s.store.Boards().DeleteChart(ctx, c.ID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return s.touch(ctx, b, s.now(), true)
}
