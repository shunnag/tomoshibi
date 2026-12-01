// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Text limits of SPEC 5.1 (characters, i.e. Unicode code points).
const (
	maxChannelName = 80
	maxChannelDesc = 256
	maxFieldName   = 80
	maxPhotoURL    = 2048
)

// ChannelService implements Channels over a store for the native API
// (SPEC 2.2, 5.1). Every method checks the actor: owners and
// administrators manage a channel; anyone else gets ErrNotFound, so that
// channel ids of other users cannot be probed.
type ChannelService struct {
	store    store.Store
	settings SettingsSource
	clock    Clock
	log      *slog.Logger
}

var _ Channels = (*ChannelService)(nil)

// NewChannels returns the channel service.
func NewChannels(st store.Store, settings SettingsSource, clock Clock, log *slog.Logger) *ChannelService {
	if log == nil {
		log = slog.Default()
	}
	return &ChannelService{store: st, settings: settings, clock: clock, log: log}
}

// isUser reports whether a is a logged-in account (full session).
func isUser(a domain.Actor) bool { return a.UserID != 0 && a.Session == domain.SessionFull }

// canManageChannel reports whether a may read the channel's settings and
// data as its manager (owner or administrator); changes need
// canChangeChannel as well.
func canManageChannel(a domain.Actor, c domain.Channel) bool {
	return isUser(a) && (a.UserID == c.UserID || a.Role == domain.RoleAdmin)
}

// canChangeChannel reports whether a may change the channel, its keys and
// data: a manager that is not a read-only viewer account (DESIGN 11.2;
// an account demoted to viewer keeps reading what it owns).
func canChangeChannel(a domain.Actor, c domain.Channel) bool {
	return canManageChannel(a, c) && a.Role != domain.RoleViewer
}

// newKey returns a generated write or read key: 16 lower-case hex
// characters from the OS random source (DESIGN 7).
func newKey() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+)
	return hex.EncodeToString(b)
}

// List returns the actor's own channels in id order.
func (s *ChannelService) List(ctx context.Context, a domain.Actor) ([]domain.ChannelView, error) {
	if !isUser(a) {
		return nil, ErrForbidden
	}
	chs, err := s.store.Channels().ListByUser(ctx, a.UserID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ChannelView, 0, len(chs))
	for _, c := range chs {
		v, err := s.view(ctx, c)
		if errors.Is(err, store.ErrNotFound) {
			continue // deleted meanwhile
		}
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// view assembles the derived members of a channel.
func (s *ChannelService) view(ctx context.Context, c domain.Channel) (domain.ChannelView, error) {
	st, err := s.store.Channels().State(ctx, c.ID)
	if err != nil {
		return domain.ChannelView{}, err
	}
	charts, err := s.store.Boards().CountChartsByChannel(ctx, c.ID)
	if err != nil {
		return domain.ChannelView{}, err
	}
	v := domain.ChannelView{Channel: c, State: st, Charts: charts}
	loc := instanceZone(s.settings.Settings(), s.log)
	if st.Day == s.clock.Now().In(loc).Format("2006-01-02") {
		v.DataPerDay = st.DayCount
	}
	return v, nil
}

// Create allocates a channel with generated keys and its default board in
// one transaction (SPEC 2.2); the board quota never makes it fail. Viewers
// cannot own channels.
func (s *ChannelService) Create(ctx context.Context, a domain.Actor, in ChannelInput) (domain.ChannelView, error) {
	if !isUser(a) || a.Role == domain.RoleViewer {
		return domain.ChannelView{}, ErrForbidden
	}
	if err := s.validate(a, in); err != nil {
		return domain.ChannelView{}, err
	}
	u, err := s.store.Users().Get(ctx, a.UserID)
	if err != nil {
		return domain.ChannelView{}, err
	}
	set := s.settings.Settings()
	maxCh := set.Int(config.KeyQuotaMaxCh)
	if u.MaxCh != nil {
		maxCh = *u.MaxCh
	}
	now := s.clock.Now().UTC().Truncate(time.Millisecond)
	cc := store.ChannelCreate{UserID: a.UserID, WriteKey: newKey(), ReadKey: newKey(), Fields: in.Fields,
		MaxPerUser: maxCh, Now: now,
		DefaultBoard: &store.BoardCreate{FirstTime: true, AutoUntouched: true, Now: now}}
	if in.Name != nil {
		cc.Name = *in.Name
	}
	if in.Desc != nil {
		cc.Desc = *in.Desc
	}
	if in.Public != nil {
		cc.Public = *in.Public
	}
	if in.CreatedZone != nil {
		cc.CreatedZone = *in.CreatedZone
	}
	c, _, err := s.store.Channels().Create(ctx, cc)
	if err != nil {
		return domain.ChannelView{}, err
	}
	// Members that ChannelCreate does not carry are applied right after.
	rest := ChannelInput{Thresh: in.Thresh, ShowLocation: in.ShowLocation, Lat: in.Lat, Lng: in.Lng, PhotoID: in.PhotoID,
		MinIntervalMs: in.MinIntervalMs, DailyCap: in.DailyCap, RetentionDays: in.RetentionDays}
	if rest != (ChannelInput{}) {
		if c, err = s.store.Channels().Update(ctx, c.ID, s.patch(rest, now)); err != nil {
			return domain.ChannelView{}, err
		}
	}
	s.log.Info("channel created", "channel", c.ID, "user", a.UserID)
	return s.view(ctx, c)
}

// Get returns a channel the actor manages.
func (s *ChannelService) Get(ctx context.Context, a domain.Actor, ch int64) (domain.ChannelView, error) {
	c, err := s.channel(ctx, a, ch)
	if err != nil {
		return domain.ChannelView{}, err
	}
	return s.view(ctx, c)
}

// channel loads a channel the actor manages; ErrNotFound otherwise.
func (s *ChannelService) channel(ctx context.Context, a domain.Actor, ch int64) (domain.Channel, error) {
	c, err := s.store.Channels().Get(ctx, ch)
	if errors.Is(err, store.ErrNotFound) || err == nil && !canManageChannel(a, c) {
		return domain.Channel{}, ErrNotFound
	}
	return c, err
}

// writable loads a channel the actor may change: ErrNotFound when the
// actor does not manage it, ErrForbidden for a viewer that does.
func (s *ChannelService) writable(ctx context.Context, a domain.Actor, ch int64) (domain.Channel, error) {
	return changeable(ctx, s.store, a, ch)
}

// changeable loads a channel the actor may change (see writable).
func changeable(ctx context.Context, st store.Store, a domain.Actor, ch int64) (domain.Channel, error) {
	c, err := st.Channels().Get(ctx, ch)
	if errors.Is(err, store.ErrNotFound) || err == nil && !canManageChannel(a, c) {
		return domain.Channel{}, ErrNotFound
	}
	if err != nil {
		return domain.Channel{}, err
	}
	if !canChangeChannel(a, c) {
		return domain.Channel{}, ErrForbidden
	}
	return c, nil
}

// Update merges the non-nil members of in (SPEC 3: PATCH merges).
func (s *ChannelService) Update(ctx context.Context, a domain.Actor, ch int64, in ChannelInput) (domain.ChannelView, error) {
	if _, err := s.writable(ctx, a, ch); err != nil {
		return domain.ChannelView{}, err
	}
	if err := s.validate(a, in); err != nil {
		return domain.ChannelView{}, err
	}
	now := s.clock.Now().UTC().Truncate(time.Millisecond)
	p := s.patch(in, now)
	p.Name, p.Desc, p.Fields, p.Public, p.CreatedZone = in.Name, in.Desc, in.Fields, in.Public, in.CreatedZone
	c, err := s.store.Channels().Update(ctx, ch, p)
	if errors.Is(err, store.ErrNotFound) {
		return domain.ChannelView{}, ErrNotFound
	}
	if err != nil {
		return domain.ChannelView{}, err
	}
	return s.view(ctx, c)
}

// patch maps the members that both Create and Update apply through
// Channels.Update.
func (s *ChannelService) patch(in ChannelInput, now time.Time) store.ChannelPatch {
	return store.ChannelPatch{Thresh: in.Thresh, ShowLocation: in.ShowLocation, Lat: in.Lat, Lng: in.Lng, PhotoID: in.PhotoID,
		MinIntervalMs: in.MinIntervalMs, DailyCap: in.DailyCap, RetentionDays: in.RetentionDays, Now: now}
}

// validate checks lengths and formats of SPEC 2.2 and 5.1; the limit
// overrides are for administrators only.
func (s *ChannelService) validate(a domain.Actor, in ChannelInput) error {
	if (in.MinIntervalMs != nil || in.DailyCap != nil || in.RetentionDays != nil) && a.Role != domain.RoleAdmin {
		return ErrForbidden
	}
	var bad []domain.FieldError
	add := func(field, code, msg string) {
		bad = append(bad, domain.FieldError{Field: field, Code: code, Message: msg})
	}
	if in.Name != nil {
		if msg := checkLine(*in.Name, maxChannelName); msg != "" {
			add("name", "invalid", msg)
		}
	}
	if in.Desc != nil {
		if msg := checkText(*in.Desc, maxChannelDesc); msg != "" {
			add("description", "invalid", msg)
		}
	}
	if in.Fields != nil {
		for i, f := range in.Fields {
			if msg := checkLine(f.Name, maxFieldName); msg != "" {
				add(fmt.Sprintf("fields/%d/name", i), "invalid", msg)
			}
			if !validColor(f.Color) {
				add(fmt.Sprintf("fields/%d/color", i), "invalid", "a palette index \"1\"..\"12\"")
			}
		}
	}
	if in.Thresh != nil {
		for k, v := range *in.Thresh {
			if fieldNumber(k) == 0 {
				add("thresholds", "invalid", "keys are d1..d8")
			} else if math.IsNaN(v) || math.IsInf(v, 0) {
				add("thresholds/"+k, "invalid", "a finite number")
			}
		}
	}
	if (in.Lat == nil) != (in.Lng == nil) {
		add("location", "invalid", "both coordinates or none")
	} else if in.Lat != nil && (math.IsNaN(*in.Lat) || math.IsNaN(*in.Lng) || math.Abs(*in.Lat) > 90 || math.Abs(*in.Lng) > 180) {
		add("location", "invalid", "[lng, lat] with lat in -90..90 and lng in -180..180")
	}
	if in.PhotoID != nil && *in.PhotoID != "" && !validHTTPSURL(*in.PhotoID) {
		add("photo", "invalid", "an https URL")
	}
	if in.CreatedZone != nil {
		switch *in.CreatedZone {
		case domain.ZoneAuto, domain.ZoneLocal, domain.ZoneUTC:
		default:
			add("createdZone", "invalid", "auto, local or utc")
		}
	}
	for name, v := range map[string]*int64{"limits/minIntervalMs": in.MinIntervalMs, "limits/dailyCap": in.DailyCap, "limits/retentionDays": in.RetentionDays} {
		if v != nil && *v < -1 {
			add(name, "invalid", "0 or more (or null for the instance value)")
		}
	}
	if len(bad) > 0 {
		return &domain.InvalidError{Fields: bad}
	}
	return nil
}

// checkLine validates a one-line name: valid UTF-8, no control
// characters, at most max characters.
func checkLine(s string, max int) string {
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "control characters are not allowed"
	}
	return checkText(s, max)
}

// checkText validates free text (line breaks allowed).
func checkText(s string, max int) string {
	if !utf8.ValidString(s) {
		return "not valid UTF-8"
	}
	if strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) >= 0 {
		return "control characters are not allowed"
	}
	if n := utf8.RuneCountInString(s); n > max {
		return fmt.Sprintf("at most %d characters", max)
	}
	return ""
}

// validColor reports whether c is a field palette index "1".."12".
func validColor(c string) bool {
	switch c {
	case "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12":
		return true
	}
	return false
}

// fieldNumber returns N for "dN" (1..8), else 0.
func fieldNumber(k string) int {
	if len(k) == 2 && k[0] == 'd' && k[1] >= '1' && k[1] <= '8' {
		return int(k[1] - '0')
	}
	return 0
}

// validHTTPSURL accepts an absolute https URL without spaces (SPEC S-11:
// pasted markup is never stored).
func validHTTPSURL(s string) bool {
	if len(s) > maxPhotoURL || strings.ContainsAny(s, " \t\r\n<>\"") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

// Diagnostics is implemented by a later M2 work package.
func (s *ChannelService) Diagnostics(context.Context, domain.Actor, int64) (Diagnostics, error) {
	return Diagnostics{}, ErrNotImplemented
}

// Import is implemented by a later M2 work package (admin import).
func (s *ChannelService) Import(context.Context, domain.Actor, ChannelImport) (domain.ChannelView, error) {
	return domain.ChannelView{}, ErrNotImplemented
}
