// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package vector

// Format is the value every vector file must carry in its "format" member.
// A breaking change to the file format bumps the trailing number.
const Format = "tomoshibi-vector/1"

// Vector is one compatibility test: optional pre-state and a sequence of
// request/response steps run in order against a fresh server state.
type Vector struct {
	Format string   `yaml:"format"`
	ID     string   `yaml:"id"`
	Title  string   `yaml:"title"`
	Spec   []string `yaml:"spec"` // SPEC rule ids (T3, I7, C6 ...) and Appendix C items ("C.1")
	Tags   []string `yaml:"tags"` // "transport" marks vectors whose request framing is the point of the test
	// Optional marks behaviour the SPEC makes best-effort (e.g. T12a raw
	// space): a failure is reported as XFAIL and never fails the run.
	Optional bool   `yaml:"optional"`
	Given    *Given `yaml:"given"`
	Steps    []Step `yaml:"steps"`

	// File is the path the vector was loaded from (not part of the format).
	File string `yaml:"-"`
}

// HasTag reports whether the vector carries tag t.
func (v *Vector) HasTag(t string) bool {
	for _, x := range v.Tags {
		if x == t {
			return true
		}
	}
	return false
}

// Given is the pre-state a target must establish before the first step.
// Identifiers and keys are synthetic (CLEANROOM.md).
type Given struct {
	// Clock is the fake server time at the first step, as an RFC 3339
	// instant with milliseconds. Empty means "any time"; a vector that
	// asserts arrival timestamps always sets it.
	Clock    string         `yaml:"clock"`
	Settings map[string]any `yaml:"settings"` // runtime settings by registry key
	Users    []User         `yaml:"users"`
	Channels []Channel      `yaml:"channels"`
	// Points are inserted in list order, before PointsGen, with the arrival
	// time equal to Clock unless Rcv is given.
	Points    []Point     `yaml:"points"`
	PointsGen []PointsGen `yaml:"points_gen"`
}

// NeedsState reports whether applying g requires a target that can load
// fixtures (users, channels, points, settings or a controlled clock).
func (g *Given) NeedsState() bool {
	return g != nil && (g.Clock != "" || len(g.Settings) > 0 || len(g.Users) > 0 ||
		len(g.Channels) > 0 || len(g.Points) > 0 || len(g.PointsGen) > 0)
}

// User is an account in the pre-state.
type User struct {
	ID      int64  `yaml:"id"`
	Email   string `yaml:"email"`
	UserKey string `yaml:"userKey"`
	Role    string `yaml:"role"` // "admin" | "member" (default) | "viewer"
}

// Field is the name and colour index of one data field.
type Field struct {
	Name  string `yaml:"name"`
	Color string `yaml:"color"`
}

// Channel is a channel in the pre-state. Every channel gets its default
// board, as channel creation does (SPEC 2.2).
type Channel struct {
	Ch            int64            `yaml:"ch"`
	User          int64            `yaml:"user"`
	WriteKey      string           `yaml:"writeKey"`
	ReadKey       string           `yaml:"readKey"`
	Name          string           `yaml:"name"`
	Desc          string           `yaml:"desc"`
	Public        bool             `yaml:"public"`
	CreatedZone   string           `yaml:"createdZone"` // "auto" (default) | "local" | "utc"
	DevKeys       []string         `yaml:"devkeys"`
	Fields        map[string]Field `yaml:"fields"` // "d1".."d8"
	MinIntervalMs *int64           `yaml:"minIntervalMs"`
	DailyCap      *int64           `yaml:"dailyCap"`
}

// Point is a stored data point in the pre-state.
type Point struct {
	Ch      int64     `yaml:"ch"`
	Created string    `yaml:"created"` // RFC 3339 instant with milliseconds
	Rcv     string    `yaml:"rcv"`     // arrival instant; default = Given.Clock
	Loc     []float64 `yaml:"loc"`     // [lng, lat]
	Cmnt    *string   `yaml:"cmnt"`
	Hide    *bool     `yaml:"hide"`
	// D holds d1..d8 by member name.
	D map[string]float64 `yaml:",inline"`
}

// PointsGen generates Count points for channel Ch: point i (0-based) has
// created = Start + i*StepMs and, for every field named in Fields, the value
// i. Points are inserted in ascending i.
type PointsGen struct {
	Ch     int64    `yaml:"ch"`
	Count  int      `yaml:"count"`
	Start  string   `yaml:"start"`
	StepMs int64    `yaml:"step_ms"`
	Fields []string `yaml:"fields"`
}

// Step is one request and the expectations on its response.
type Step struct {
	Name string `yaml:"name"`
	// AdvanceMs moves the fake clock forward before the request is sent.
	AdvanceMs int64   `yaml:"advance_ms"`
	Request   Request `yaml:"request"`
	Expect    Expect  `yaml:"expect"`
}

// Request describes the exact bytes sent for one step. Either Raw is given,
// or Line, Headers and a body (Body or BodyGen) from which the bytes are
// assembled with the line ending EOL. In Raw, Line, Headers and Body the
// placeholder {len} is replaced by the byte length of the body.
type Request struct {
	Raw     string   `yaml:"raw"`
	Line    string   `yaml:"line"`
	Headers []string `yaml:"headers"`
	Body    string   `yaml:"body"`
	BodyGen *BodyGen `yaml:"body_gen"`
	EOL     string   `yaml:"eol"` // "crlf" (default) or "lf"
	// Writes splits the request into separate writes with pauses (TCP
	// segmentation, slow senders). Empty = one write.
	Writes []Write `yaml:"writes"`
	// WaitForContinue: after the head, wait up to one second for an interim
	// "100 Continue" before sending the body (generic HTTP tools do this).
	WaitForContinue bool `yaml:"wait_for_continue"`
}

// Write is one piece of a segmented request. Len is "head" (through the
// blank line that ends the header block), "rest", or a decimal byte count.
type Write struct {
	Len          string `yaml:"len"`
	PauseAfterMs int64  `yaml:"pause_after_ms"`
}

// BodyGen builds a large body: Prefix, then Count copies of Item joined by
// Separator, then Suffix. In Item, {i} is the 0-based index, {n} the 1-based
// index and {ts} the value TsStart + i*TsStep. With PadTo > 0, ASCII spaces
// are inserted before Suffix so that the body is exactly PadTo bytes.
type BodyGen struct {
	Prefix    string `yaml:"prefix"`
	Item      string `yaml:"item"`
	Separator string `yaml:"separator"`
	Suffix    string `yaml:"suffix"`
	Count     int    `yaml:"count"`
	TsStart   int64  `yaml:"ts_start"`
	TsStep    int64  `yaml:"ts_step"`
	PadTo     int    `yaml:"pad_to"`
}

// Expect lists the assertions on one response. Unset members assert
// nothing. Independently of Expect, every /api/v2 response is checked
// against the transport invariants of SPEC 1.1 (see CheckTransport) unless
// SkipTransport is set.
type Expect struct {
	StatusLine string `yaml:"status_line"` // exact first line without CRLF
	Status     int    `yaml:"status"`
	// Headers maps a header name (case-insensitive) to its exact value.
	Headers        map[string]string `yaml:"headers"`
	PresentHeaders []string          `yaml:"present_headers"`
	AbsentHeaders  []string          `yaml:"absent_headers"`
	// Body is the exact body. A pointer so that an empty body can be asserted.
	Body            *string  `yaml:"body"`
	BodyPrefix      string   `yaml:"body_prefix"`
	BodySuffix      string   `yaml:"body_suffix"`
	BodyContains    []string `yaml:"body_contains"`
	BodyNotContains []string `yaml:"body_not_contains"`
	BodyRegex       []string `yaml:"body_regex"`
	// BodySingleLine: the body contains no LF except, optionally, as its
	// very last byte (T6/T7).
	BodySingleLine bool `yaml:"body_single_line"`
	// JSONArrayLen: the body is a JSON array with exactly this many elements.
	JSONArrayLen *int `yaml:"json_array_len"`
	// Interim100 is the exact number of "100 Continue" interim responses.
	Interim100    *int `yaml:"interim_100"`
	SkipTransport bool `yaml:"skip_transport"`
}
