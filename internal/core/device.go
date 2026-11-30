// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// Device is the service behind the class-K routes of /api/v2 (DESIGN 8.1,
// SPEC 1.3-1.10). Implemented in M1 (W6). Every method answers a business
// outcome in its result; a non-nil error means an internal failure.
type Device interface {
	// Ingest handles POST /data, /dataarray and /urldataarray after the body
	// was parsed: channel existence (404), write key (403), minimum interval
	// (403 TooFast), daily cap (DailyCap) and storage, in the order of I7.
	Ingest(ctx context.Context, r IngestRequest) (IngestResult, error)
	// Annotate handles PUT /data (SPEC 1.9).
	Annotate(ctx context.Context, r AnnotateRequest) (AnnotateResult, error)
	// Read handles GET /data (SPEC 1.7).
	Read(ctx context.Context, r ReadRequest) (ReadResult, error)
	// ChannelProps handles GET /channels/<ch> (SPEC 1.8, "getprop").
	ChannelProps(ctx context.Context, r PropsRequest) (PropsResult, error)
	// ListChannels handles GET /channels/?userKey= without devKey.
	ListChannels(ctx context.Context, r ListRequest) (ListResult, error)
	// LookupDevice handles GET /channels/?userKey=&devKey= ("getchannel");
	// the level=1 reply shape is chosen by compat.
	LookupDevice(ctx context.Context, r LookupRequest) (LookupResult, error)
	// DeleteData handles DELETE /data?userKey= (SPEC 1.10).
	DeleteData(ctx context.Context, r DeleteRequest) (DeleteResult, error)
	// NoteRejected records a request that compat rejected before calling
	// the service (reason "too_large" or "bad_json") in the channel's
	// diagnostics, when the channel exists; it never fails the request.
	NoteRejected(ctx context.Context, ch int64, reason string, source string)
}

// Outcome is the business result of a Device call.
type Outcome int

// Outcomes. compat maps them to status codes and bodies (SPEC 1.11).
const (
	OK        Outcome = iota // 200
	NotFound                 // 404 Not Found: unknown channel, unregistered device key
	Forbidden                // 403 Forbidden: missing or wrong key
	TooFast                  // 403 Forbidden: inside ingest.min_interval_ms
	DailyCap                 // 429 (or 413 with compat.daily_cap_status = 413)
	// InsufficientStorage: 507, free space on the data volume is below
	// storage.min_free_bytes; nothing is stored (reads keep working).
	InsufficientStorage
)

// Param is one query parameter as it arrived.
type Param struct {
	Present bool
	// Raw is the value exactly as it appeared in the request target, not
	// decoded (keys are compared raw first, SPEC T12).
	Raw string
	// Value is percent-decoded. "+" becomes a space only in start, end and
	// date; in every other parameter it stays "+" (SPEC T12, C-36).
	Value string
}

// Credentials are the key parameters of a read-type call. An empty value
// counts as missing (the Arduino library sends "readKey=").
type Credentials struct {
	ReadKey Param
	UserKey Param
}

// CreatedKind classifies the raw "created" member.
type CreatedKind uint8

// CreatedKind values.
const (
	CreatedAbsent CreatedKind = iota // absent, null or "" (C1)
	CreatedNumber                    // JSON number (C2, C3)
	CreatedString                    // any other string (C4-C9)
	CreatedOther                     // boolean, object, array (C9)
)

// CreatedInput is the raw "created" member and its sibling "time" flag. It
// is resolved by core because zone-less strings depend on the channel's
// createdZone (C5a).
type CreatedInput struct {
	Kind    CreatedKind
	Num     float64 // CreatedNumber
	Str     string  // CreatedString, as received (not trimmed)
	Seconds bool    // sibling "time" is the number 1 or the string "1" (C3)
}

// InPoint is one point after the zone-independent rules applied by compat:
// values coerced (I8, I9), unknown members dropped (I11), location validated
// (I12), comment converted and cut to 64 code points (I13).
type InPoint struct {
	D       [8]float64
	Has     uint8 // bit i set: D[i] present
	HasLoc  bool
	Lat     float64
	Lng     float64
	Cmnt    string
	Created CreatedInput
}

// IngestRequest is a parsed ingest request.
type IngestRequest struct {
	Channel int64
	// WriteKey is the body member; nil when missing or not a JSON string
	// (form bodies always carry strings).
	WriteKey *string
	Points   []InPoint // in body order; may be empty
	// Decode, when set, builds the points (in place of Points) once the
	// channel and the write key have been accepted, so that a request for
	// an unknown channel or with a wrong key never costs more than the
	// checks of its body (compat's two-step parse).
	Decode   func() []InPoint
	Received time.Time // arrival time of the request (one per request, C1)
	Source   string    // client address: failed-key throttle and logs
}

// IngestResult reports the outcome of an ingest request.
type IngestResult struct {
	Outcome Outcome
	Stored  int
	Dropped int
}

// AnnotateRequest is a parsed PUT /data request (SPEC 1.9).
type AnnotateRequest struct {
	Channel  int64
	WriteKey *string
	Created  CreatedInput
	Cmnt     *string // already cut to 64 code points; "" removes the comment
	Hide     *bool   // already coerced from true/false, "true"/"false", 1/0
	Received time.Time
	Source   string // client address (failed-key throttle)
}

// AnnotateResult reports the outcome of PUT /data. A missing point is OK
// with Updated false.
type AnnotateResult struct {
	Outcome Outcome
	Updated bool
}

// ReadRequest is a parsed GET /data request. Selection precedence, the zone
// rules of start/end and the row caps are applied by core (SPEC 1.7).
type ReadRequest struct {
	Channel  int64
	Creds    Credentials
	Date     Param
	Start    Param
	End      Param
	N        Param
	Skip     Param
	Received time.Time
	Source   string // client address (failed-key throttle)
	// Each, when set, receives the selected rows newest first straight
	// from the database cursor (ReadResult.Points stays nil), so that a
	// large read is encoded without collecting its rows first. Its error
	// stops the read and is returned.
	Each func(domain.Point) error
}

// ReadResult carries the selected rows, newest first (nil when the request
// had Each).
type ReadResult struct {
	Outcome Outcome
	Points  []domain.Point
}

// PropsRequest is a parsed GET /channels/<ch> request.
type PropsRequest struct {
	Channel  int64
	Creds    Credentials
	Received time.Time
	Source   string // client address (failed-key throttle)
}

// PropsResult carries the channel and the privilege level that selects the
// owner or the public shape (SPEC 1.7 "resulting privilege", 1.8).
type PropsResult struct {
	Outcome Outcome
	View    domain.ChannelView
	Owner   bool
}

// ListRequest is GET /channels/?userKey= (list).
type ListRequest struct {
	UserKey  Param
	Received time.Time
	Source   string // client address (failed-key throttle)
}

// ListResult carries the user's channels ordered by id (owner shape).
type ListResult struct {
	Outcome  Outcome
	Channels []domain.ChannelView
}

// LookupRequest is GET /channels/?userKey=&devKey= (getchannel).
type LookupRequest struct {
	UserKey  Param
	DevKey   Param // matched raw, then decoded, then case-insensitively (SPEC 1.8)
	Received time.Time
	Source   string // client address (failed-key throttle)
}

// LookupResult carries the matched channel (owner shape).
type LookupResult struct {
	Outcome Outcome
	View    domain.ChannelView
}

// DeleteRequest is DELETE /data?userKey=.
type DeleteRequest struct {
	Channel  int64
	UserKey  Param
	Received time.Time
	Source   string // client address (failed-key throttle)
}

// DeleteResult reports the outcome of DELETE /data.
type DeleteResult struct {
	Outcome Outcome
	Deleted int64
}
