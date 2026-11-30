// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"io"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// The interfaces below serve the native API /api/t1 (api/openapi.yaml) and
// are implemented in M2 (Channels and Points: A3; Boards: A4). Every method
// takes the authenticated Actor and enforces ownership and roles itself;
// ErrForbidden, ErrNotFound, ErrInvalid (errors.go) and *store.QuotaError
// are part of the contract.

// Channels manages channels for their owner (and admins).
type Channels interface {
	List(ctx context.Context, a domain.Actor) ([]domain.ChannelView, error)
	// Create allocates a channel with generated keys and its default board
	// (SPEC 2.2); the board quota never makes it fail.
	Create(ctx context.Context, a domain.Actor, in ChannelInput) (domain.ChannelView, error)
	Get(ctx context.Context, a domain.Actor, ch int64) (domain.ChannelView, error)
	Update(ctx context.Context, a domain.Actor, ch int64, in ChannelInput) (domain.ChannelView, error)
	Delete(ctx context.Context, a domain.Actor, ch int64) error
	// RegenerateKey replaces the read or write key ("read" | "write").
	RegenerateKey(ctx context.Context, a domain.Actor, ch int64, which string) (domain.Channel, error)
	SetDeviceKeys(ctx context.Context, a domain.Actor, ch int64, keys []string) error
	Diagnostics(ctx context.Context, a domain.Actor, ch int64) (Diagnostics, error)
	// Import creates a channel with a chosen id and keys (admin only,
	// SPEC 2.11, C-34).
	Import(ctx context.Context, a domain.Actor, in ChannelImport) (domain.ChannelView, error)
}

// ChannelInput carries editable channel settings; nil members are unchanged
// on Update. Lengths and formats are validated by the implementation
// (SPEC 2.2, 5.1).
type ChannelInput struct {
	Name          *string
	Desc          *string
	Fields        *[8]domain.Field
	Thresh        *map[string]float64
	Public        *bool
	ShowLocation  *bool
	Lat, Lng      *float64
	PhotoID       *string
	CreatedZone   *domain.CreatedZone
	MinIntervalMs *int64 // admin only; -1 = instance value
	DailyCap      *int64 // admin only; -1 = instance value
	RetentionDays *int64 // admin only; -1 = instance value
}

// ChannelImport is an admin import of an existing channel (SPEC 2.11).
type ChannelImport struct {
	ID       int64
	Owner    int64
	WriteKey string
	ReadKey  string // "" = generate
	Settings ChannelInput
	DevKeys  []string
}

// Diagnostics is the owner's view of a channel's receive history
// (DESIGN 17.3).
type Diagnostics struct {
	Counters   map[string]int64
	BadCreated int64
	LastSource string
	Recent     []ReceiveLogEntry
}

// ReceiveLogEntry is one remembered /api/v2 request of a channel; keys are
// masked to four characters.
type ReceiveLogEntry struct {
	At       time.Time
	Endpoint string
	Status   int
	Reason   string
	Source   string
}

// Points reads and edits data for the native API.
type Points interface {
	// List returns rows newest first with their seq (n/skip/date/start/end).
	List(ctx context.Context, a domain.Actor, q PointsQuery) ([]domain.Point, error)
	// Series returns rows or aggregated buckets for charts in the viewer's
	// zone (DESIGN conflict 17); hidden rows are excluded when aggregating.
	Series(ctx context.Context, a domain.Actor, q SeriesQuery) (Series, error)
	// Annotate changes the comment and/or hide flag of the row (created,
	// seq) and returns the row (owner or administrator; SPEC 4.7 list).
	Annotate(ctx context.Context, a domain.Actor, ch, created, seq int64, cmnt *string, hide *bool) (domain.Point, error)
	DeleteAll(ctx context.Context, a domain.Actor, ch int64) error
	// ExportCSV streams the CSV of SPEC 4.8 to w.
	ExportCSV(ctx context.Context, a domain.Actor, q ExportQuery, w io.Writer) error
}

// PointsQuery selects rows for Points.List.
type PointsQuery struct {
	Channel  int64
	N, Skip  int
	Date     string
	From, To *time.Time
}

// SeriesQuery selects rows for a chart (/api/t1 series and chart data).
type SeriesQuery struct {
	Channel   int64
	Mode      string // latest | day | range
	N, Skip   int
	Date      string
	From, To  *time.Time
	AfterSeq  int64
	Fields    []int  // 1..8; empty = all
	BucketMin int    // 0 = no aggregation; 10, 15, 20, 30 or 60
	Agg       string // average | sum
	TZ        string // viewer IANA zone; "" = instance zone
}

// Series is the result of Points.Series.
type Series struct {
	Rows    []domain.Point // raw rows (newest first) when not aggregated
	Buckets []Bucket       // aggregated, oldest first
	LastSeq int64

	// What a tile needs besides rows (Boards.ChartData only, by tile type;
	// never sent for other types, DESIGN 11.6):
	Thresholds map[string]float64 // timeline: threshold of each shown field ("dN")
	Location   *[2]float64        // location tile: the channel location [lng, lat]; nil = unset
	Photo      string             // photo tile: the channel photo link; "" = unset
}

// Bucket is one aggregation interval.
type Bucket struct {
	Start  time.Time
	Values [8]*float64
}

// ExportQuery selects the rows and format of a CSV export (SPEC 4.8).
type ExportQuery struct {
	Channel         int64
	From, To        *time.Time
	LocalTime       bool
	HideColumn      bool
	SpreadsheetSafe bool
}

// Boards manages boards and charts.
type Boards interface {
	List(ctx context.Context, a domain.Actor, scope string) ([]domain.Board, error) // scope: my | members
	// Create adds a board; with Channel set it is idempotent and returns the
	// channel's default board (SPEC 3.3).
	Create(ctx context.Context, a domain.Actor, in BoardInput) (domain.Board, bool, error)
	Get(ctx context.Context, a domain.Actor, id int64) (domain.Board, error)
	Update(ctx context.Context, a domain.Actor, id int64, in BoardInput) (domain.Board, error)
	Delete(ctx context.Context, a domain.Actor, id int64) error
	Layout(ctx context.Context, a domain.Actor, id int64, chartHeight *int, tiles []TileLayout) error
	Gallery(ctx context.Context, page int) ([]domain.Board, int64, error)

	Charts(ctx context.Context, a domain.Actor, board int64) ([]domain.Chart, error)
	CreateChart(ctx context.Context, a domain.Actor, board int64, in ChartInput) (domain.Chart, error)
	Chart(ctx context.Context, a domain.Actor, id int64) (domain.Chart, error)
	UpdateChart(ctx context.Context, a domain.Actor, id int64, in ChartInput) (domain.Chart, error)
	DeleteChart(ctx context.Context, a domain.Actor, id int64) error
	// ChartData reads a chart's series, authorised by board visibility.
	ChartData(ctx context.Context, a domain.Actor, id int64, q SeriesQuery) (Series, error)

	// EnsureDefaultCharts creates the first-time default charts of a
	// channel's default board at first data arrival or first view (SPEC 4.5).
	EnsureDefaultCharts(ctx context.Context, ch int64) error
}

// BoardInput carries editable board settings.
type BoardInput struct {
	Channel     int64
	Name        *string
	Desc        *string
	Visibility  *domain.Visibility
	BgImage     *string
	ChartHeight *int
}

// TileLayout is one tile of a layout update.
type TileLayout struct {
	Chart            int64
	Left, Top, Width int
}

// ChartInput carries editable chart settings; Opts is the option object
// (merged on update, SPEC 2.7).
type ChartInput struct {
	Channel  *int64
	InfoType domain.InfoType // creation only
	Type     *string
	Name     *string
	Left     *int
	Top      *int
	Width    *int
	Opts     map[string]any
}
