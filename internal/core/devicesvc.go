// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat/tsparse"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/limit"
	"github.com/shunnag/tomoshibi/internal/store"
)

// DeviceService implements Device over a store (SPEC 1.3-1.10).
//
// Rejected requests are counted in memory (rejected) and written by
// FlushRejected, which the owner of the service calls periodically and at
// shutdown (SPEC A5). Accepted ingests raise the gallery score of the
// channel's boards at most once per ScoreInterval (scored: channel id ->
// arrival in epoch ms of the last update; one entry per channel that
// received data).
type DeviceService struct {
	store    store.Store
	settings SettingsSource
	log      *slog.Logger
	locs     sync.Map // time zone name -> *time.Location

	rejected    rejectCounts
	scoreMu     sync.Mutex
	scored      map[int64]int64
	largeReads  limit.Budget  // concurrent large reads (read.concurrent_large_reads)
	lowDisk     func() bool   // disk guard (SetDiskGuard); nil = none
	failedKeys  limit.Buckets // wrong keys per client and channel (ingest.failed_key_throttle)
	refusedKeys refusedKeys   // recent wrong credentials per client and channel
	keyWarn     limit.Sampler // repeated wrong keys, logged per client and channel
}

// SetDiskGuard installs the disk guard: while low reports true, ingest
// requests with a valid write key answer InsufficientStorage (507) and
// store nothing; reads, annotations and deletes keep working. Call it
// before the service is used.
func (d *DeviceService) SetDiskGuard(low func() bool) { d.lowDisk = low }

var _ Device = (*DeviceService)(nil)

// NewDevice returns the Device service. settings supplies the runtime
// settings of every call (limits, row caps, zones, compatibility switches).
func NewDevice(st store.Store, settings SettingsSource, log *slog.Logger) *DeviceService {
	if log == nil {
		log = slog.Default()
	}
	return &DeviceService{store: st, settings: settings, log: log, scored: map[int64]int64{}}
}

// location returns the instance time zone. An unknown zone name falls back
// to JST for the default name and to UTC otherwise, and is logged once.
func (d *DeviceService) location(s config.Snapshot) *time.Location {
	name := s.String(config.KeyInstanceTimezone)
	if v, ok := d.locs.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		d.log.Warn("unknown instance time zone; using a fixed offset", "zone", name, "err", err)
		loc = time.UTC
		if name == "Asia/Tokyo" {
			loc = time.FixedZone("JST", 9*3600)
		}
	}
	d.locs.Store(name, loc)
	return loc
}

// dayOf is the instance-zone calendar date of t (day counter, C-16).
func dayOf(t time.Time, loc *time.Location) string { return t.In(loc).Format("2006-01-02") }

// effective returns the per-channel override or the instance value.
func effective(override *int64, instance int64) int64 {
	if override != nil {
		return *override
	}
	return instance
}

// keyEqual compares a presented key with a stored one in constant time. An
// empty stored key never matches.
func keyEqual(presented, stored string) bool {
	if stored == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(presented), []byte(stored)) == 1
}

// paramMatches applies SPEC T12 to a key parameter: the raw value first,
// then the percent-decoded one; an empty value counts as missing.
func paramMatches(p Param, stored string) bool {
	if !p.Present || p.Raw == "" {
		return false
	}
	if keyEqual(p.Raw, stored) {
		return true
	}
	return p.Value != p.Raw && keyEqual(p.Value, stored)
}

// candidates returns the distinct non-empty forms of a key parameter, raw
// first.
func candidates(p Param) []string {
	if !p.Present || p.Raw == "" {
		return nil
	}
	if p.Value == p.Raw || p.Value == "" {
		return []string{p.Raw}
	}
	return []string{p.Raw, p.Value}
}

// userByKey finds the active account owning a user key (raw, then decoded).
func (d *DeviceService) userByKey(ctx context.Context, p Param) (domain.User, bool, error) {
	for _, k := range candidates(p) {
		u, err := d.store.Users().ByUserKey(ctx, k)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return domain.User{}, false, err
		}
		if !keyEqual(k, u.UserKey) { // the store confirms too; never trust an index alone
			continue
		}
		if u.State == domain.UserDisabled {
			return domain.User{}, false, nil
		}
		return u, true, nil
	}
	return domain.User{}, false, nil
}

// canManage reports whether u owns channel ch or is an administrator.
func canManage(u domain.User, ch domain.Channel) bool {
	return u.ID == ch.UserID || u.Role == domain.RoleAdmin
}

// countRejected counts a rejection for the channel's diagnostics in memory
// until the next FlushRejected (SPEC A5).
func (d *DeviceService) countRejected(ch int64, reason string) {
	d.rejected.add(ch, reason, 1)
}

// channel loads a channel; found is false for an unknown id.
func (d *DeviceService) channel(ctx context.Context, id int64) (domain.Channel, bool, error) {
	ch, err := d.store.Channels().Get(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return ch, false, nil
	}
	return ch, err == nil, err
}

// trimASCII removes leading and trailing ASCII whitespace.
func trimASCII(s string) string {
	return strings.Trim(s, " \t\r\n\v\f")
}

// resolveCreated applies C1-C11 to one raw created member; ok is false when
// the value was unusable and the arrival time was taken instead (C9).
func resolveCreated(c CreatedInput, r tsparse.Rules, arrival int64) (ms int64, ok bool) {
	switch c.Kind {
	case CreatedAbsent:
		return arrival, true
	case CreatedNumber:
		v, err := tsparse.FromNumber(c.Num, c.Seconds)
		if err != nil {
			return arrival, false
		}
		return v, true
	case CreatedString:
		s := trimASCII(c.Str)
		if s == "" {
			return arrival, true
		}
		v, err := tsparse.FromString(s, c.Seconds, r)
		if err != nil {
			return arrival, false
		}
		return v, true
	}
	return arrival, false
}

// Ingest implements Device (SPEC 1.3-1.6, evaluation order I7 after the
// body checks done by compat).
func (d *DeviceService) Ingest(ctx context.Context, r IngestRequest) (IngestResult, error) {
	digest := writeKeyDigest(r.WriteKey)
	if d.throttled(r.Source, r.Channel, digest, r.Received) {
		return IngestResult{Outcome: Forbidden}, nil
	}
	ch, found, err := d.channel(ctx, r.Channel)
	if err != nil {
		return IngestResult{}, err
	}
	if !found {
		return IngestResult{Outcome: NotFound}, nil
	}
	if r.WriteKey == nil || !keyEqual(*r.WriteKey, ch.WriteKey) {
		d.countRejected(ch.ID, "bad_key")
		d.keyFailed(r.Source, ch.ID, digest, r.Received)
		return IngestResult{Outcome: Forbidden}, nil
	}
	if d.lowDisk != nil && d.lowDisk() {
		return IngestResult{Outcome: InsufficientStorage}, nil
	}
	s := d.settings.Settings()
	loc := d.location(s)
	day := dayOf(r.Received, loc)
	minInterval := effective(ch.MinIntervalMs, s.Int(config.KeyIngestMinIntervalMs))
	dailyCap := effective(ch.DailyCap, s.Int(config.KeyIngestDailyCap))
	rules := tsparse.RulesFor(loc, string(ch.CreatedZone), s.String(config.KeyCompatZonelessT))
	arrival := r.Received.UnixMilli()
	inPoints := r.Points
	if r.Decode != nil {
		inPoints = r.Decode()
	}
	pts := make([]domain.Point, len(inPoints))
	var bad int64
	for i, in := range inPoints {
		p := domain.Point{Has: in.Has, HasLoc: in.HasLoc, Cmnt: in.Cmnt}
		for f := 0; f < 8; f++ {
			if in.Has&(1<<uint(f)) != 0 {
				p.D[f] = in.D[f]
			}
		}
		if in.HasLoc {
			p.Lat, p.Lng = in.Lat, in.Lng
		}
		var ok bool
		if p.Created, ok = resolveCreated(in.Created, rules, arrival); !ok {
			bad++
		}
		pts[i] = p
	}
	if res, ok := d.limited(ctx, ch.ID, arrival, day, minInterval, dailyCap, len(pts), bad); ok {
		return res, nil
	}
	out, err := d.store.Points().Ingest(ctx, store.IngestBatch{
		Channel:       ch.ID,
		Points:        pts,
		Now:           arrival,
		Day:           day,
		DailyCap:      dailyCap,
		MinIntervalMs: minInterval,
		BadCreated:    bad,
	})
	if errors.Is(err, store.ErrNotFound) { // deleted meanwhile
		return IngestResult{Outcome: NotFound}, nil
	}
	if err != nil {
		return IngestResult{}, err
	}
	res := IngestResult{Outcome: OK, Stored: out.Stored, Dropped: out.Dropped}
	switch {
	case out.TooFast:
		res.Outcome = TooFast
		d.countRejected(ch.ID, "too_fast")
	case out.CapReached:
		res.Outcome = DailyCap
		d.countRejected(ch.ID, "daily_cap")
	}
	if out.Stored > 0 {
		d.touchScore(ctx, ch.ID, r.Received)
	}
	return res, nil
}

// limited answers, without queueing a store write, an ingest request that
// the channel's minimum interval or daily cap rejects (SPEC 1.6, A5): it
// takes the decision Points.Ingest would take on the committed channel
// state, which only moves towards rejecting (lastpost and the day counter
// grow). Requests it lets through, and every request when it cannot read
// the state, go to Points.Ingest, which decides atomically. A request
// carrying unparseable created values is left to Points.Ingest, which adds
// them to the diagnostics counter.
func (d *DeviceService) limited(ctx context.Context, ch, now int64, day string, minInterval, dailyCap int64, points int, bad int64) (IngestResult, bool) {
	if minInterval <= 0 && (dailyCap <= 0 || points == 0 || bad > 0) {
		return IngestResult{}, false
	}
	st, err := d.store.Channels().State(ctx, ch)
	if err != nil {
		return IngestResult{}, false
	}
	if minInterval > 0 && st.LastPost != 0 && now-st.LastPost < minInterval {
		d.countRejected(ch, "too_fast")
		return IngestResult{Outcome: TooFast}, true
	}
	if dailyCap > 0 && points > 0 && bad == 0 && st.Day == day && st.DayCount >= dailyCap {
		d.countRejected(ch, "daily_cap")
		return IngestResult{Outcome: DailyCap, Dropped: points}, true
	}
	return IngestResult{}, false
}

// Annotate implements Device (SPEC 1.9). A created value that is absent or
// unparseable matches no point: 200 without change.
func (d *DeviceService) Annotate(ctx context.Context, r AnnotateRequest) (AnnotateResult, error) {
	digest := writeKeyDigest(r.WriteKey)
	if d.throttled(r.Source, r.Channel, digest, r.Received) {
		return AnnotateResult{Outcome: Forbidden}, nil
	}
	ch, found, err := d.channel(ctx, r.Channel)
	if err != nil {
		return AnnotateResult{}, err
	}
	if !found {
		return AnnotateResult{Outcome: NotFound}, nil
	}
	if r.WriteKey == nil || !keyEqual(*r.WriteKey, ch.WriteKey) {
		d.countRejected(ch.ID, "bad_key")
		d.keyFailed(r.Source, ch.ID, digest, r.Received)
		return AnnotateResult{Outcome: Forbidden}, nil
	}
	if r.Created.Kind == CreatedAbsent || (r.Cmnt == nil && r.Hide == nil) {
		return AnnotateResult{Outcome: OK}, nil
	}
	s := d.settings.Settings()
	rules := tsparse.RulesFor(d.location(s), string(ch.CreatedZone), s.String(config.KeyCompatZonelessT))
	created, ok := resolveCreated(r.Created, rules, r.Received.UnixMilli())
	if !ok {
		return AnnotateResult{Outcome: OK}, nil
	}
	updated, err := d.store.Points().Annotate(ctx, ch.ID, created, store.Annotation{Cmnt: r.Cmnt, Hide: r.Hide})
	if err != nil {
		return AnnotateResult{}, err
	}
	return AnnotateResult{Outcome: OK, Updated: updated}, nil
}

// authorize applies the read authorisation of SPEC 1.7: any valid
// credential grants access; owner reports the owner level (condition 2).
func (d *DeviceService) authorize(ctx context.Context, ch domain.Channel, c Credentials, s config.Snapshot) (allowed, owner bool, err error) {
	u, ok, err := d.userByKey(ctx, c.UserKey)
	if err != nil {
		return false, false, err
	}
	if ok && canManage(u, ch) {
		return true, true, nil // condition 2
	}
	if paramMatches(c.ReadKey, ch.ReadKey) {
		return true, false, nil // condition 1
	}
	if ch.Public {
		return true, false, nil // condition 3
	}
	if !s.Bool(config.KeyPublicBoards) {
		return false, false, nil
	}
	if s.Bool(config.KeyCompatPublicBoardChannel) {
		on, err := d.store.Boards().ChannelOnPublicBoard(ctx, ch.ID)
		if err != nil {
			return false, false, err
		}
		if on {
			return true, false, nil // condition 3, compat option
		}
	}
	for _, token := range candidates(c.ReadKey) { // condition 4: board view token
		b, err := d.store.Boards().ByViewToken(ctx, token)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return false, false, err
		}
		if b.Visibility != domain.VisibilityPublic || !keyEqual(token, b.ViewToken) {
			continue
		}
		charts, err := d.store.Boards().ChartsChannel(ctx, b.ID, ch.ID)
		if err != nil {
			return false, false, err
		}
		if charts {
			return true, false, nil
		}
	}
	return false, false, nil
}

// Read implements Device (SPEC 1.7).
func (d *DeviceService) Read(ctx context.Context, r ReadRequest) (ReadResult, error) {
	digest := credentialDigest("read", r.Creds.ReadKey, r.Creds.UserKey)
	if d.throttled(r.Source, r.Channel, digest, r.Received) {
		return ReadResult{Outcome: Forbidden}, nil
	}
	ch, found, err := d.channel(ctx, r.Channel)
	if err != nil {
		return ReadResult{}, err
	}
	if !found {
		return ReadResult{Outcome: NotFound}, nil
	}
	s := d.settings.Settings()
	allowed, _, err := d.authorize(ctx, ch, r.Creds, s)
	if err != nil {
		return ReadResult{}, err
	}
	if !allowed {
		d.keyFailed(r.Source, ch.ID, digest, r.Received)
		return ReadResult{Outcome: Forbidden}, nil
	}
	q := d.selection(ch, r, s)
	if q.Limit <= 0 || q.Limit > int(s.Int(config.KeyReadMaxRows)) {
		// A large read (day, range, days, open range: up to
		// read.max_rows_range rows): at most read.concurrent_large_reads
		// run at a time; the others wait while their context lasts.
		release, err := d.largeReads.Acquire(ctx, 1, s.Int(config.KeyReadConcurrentLargeReads))
		if err != nil {
			return ReadResult{}, err
		}
		defer release()
	}
	if r.Each != nil {
		if err := d.store.Points().Each(ctx, q, r.Each); err != nil {
			return ReadResult{}, err
		}
		return ReadResult{Outcome: OK}, nil
	}
	rows, err := d.store.Points().Query(ctx, q)
	if err != nil {
		return ReadResult{}, err
	}
	return ReadResult{Outcome: OK, Points: rows}, nil
}

// value returns a selection parameter's value, trimmed; "" when absent.
func value(p Param) string {
	if !p.Present {
		return ""
	}
	return trimASCII(p.Value)
}

// selection turns the selection parameters into a query, in the precedence
// of SPEC 1.7: day, range, days, open range, latest, none. A parameter whose
// value cannot be parsed counts as absent.
func (d *DeviceService) selection(ch domain.Channel, r ReadRequest, s config.Snapshot) store.PointQuery {
	loc := d.location(s)
	maxRows := int(s.Int(config.KeyReadMaxRows))
	maxRange := int(s.Int(config.KeyReadMaxRowsRange))
	q := store.PointQuery{Channel: ch.ID, From: math.MinInt64, To: math.MaxInt64}

	// day: an instance-zone calendar day; n and skip are ignored.
	if v := value(r.Date); v != "" {
		if from, to, err := tsparse.Day(v, loc); err == nil {
			q.From, q.To, q.Limit = from, to-1, maxRange
			return q
		}
	}
	rules := tsparse.RulesFor(loc, string(ch.CreatedZone), s.String(config.KeyCompatZonelessT))
	startV, endV := value(r.Start), value(r.End)
	start, startOK := bound(startV, rules)
	end, endOK := bound(endV, rules)
	n, nOK := intParam(r.N)

	// range: both bounds inclusive.
	if startOK && endOK {
		q.From, q.To, q.Limit = start, end, maxRange
		return q
	}
	// days: a date-only start without end covers n instance-zone days.
	if startV != "" && endV == "" && !tsparse.HasTime(startV) {
		if from, _, err := tsparse.Day(startV, loc); err == nil {
			days := 1
			if nOK {
				days = min(max(n, 1), 366)
			}
			last := time.UnixMilli(from).In(loc).AddDate(0, 0, days-1).Format("2006-01-02")
			if _, to, err := tsparse.Day(last, loc); err == nil {
				q.From, q.To, q.Limit = from, to-1, maxRange
				return q
			}
		}
	}
	capN := func() int {
		if !nOK || n <= 0 || n > maxRows {
			return maxRows
		}
		return n
	}
	skip := 0
	if v, ok := intParam(r.Skip); ok && v > 0 {
		skip = v
	}
	// open range: the missing end is now, the missing start the beginning;
	// n (when given) limits to the newest n of the range.
	if startOK || endOK {
		if startOK {
			q.From, q.To = start, r.Received.UnixMilli()
		} else {
			q.To = end
		}
		q.Limit = maxRange
		if nOK {
			q.Limit, q.Skip = capN(), skip
		}
		return q
	}
	// latest, and none (= the row cap): skip the newest skip rows, then n.
	q.Limit, q.Skip = capN(), skip
	return q
}

// bound parses a start or end value with the channel's zone rules.
func bound(v string, r tsparse.Rules) (int64, bool) {
	if v == "" {
		return 0, false
	}
	ms, err := tsparse.FromString(v, false, r)
	return ms, err == nil
}

// intParam parses an integer parameter (n, skip); ok is false when absent
// or not an integer.
func intParam(p Param) (int, bool) {
	v := value(p)
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		f, ferr := strconv.ParseFloat(v, 64)
		if ferr != nil || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) || math.Abs(f) > math.MaxInt32 {
			return 0, false
		}
		n = int(f)
	}
	return n, true
}

// view assembles the channel object data; monitors only at owner level.
func (d *DeviceService) view(ctx context.Context, ch domain.Channel, owner bool, received time.Time, loc *time.Location) (domain.ChannelView, error) {
	st, err := d.store.Channels().State(ctx, ch.ID)
	if err != nil {
		return domain.ChannelView{}, err
	}
	charts, err := d.store.Boards().CountChartsByChannel(ctx, ch.ID)
	if err != nil {
		return domain.ChannelView{}, err
	}
	v := domain.ChannelView{Channel: ch, State: st, Charts: charts}
	if st.Day == dayOf(received, loc) {
		v.DataPerDay = st.DayCount
	}
	if !owner {
		return v, nil
	}
	alive, err := d.store.Monitors().Alive(ctx, ch.ID)
	switch {
	case err == nil:
		v.Alive = &alive
	case !errors.Is(err, store.ErrNotFound):
		return domain.ChannelView{}, err
	}
	if v.DataRules, err = d.store.Monitors().DataRules(ctx, ch.ID); err != nil {
		return domain.ChannelView{}, err
	}
	return v, nil
}

// ChannelProps implements Device (SPEC 1.8 getprop).
func (d *DeviceService) ChannelProps(ctx context.Context, r PropsRequest) (PropsResult, error) {
	digest := credentialDigest("read", r.Creds.ReadKey, r.Creds.UserKey)
	if d.throttled(r.Source, r.Channel, digest, r.Received) {
		return PropsResult{Outcome: Forbidden}, nil
	}
	ch, found, err := d.channel(ctx, r.Channel)
	if err != nil {
		return PropsResult{}, err
	}
	if !found {
		return PropsResult{Outcome: NotFound}, nil
	}
	s := d.settings.Settings()
	allowed, owner, err := d.authorize(ctx, ch, r.Creds, s)
	if err != nil {
		return PropsResult{}, err
	}
	if !allowed {
		d.keyFailed(r.Source, ch.ID, digest, r.Received)
		return PropsResult{Outcome: Forbidden}, nil
	}
	v, err := d.view(ctx, ch, owner, r.Received, d.location(s))
	if errors.Is(err, store.ErrNotFound) {
		return PropsResult{Outcome: NotFound}, nil
	}
	if err != nil {
		return PropsResult{}, err
	}
	return PropsResult{Outcome: OK, View: v, Owner: owner}, nil
}

// ListChannels implements Device (SPEC 1.8 list): the key owner's channels
// in id order, owner shape.
func (d *DeviceService) ListChannels(ctx context.Context, r ListRequest) (ListResult, error) {
	digest := credentialDigest("user", r.UserKey)
	if d.throttled(r.Source, 0, digest, r.Received) {
		return ListResult{Outcome: Forbidden}, nil
	}
	u, ok, err := d.userByKey(ctx, r.UserKey)
	if err != nil {
		return ListResult{}, err
	}
	if !ok {
		d.keyFailed(r.Source, 0, digest, r.Received)
		return ListResult{Outcome: Forbidden}, nil
	}
	chs, err := d.store.Channels().ListByUser(ctx, u.ID)
	if err != nil {
		return ListResult{}, err
	}
	loc := d.location(d.settings.Settings())
	out := make([]domain.ChannelView, 0, len(chs))
	for _, ch := range chs {
		v, err := d.view(ctx, ch, true, r.Received, loc)
		if errors.Is(err, store.ErrNotFound) {
			continue // deleted meanwhile
		}
		if err != nil {
			return ListResult{}, err
		}
		out = append(out, v)
	}
	return ListResult{Outcome: OK, Channels: out}, nil
}

// LookupDevice implements Device (SPEC 1.8 getchannel): among the key
// owner's device keys, the raw value, then the decoded value, then either
// compared case-insensitively.
func (d *DeviceService) LookupDevice(ctx context.Context, r LookupRequest) (LookupResult, error) {
	digest := credentialDigest("user", r.UserKey)
	if d.throttled(r.Source, 0, digest, r.Received) {
		return LookupResult{Outcome: Forbidden}, nil
	}
	u, ok, err := d.userByKey(ctx, r.UserKey)
	if err != nil {
		return LookupResult{}, err
	}
	if !ok {
		d.keyFailed(r.Source, 0, digest, r.Received)
		return LookupResult{Outcome: Forbidden}, nil
	}
	forms := candidates(r.DevKey)
	if len(forms) == 0 {
		return LookupResult{Outcome: NotFound}, nil
	}
	keys, err := d.store.Channels().DeviceKeys(ctx, u.ID)
	if err != nil {
		return LookupResult{}, err
	}
	match := matchDeviceKey(forms, keys)
	if match == 0 {
		return LookupResult{Outcome: NotFound}, nil
	}
	ch, found, err := d.channel(ctx, match)
	if err != nil {
		return LookupResult{}, err
	}
	if !found {
		return LookupResult{Outcome: NotFound}, nil
	}
	v, err := d.view(ctx, ch, true, r.Received, d.location(d.settings.Settings()))
	if errors.Is(err, store.ErrNotFound) {
		return LookupResult{Outcome: NotFound}, nil
	}
	if err != nil {
		return LookupResult{}, err
	}
	return LookupResult{Outcome: OK, View: v}, nil
}

// DeleteData implements Device (SPEC 1.10): the owner's or an admin's user
// key; the day counter and lastpost stay.
func (d *DeviceService) DeleteData(ctx context.Context, r DeleteRequest) (DeleteResult, error) {
	digest := credentialDigest("user", r.UserKey)
	if d.throttled(r.Source, r.Channel, digest, r.Received) {
		return DeleteResult{Outcome: Forbidden}, nil
	}
	ch, found, err := d.channel(ctx, r.Channel)
	if err != nil {
		return DeleteResult{}, err
	}
	if !found {
		return DeleteResult{Outcome: NotFound}, nil
	}
	u, ok, err := d.userByKey(ctx, r.UserKey)
	if err != nil {
		return DeleteResult{}, err
	}
	if !ok || !canManage(u, ch) {
		d.keyFailed(r.Source, ch.ID, digest, r.Received)
		return DeleteResult{Outcome: Forbidden}, nil
	}
	if u.Role == domain.RoleViewer { // --- fix-auth: a read-only viewer account deletes nothing ---
		return DeleteResult{Outcome: Forbidden}, nil
	}
	n, err := d.store.Points().DeleteAll(ctx, ch.ID)
	if err != nil {
		return DeleteResult{}, err
	}
	return DeleteResult{Outcome: OK, Deleted: n}, nil
}

// NoteRejected implements Device: the rejection is counted in memory when
// the channel exists (a store read, never a write; SPEC A5).
func (d *DeviceService) NoteRejected(ctx context.Context, ch int64, reason string, source string) {
	if _, found, err := d.channel(ctx, ch); err != nil || !found {
		return
	}
	d.countRejected(ch, reason)
}
