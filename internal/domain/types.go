// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package domain

import (
	"encoding/json"
	"fmt"
	"time"
)

// Role is a user's instance role (DESIGN 11.2).
type Role string

// Roles.
const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
	RoleViewer Role = "viewer"
)

// UserState is the lifecycle state of an account.
type UserState string

// User states.
const (
	UserPending  UserState = "pending"
	UserActive   UserState = "active"
	UserDisabled UserState = "disabled"
)

// User is an account (SPEC 2.1, table users).
type User struct {
	ID           int64
	Email        string
	Name         string // display name, at most 32 characters
	PasswordHash string // argon2id PHC string; "" = cannot log in with a password
	Role         Role
	State        UserState
	UserKey      string // "" until generated or imported (SPEC 1.2)
	Paid         bool   // imported metadata only
	Prop         []string
	// Per-user quota overrides: nil = instance default, 0 = unlimited.
	MaxCh, MaxBd, MaxNtf *int64
	Locale               string
	Created              time.Time
	LastLogin            *time.Time
}

// Field is the name and colour index of one data field dN (SPEC 2.2).
type Field struct {
	Name  string // at most 80 characters; "" = display falls back to "dN"
	Color string // "1".."12": index into the field palette
}

// DefaultFields returns the eight never-configured fields: empty names,
// colour index equal to the field number.
func DefaultFields() [8]Field {
	var f [8]Field
	for i := range f {
		f[i] = Field{Color: fmt.Sprint(i + 1)}
	}
	return f
}

// CreatedZone is a channel's rule for zone-less timestamps (SPEC 1.3 C5a).
type CreatedZone string

// CreatedZone values.
const (
	ZoneAuto  CreatedZone = "auto"
	ZoneLocal CreatedZone = "local"
	ZoneUTC   CreatedZone = "utc"
)

// Channel is a data channel (SPEC 2.2, table channels). Derived counters live
// in ChannelState.
type Channel struct {
	ID           int64
	UserID       int64
	WriteKey     string
	ReadKey      string
	Name         string // at most 80
	Desc         string // at most 256
	Fields       [8]Field
	Thresh       map[string]float64 // "dN" -> timeline threshold; absent = 0.5
	Public       bool               // key-less API read (SPEC 1.7 condition 3)
	ShowLocation bool
	Lat, Lng     float64 // 0,0 = unset
	PhotoID      string  // https URL or share link (uploads are deferred)
	PhotoTitle   string
	DefaultBoard int64 // "bd"; 0 = none (owner deleted it)
	Prop         []string
	CreatedZone  CreatedZone
	// Per-channel limit overrides: nil = instance value.
	MinIntervalMs, DailyCap, RetentionDays *int64
	DevKeys                                []string // ordered, at most 4 (SPEC 2.3)
	Created, Modified                      time.Time
}

// ChannelState is the derived, rebuildable state of a channel that changes
// with every ingest (table channel_state).
type ChannelState struct {
	Channel int64
	// LastPost is the arrival time (epoch ms) of the last ingest request that
	// stored at least one point; 0 = never (emitted as the epoch-zero string).
	LastPost int64
	// LastPoint is the newest-arrived point ("lastdata"); nil = no data.
	LastPoint *Point
	// Day is the instance-zone date (YYYY-MM-DD) that DayCount refers to;
	// a different date means the effective count today is 0 (SPEC 1.6, C-16).
	Day        string
	DayCount   int64
	BadCreated int64            // C9 diagnostics counter
	Rejected   map[string]int64 // counts by reason: too_fast, daily_cap, bad_key, too_large, bad_json
}

// Hide is the tri-state "hide" flag of a point (SPEC 2.5, R6, C-15).
type Hide int8

// Hide values.
const (
	HideUnset Hide = iota // never set: the member is absent on read
	HideFalse
	HideTrue
)

// Point is one data point (SPEC 2.5, table points).
type Point struct {
	Channel  int64
	Created  int64 // epoch ms UTC; any value from year 0001 to 9999
	Seq      int64 // instance-wide insertion counter: tie-break and row address
	Received int64 // arrival, epoch ms
	// D holds d1..d8; bit i of Has is set when D[i] is present (sparse).
	D      [8]float64
	Has    uint8
	HasLoc bool
	Lat    float64
	Lng    float64
	Cmnt   string // "" = no comment; at most 64 code points
	Hide   Hide
	Batch  int64 // 0 = device or UI; else import_batches.id
}

// Value returns field i (0-based: 0 = d1) and whether it is present.
func (p *Point) Value(i int) (float64, bool) {
	if i < 0 || i > 7 || p.Has&(1<<uint(i)) == 0 {
		return 0, false
	}
	return p.D[i], true
}

// SetValue stores field i (0-based) and marks it present.
func (p *Point) SetValue(i int, v float64) {
	p.D[i] = v
	p.Has |= 1 << uint(i)
}

// SyntheticID returns the stable 24-hex "_id" emitted in "lastdata" for the
// point with sequence number seq of channel ch (SPEC 2.2).
func SyntheticID(ch, seq int64) string {
	return fmt.Sprintf("%08x%016x", uint32(ch), uint64(seq))
}

// Visibility of a board (DESIGN conflict 7).
type Visibility string

// Visibility values. On /api/v2 "public" means VisibilityPublic.
const (
	VisibilityPrivate Visibility = "private"
	VisibilityMembers Visibility = "members"
	VisibilityPublic  Visibility = "public"
)

// Board is a dashboard (SPEC 2.6, table boards).
type Board struct {
	ID            int64
	UserID        int64
	Channel       int64 // channel the board was auto-created for; 0 = none
	Name          string
	Desc          string
	Visibility    Visibility
	ViewToken     string // board-scoped read token while public (S-07); "" otherwise
	BgImage       string
	ChartHeight   int  // one tile height per board, minimum 2
	FirstTime     bool // default charts not generated yet
	AutoUntouched bool // auto-created default board without manual edits (SPEC 2.11)
	Score         int64
	Created       time.Time
	Modified      time.Time
}

// InfoType is the immutable kind of a board tile (SPEC 2.7).
type InfoType string

// InfoType values.
const (
	InfoData  InfoType = "data"
	InfoLoc   InfoType = "loc"
	InfoPhoto InfoType = "photo"
)

// Chart is a board tile (SPEC 2.7, table charts).
type Chart struct {
	ID       int64
	BoardID  int64
	UserID   int64
	Channel  int64 // no foreign key: a chart survives channel deletion
	InfoType InfoType
	Type     string // line, smooth, column, stackedcolumn, scatter, map, timeline, gauge, bar, list, state, boxplot, number
	Name     string
	Left     int
	Top      int
	Width    int
	// Opts is the JSON object of type options as stored (superset over
	// edits: d1..d8, n, datepick, calc, calcrange, axis bounds, zones,
	// opacity, zindex ...). Interpreted by the API layer, not the store.
	Opts     json.RawMessage
	Created  time.Time
	Modified time.Time
}

// KioskLink is a revocable read-only link to one board (DESIGN 11.5).
type KioskLink struct {
	ID        int64
	TokenHash []byte // SHA-256 of the 128-bit token
	BoardID   int64
	Label     string
	Created   time.Time
	Expires   *time.Time
	RevokedAt *time.Time
}

// SessionKind distinguishes browser sessions.
type SessionKind string

// Session kinds. (The legacy kiosk URL login session is deferred.)
const (
	SessionFull      SessionKind = "full"
	SessionKioskLink SessionKind = "kiosk_link"
)

// Session is a server-side browser session (table sessions).
type Session struct {
	IDHash   []byte // SHA-256 of the 256-bit session token
	UserID   int64  // 0 for kiosk_link sessions
	Kind     SessionKind
	BoardID  int64 // kiosk_link: the only board the session may read
	Created  time.Time
	LastSeen time.Time
	Expires  time.Time
	IP       string
	UA       string
}

// TokenKind is the purpose of a single-use user token.
type TokenKind string

// Token kinds.
const (
	TokenActivation  TokenKind = "activation"
	TokenReset       TokenKind = "reset"
	TokenInvite      TokenKind = "invite"
	TokenEmailChange TokenKind = "email_change"
	TokenSetup       TokenKind = "setup"
)

// UserToken is a single-use token (table user_tokens).
type UserToken struct {
	TokenHash []byte
	Kind      TokenKind
	UserID    int64 // 0 when not bound to a user (setup, invite)
	Payload   string
	Expires   time.Time
	UsedAt    *time.Time
}

// MonitorKind distinguishes the two monitor types (SPEC 2.9).
type MonitorKind string

// Monitor kinds.
const (
	MonitorAlive MonitorKind = "alive"
	MonitorData  MonitorKind = "data"
)

// DataRule is the condition of a data monitor (SPEC 2.9, 4.11).
type DataRule struct {
	Field string  // "d1".."d8"
	Num   int     // 1..10 newest values
	Calc  string  // avg | min | max | sum
	Eval  string  // lt gt le ge eq ne in out
	Val1  float64 // required
	Val2  float64 // used by in/out; stored as 0 otherwise
}

// Monitor is a receive monitor or one data-monitor rule (table monitors).
type Monitor struct {
	ID           int64
	Channel      int64
	Kind         MonitorKind
	Pos          int // index within the channel's data rules ("dmons")
	AliveMinutes int // alive: 1..10080
	Rule         DataRule
	NotifyID     int64 // 0 = no target
	Active       bool
	Notified     bool // latch
	ArmedAt      *time.Time
	Updated      time.Time
}

// NotifyService is a notification transport (SPEC 2.8, DESIGN 13.2).
type NotifyService string

// Notification services. ServiceLINENotify marks imported targets of the
// discontinued LINE Notify service, kept but unusable.
const (
	ServiceSlack      NotifyService = "slack"
	ServiceWebhook    NotifyService = "webhook"
	ServiceEmail      NotifyService = "email"
	ServiceLine       NotifyService = "line"
	ServiceLINENotify NotifyService = "LINE"
)

// NotifyTarget is a notification target (table notify_targets). The
// parameter (URL, token, address) is stored encrypted; the store never sees
// the plain text.
type NotifyTarget struct {
	ID       int64
	UserID   int64
	Name     string
	Service  NotifyService
	Preset   string // webhook payload preset: generic | discord | teams | ntfy
	ParamEnc []byte
	Created  time.Time
}

// OutboxState is the delivery state of a queued notification.
type OutboxState string

// Outbox states.
const (
	OutboxPending OutboxState = "pending"
	OutboxSent    OutboxState = "sent"
	OutboxFailed  OutboxState = "failed"
)

// OutboxItem is one queued notification (table outbox).
type OutboxItem struct {
	ID        int64
	TargetID  int64
	Channel   int64
	Kind      string // alive | alive_resumed | data | test
	Payload   string // JSON
	Attempts  int
	NextTry   time.Time
	State     OutboxState
	LastError string
	Created   time.Time
	SentAt    *time.Time
}

// ImportState is the state of a data-import batch.
type ImportState string

// Import states.
const (
	ImportPreview    ImportState = "preview"
	ImportCommitted  ImportState = "committed"
	ImportRolledBack ImportState = "rolled_back"
)

// ImportBatch is one imported file (table import_batches).
type ImportBatch struct {
	ID       int64
	UserID   int64
	Channel  int64
	SHA256   []byte
	Filename string
	Rows     int64
	State    ImportState
	Created  time.Time
}

// Setting is one stored runtime setting (table settings). Value is the JSON
// encoding of the setting value.
type Setting struct {
	Key       string
	Value     string
	UpdatedAt time.Time
	UpdatedBy int64 // 0 = system / CLI
}

// ChannelView is everything needed to emit a channel object on /api/v2
// (SPEC 2.2): the channel, its derived state and counts. It is assembled by
// internal/core and encoded by internal/compat/encode.
type ChannelView struct {
	Channel    Channel
	State      ChannelState
	Charts     int64 // charts referencing the channel
	DataPerDay int64 // effective count for the current instance-zone day
	Alive      *Monitor
	DataRules  []Monitor
}

// Actor is the authenticated principal of a native-API call.
type Actor struct {
	UserID  int64 // 0 = anonymous or kiosk-link viewer
	Role    Role
	Session SessionKind
	BoardID int64 // kiosk_link sessions: the only readable board
}
