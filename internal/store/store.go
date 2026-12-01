// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package store

import (
	"context"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// Store is one open database. All methods are safe for concurrent use.
type Store interface {
	Users() Users
	Sessions() Sessions
	Channels() Channels
	Points() Points
	Boards() Boards
	Monitors() Monitors
	Notify() Notify
	Imports() Imports
	Settings() Settings
	Maintenance() Maintenance
	// Close flushes pending writes and releases the database.
	Close() error
}

// Page selects a slice of a listing. Page is 1-based; PerPage 0 = all.
type Page struct {
	Page, PerPage int
}

// Users stores accounts and their single-use tokens.
type Users interface {
	// Create adds a user. ID 0 allocates a native id. ErrConflict when the
	// id, the e-mail (case-insensitive) or the user key is taken.
	Create(ctx context.Context, u UserCreate) (domain.User, error)
	Get(ctx context.Context, id int64) (domain.User, error)
	ByEmail(ctx context.Context, email string) (domain.User, error)
	// ByUserKey finds the owner of a user key (device-facing calls, SPEC 1.8).
	ByUserKey(ctx context.Context, key string) (domain.User, error)
	// List returns users ordered by id with the total count; Search is a
	// plain case-insensitive substring of e-mail or name (S-10).
	List(ctx context.Context, q UserQuery) ([]domain.User, int64, error)
	Count(ctx context.Context) (int64, error)
	Update(ctx context.Context, id int64, p UserPatch) (domain.User, error)
	// Delete removes the user and everything the user owns (channels and
	// their points, monitors and device keys, boards and charts, targets,
	// sessions, tokens) in one transaction.
	Delete(ctx context.Context, id int64) error
	CreateToken(ctx context.Context, t domain.UserToken) error
	// ConsumeToken marks an unused, unexpired token of that kind as used and
	// returns it; ErrNotFound otherwise (single use, 24 h lifetime is the
	// caller's Expires).
	ConsumeToken(ctx context.Context, hash []byte, kind domain.TokenKind, now time.Time) (domain.UserToken, error)
	// PeekToken returns an unused, unexpired token of that kind without
	// using it (input checks before ConsumeToken); ErrNotFound otherwise.
	PeekToken(ctx context.Context, hash []byte, kind domain.TokenKind, now time.Time) (domain.UserToken, error)
	// DeleteTokens removes every token of that kind of the user (used or
	// not) and returns how many were removed: a password reset or change
	// ends the user's other reset links.
	DeleteTokens(ctx context.Context, userID int64, kind domain.TokenKind) (int64, error)
}

// UserCreate is the input of Users.Create.
type UserCreate struct {
	ID           int64 // 0 = native id
	Email        string
	Name         string
	PasswordHash string
	Role         domain.Role
	State        domain.UserState
	UserKey      string
	Locale       string
	Paid         bool
	Prop         []string
	Now          time.Time
}

// UserQuery filters Users.List.
type UserQuery struct {
	Search string
	Page   Page
}

// UserPatch changes the non-nil members. For MaxCh, MaxBd and MaxNtf a value
// of -1 resets the override to the instance default.
type UserPatch struct {
	Email        *string
	Name         *string
	PasswordHash *string
	Role         *domain.Role
	State        *domain.UserState
	UserKey      *string // "" removes the key
	Locale       *string
	Paid         *bool
	Prop         *[]string
	MaxCh        *int64
	MaxBd        *int64
	MaxNtf       *int64
	LastLogin    *time.Time
}

// Sessions stores browser sessions by the hash of their token.
type Sessions interface {
	Create(ctx context.Context, s domain.Session) error
	Get(ctx context.Context, idHash []byte) (domain.Session, error)
	Touch(ctx context.Context, idHash []byte, lastSeen, expires time.Time) error
	Delete(ctx context.Context, idHash []byte) error
	ListByUser(ctx context.Context, userID int64) ([]domain.Session, error)
	// DeleteByUser removes the user's sessions except the one whose hash is
	// except (nil = all) and returns how many were removed.
	DeleteByUser(ctx context.Context, userID int64, except []byte) (int64, error)
	// ListByBoard returns the kiosk-link sessions bound to the board,
	// oldest first (by creation, then by insertion), so that the live
	// sessions of a kiosk link can be bounded.
	ListByBoard(ctx context.Context, boardID int64) ([]domain.Session, error)
}

// Channels stores channels, their device keys and derived state.
type Channels interface {
	// Create adds a channel and, when c.DefaultBoard is set, its default
	// board, linked through DefaultBoard, in the same transaction. The
	// default board is exempt from the board quota (SPEC 2.2). ID 0
	// allocates a native id. ErrQuota (maxCh) when c.MaxPerUser > 0 and the
	// owner already has that many channels.
	Create(ctx context.Context, c ChannelCreate) (domain.Channel, *domain.Board, error)
	// Get returns the channel with its device keys.
	Get(ctx context.Context, id int64) (domain.Channel, error)
	State(ctx context.Context, id int64) (domain.ChannelState, error)
	// ListByUser returns the user's channels ordered by id (SPEC 1.8 list).
	ListByUser(ctx context.Context, userID int64) ([]domain.Channel, error)
	// List returns all channels ordered by id (admin) with the total count.
	List(ctx context.Context, p Page) ([]domain.Channel, int64, error)
	CountByUser(ctx context.Context, userID int64) (int64, error)
	Update(ctx context.Context, id int64, p ChannelPatch) (domain.Channel, error)
	// SetDeviceKeys replaces the ordered device-key list. ErrConflict when a
	// key is used by another channel of the same owner (SPEC 2.3).
	SetDeviceKeys(ctx context.Context, id int64, keys []string) error
	// DeviceKeys lists every device key of the user (getchannel lookup; the
	// matching rules of SPEC 1.8 are applied by the caller).
	DeviceKeys(ctx context.Context, userID int64) ([]DeviceKey, error)
	// Delete removes the channel, its points, state, device keys,
	// monitors and import batches. Boards and charts that reference it
	// remain.
	Delete(ctx context.Context, id int64) error
	// CountRejected increments the diagnostics counter of reason
	// (too_fast, daily_cap, bad_key, too_large, bad_json).
	CountRejected(ctx context.Context, id int64, reason string) error
	// AddRejected adds counts (channel id -> reason -> count) to the
	// diagnostics counters in one write; unknown channels are skipped. The
	// device service gathers rejections in memory and flushes them with it
	// (SPEC A5).
	AddRejected(ctx context.Context, counts map[int64]map[string]int64) error
}

// ChannelCreate is the input of Channels.Create.
type ChannelCreate struct {
	ID           int64 // 0 = native id; otherwise import with this id
	UserID       int64
	WriteKey     string
	ReadKey      string
	Name         string
	Desc         string
	Fields       *[8]domain.Field // nil = domain.DefaultFields()
	Public       bool
	CreatedZone  domain.CreatedZone // "" = auto
	DevKeys      []string
	MaxPerUser   int64 // channel quota of the owner; 0 = unlimited
	DefaultBoard *BoardCreate
	Now          time.Time
}

// ChannelPatch changes the non-nil members. For MinIntervalMs, DailyCap and
// RetentionDays a value of -1 resets the override to the instance value;
// DefaultBoard 0 unlinks the default board.
type ChannelPatch struct {
	WriteKey      *string
	ReadKey       *string
	Name          *string
	Desc          *string
	Fields        *[8]domain.Field
	Thresh        *map[string]float64
	Public        *bool
	ShowLocation  *bool
	Lat, Lng      *float64
	PhotoID       *string
	PhotoTitle    *string
	DefaultBoard  *int64
	Prop          *[]string
	CreatedZone   *domain.CreatedZone
	MinIntervalMs *int64
	DailyCap      *int64
	RetentionDays *int64
	Now           time.Time
}

// DeviceKey is one device key of a user.
type DeviceKey struct {
	Key     string
	Channel int64
	Pos     int
}

// Points stores data points.
type Points interface {
	// Ingest stores the points of one accepted ingest request atomically
	// with the channel's derived state (SPEC 1.3-1.6):
	//
	//   - If MinIntervalMs > 0 and the channel's last accepted ingest
	//     (LastPost) is less than MinIntervalMs before Now: nothing is
	//     stored, TooFast is set.
	//   - The day counter is reset when Day differs from the stored day.
	//   - If DailyCap > 0, at most DailyCap - count points are stored, in
	//     order; the rest are counted in Dropped and CapReached is set.
	//   - Stored points get increasing Seq and Received = Now; when at least
	//     one point is stored, LastPost = Now and LastPoint = the last stored
	//     point. An empty request changes nothing.
	//   - BadCreated is added to the diagnostics counter.
	Ingest(ctx context.Context, b IngestBatch) (IngestOutcome, error)
	// Query returns rows newest first (created DESC, seq DESC).
	Query(ctx context.Context, q PointQuery) ([]domain.Point, error)
	// Each streams the rows of Query to fn straight from the database
	// cursor, without collecting them; fn's error stops the scan and is
	// returned, and so is ctx's error when ctx ends meanwhile (the query
	// stops: a large read whose client went away).
	Each(ctx context.Context, q PointQuery, fn func(domain.Point) error) error
	// Scan streams rows oldest first (created ASC, seq ASC) to fn; fn's
	// error stops the scan and is returned (CSV export, aggregation).
	Scan(ctx context.Context, q ScanQuery, fn func(domain.Point) error) error
	// Annotate applies a to the earliest-inserted point (lowest seq) whose
	// created equals created; false when there is none (SPEC 1.9).
	Annotate(ctx context.Context, ch, created int64, a Annotation) (bool, error)
	// AnnotateRow applies a to the point addressed by (created, seq).
	AnnotateRow(ctx context.Context, ch, created, seq int64, a Annotation) (bool, error)
	// DeleteAll removes every point of the channel and clears LastPoint; it
	// keeps LastPost and the day counter (SPEC 1.10).
	DeleteAll(ctx context.Context, ch int64) (int64, error)
	// Prune deletes, in bounded batches, rows with created < Cutoff and
	// created >= Epoch2000, and rows with created < Epoch2000 and received
	// < Cutoff (SPEC 2.5).
	Prune(ctx context.Context, r PruneRequest) (int64, error)
	Count(ctx context.Context, ch int64) (int64, error)
}

// IngestBatch is the input of Points.Ingest.
type IngestBatch struct {
	Channel       int64
	Points        []domain.Point // Created and values set; Seq, Received, Channel ignored
	Now           int64          // arrival, epoch ms
	Day           string         // instance-zone date of Now, YYYY-MM-DD
	DailyCap      int64          // 0 = unlimited
	MinIntervalMs int64          // 0 = off
	BadCreated    int64
}

// IngestOutcome reports what Points.Ingest did.
type IngestOutcome struct {
	Stored     int
	Dropped    int
	TooFast    bool
	CapReached bool
	DayCount   int64 // counter after the request
}

// PointQuery selects rows of one channel, newest first. From and To bound
// created inclusively (use math.MinInt64 / math.MaxInt64 for open ends).
type PointQuery struct {
	Channel  int64
	From, To int64
	Skip     int   // skip the newest Skip rows of the selection
	Limit    int   // then return at most Limit rows; 0 = no limit
	AfterSeq int64 // only rows with seq > AfterSeq; 0 = no filter
	// ExcludeHidden drops rows whose hide flag is true (charts, monitors).
	ExcludeHidden bool
	// RequireField (1..8) keeps only rows carrying dN; 0 = any row.
	RequireField int
}

// ScanQuery selects rows for Points.Scan (oldest first).
type ScanQuery struct {
	Channel       int64
	From, To      int64
	ExcludeHidden bool
}

// Annotation changes the comment and/or the hide flag of a point. Cmnt ""
// removes the comment; nil leaves a member unchanged.
type Annotation struct {
	Cmnt *string
	Hide *bool
}

// PruneRequest is the input of Points.Prune.
type PruneRequest struct {
	Channel   int64
	Cutoff    int64 // epoch ms
	Epoch2000 int64 // epoch ms of 2000-01-01T00:00:00Z
	BatchSize int
}

// Boards stores boards, charts and kiosk links.
type Boards interface {
	// Create adds a board. ErrQuota (maxBd) when b.MaxPerUser > 0 and the
	// owner already has that many boards that are not default boards.
	Create(ctx context.Context, b BoardCreate) (domain.Board, error)
	Get(ctx context.Context, id int64) (domain.Board, error)
	ListByUser(ctx context.Context, userID int64) ([]domain.Board, error)
	// ListByVisibility returns boards of the given visibilities ordered by
	// score descending, then id (gallery, member boards), with the total.
	ListByVisibility(ctx context.Context, vis []domain.Visibility, p Page) ([]domain.Board, int64, error)
	Update(ctx context.Context, id int64, p BoardPatch) (domain.Board, error)
	// Delete removes the board, its charts and kiosk links and unlinks any
	// channel that had it as default board.
	Delete(ctx context.Context, id int64) error
	// EnsureDefault returns the channel's default board, creating and
	// linking it from create when there is none (idempotent
	// POST /boards {name, ch}, SPEC 3.3); created reports which happened.
	EnsureDefault(ctx context.Context, ch int64, create BoardCreate) (b domain.Board, created bool, err error)
	// GenerateDefaultCharts creates charts and clears FirstTime only when the
	// board still has FirstTime set; false when it had already been done.
	GenerateDefaultCharts(ctx context.Context, boardID int64, charts []ChartCreate) (bool, error)
	// Repoint makes boardID the default board of channel ch; the previous
	// default board is deleted when AutoUntouched, else kept (SPEC 2.11).
	// It returns the id of a deleted board, or 0.
	Repoint(ctx context.Context, ch, boardID int64) (int64, error)
	// SetLayout updates tile positions and, when non-nil, the board's chart
	// height in one transaction (one drag or resize gesture).
	SetLayout(ctx context.Context, boardID int64, chartHeight *int, tiles []TilePos, now time.Time) error
	// TouchScore sets the score of every board that charts channel ch to
	// score when it is larger (gallery ranking, C-20).
	TouchScore(ctx context.Context, ch, score int64) error
	// ByViewToken finds a board by its view token (S-07).
	ByViewToken(ctx context.Context, token string) (domain.Board, error)
	// ChartsChannel reports whether the board has a chart of channel ch.
	ChartsChannel(ctx context.Context, boardID, ch int64) (bool, error)
	// ChannelOnPublicBoard reports whether a public board charts channel ch
	// (compat.public_board_implies_public_channel).
	ChannelOnPublicBoard(ctx context.Context, ch int64) (bool, error)

	// CreateChart adds a chart. ErrQuota (maxCharts) when c.MaxPerBoard > 0
	// and the board already has that many charts.
	CreateChart(ctx context.Context, c ChartCreate) (domain.Chart, error)
	Chart(ctx context.Context, id int64) (domain.Chart, error)
	// Charts returns the board's charts ordered by id.
	Charts(ctx context.Context, boardID int64) ([]domain.Chart, error)
	UpdateChart(ctx context.Context, id int64, p ChartPatch) (domain.Chart, error)
	DeleteChart(ctx context.Context, id int64) error
	CountChartsByChannel(ctx context.Context, ch int64) (int64, error)

	CreateKioskLink(ctx context.Context, k domain.KioskLink) (domain.KioskLink, error)
	KioskLinks(ctx context.Context, boardID int64) ([]domain.KioskLink, error)
	KioskLinkByHash(ctx context.Context, hash []byte) (domain.KioskLink, error)
	RevokeKioskLink(ctx context.Context, id int64, at time.Time) error
}

// BoardCreate is the input of Boards.Create and the default-board member of
// ChannelCreate.
type BoardCreate struct {
	ID            int64 // 0 = native id; otherwise import with this id
	UserID        int64 // ignored inside ChannelCreate (the channel owner)
	Channel       int64 // ignored inside ChannelCreate (the new channel)
	Name          string
	Desc          string
	Visibility    domain.Visibility // "" = private
	BgImage       string
	ChartHeight   int // 0 = 3
	FirstTime     bool
	AutoUntouched bool
	MaxPerUser    int64 // board quota; 0 = unlimited; ignored for default boards
	Now           time.Time
}

// BoardPatch changes the non-nil members. ViewToken "" clears the token.
type BoardPatch struct {
	Name          *string
	Desc          *string
	Visibility    *domain.Visibility
	ViewToken     *string
	BgImage       *string
	ChartHeight   *int
	AutoUntouched *bool
	Now           time.Time
}

// TilePos is the position of one tile in a layout update.
type TilePos struct {
	Chart            int64
	Left, Top, Width int
}

// ChartCreate is the input of Boards.CreateChart.
type ChartCreate struct {
	ID          int64 // 0 = native id; otherwise import with this id
	BoardID     int64
	UserID      int64
	Channel     int64
	InfoType    domain.InfoType
	Type        string
	Name        string
	Left, Top   int
	Width       int
	Opts        []byte // JSON object; nil = {}
	MaxPerBoard int64  // 0 = unlimited
	Now         time.Time
}

// ChartPatch changes the non-nil members (merge semantics of SPEC 3).
type ChartPatch struct {
	Channel   *int64
	Type      *string
	Name      *string
	Left, Top *int
	Width     *int
	Opts      []byte // replaces the stored option object when non-nil
	Now       time.Time
}

// Monitors stores receive monitors and data-monitor rules.
type Monitors interface {
	// Alive returns the channel's receive monitor; ErrNotFound when none.
	Alive(ctx context.Context, ch int64) (domain.Monitor, error)
	PutAlive(ctx context.Context, ch int64, m MonitorSpec) (domain.Monitor, error)
	DeleteAlive(ctx context.Context, ch int64) error
	// DataRules returns the channel's data rules ordered by position.
	DataRules(ctx context.Context, ch int64) ([]domain.Monitor, error)
	AddDataRule(ctx context.Context, ch int64, m MonitorSpec) (domain.Monitor, error)
	UpdateDataRule(ctx context.Context, ch int64, index int, m MonitorSpec) (domain.Monitor, error)
	// DeleteDataRule removes rule index; later rules move down by one.
	DeleteDataRule(ctx context.Context, ch int64, index int) error
	// ListByUser returns the monitors of all channels of the user.
	ListByUser(ctx context.Context, userID int64) ([]domain.Monitor, error)
	// ListActive returns every switched-on monitor of a kind (engine start).
	ListActive(ctx context.Context, kind domain.MonitorKind) ([]domain.Monitor, error)
	// SetLatch updates the notified latch and the arm time of a monitor.
	SetLatch(ctx context.Context, id int64, notified bool, armedAt *time.Time, now time.Time) error
}

// MonitorSpec is the editable part of a monitor.
type MonitorSpec struct {
	AliveMinutes int
	Rule         domain.DataRule
	NotifyID     int64
	Active       bool
	Notified     bool
	ArmedAt      *time.Time
	Now          time.Time
}

// Notify stores notification targets and the delivery outbox.
type Notify interface {
	// CreateTarget adds a target. ID 0 = native id. ErrQuota (maxNtf).
	CreateTarget(ctx context.Context, t TargetCreate) (domain.NotifyTarget, error)
	Target(ctx context.Context, id int64) (domain.NotifyTarget, error)
	Targets(ctx context.Context, userID int64) ([]domain.NotifyTarget, error)
	UpdateTarget(ctx context.Context, id int64, p TargetPatch) (domain.NotifyTarget, error)
	DeleteTarget(ctx context.Context, id int64) error

	Enqueue(ctx context.Context, item domain.OutboxItem) (int64, error)
	// Due returns pending items whose NextTry is not after now.
	Due(ctx context.Context, now time.Time, limit int) ([]domain.OutboxItem, error)
	MarkSent(ctx context.Context, id int64, at time.Time) error
	// MarkFailed records a failed attempt; final makes the item failed,
	// otherwise it stays pending until next.
	MarkFailed(ctx context.Context, id int64, attempts int, next time.Time, lastErr string, final bool) error
	// Log returns the newest items of a target, newest first.
	Log(ctx context.Context, targetID int64, limit int) ([]domain.OutboxItem, error)
}

// TargetCreate is the input of Notify.CreateTarget.
type TargetCreate struct {
	ID         int64
	UserID     int64
	Name       string
	Service    domain.NotifyService
	Preset     string
	ParamEnc   []byte
	MaxPerUser int64
	Now        time.Time
}

// TargetPatch changes the non-nil members (the service is immutable).
type TargetPatch struct {
	Name     *string
	Preset   *string
	ParamEnc []byte
}

// Imports stores data-import batches (DESIGN 14.2). Imported rows bypass
// limits, the day counter, monitors and LastPost.
type Imports interface {
	// CreateBatch records a file; ErrConflict when its SHA-256 is already
	// recorded for the channel.
	CreateBatch(ctx context.Context, b domain.ImportBatch) (domain.ImportBatch, error)
	Batch(ctx context.Context, id int64) (domain.ImportBatch, error)
	// AppendRows stores rows tagged with the batch; with skipDuplicates a
	// row identical to an existing row (same created and values) is skipped.
	AppendRows(ctx context.Context, batchID int64, rows []domain.Point, skipDuplicates bool) (int64, error)
	Commit(ctx context.Context, batchID int64) error
	// Rollback deletes every row of the batch and marks it rolled back.
	Rollback(ctx context.Context, batchID int64) error
	// BatchBySHA returns the channel's batch of the file with that SHA-256;
	// ErrNotFound when none.
	BatchBySHA(ctx context.Context, ch int64, sha []byte) (domain.ImportBatch, error)
	// DeleteBatch removes a batch that is not committed (a preview that was
	// never committed, or a rolled-back batch) with any rows tagged with it,
	// so that the same file can be uploaded again. ErrConflict for a
	// committed batch (roll it back first).
	DeleteBatch(ctx context.Context, batchID int64) error
	// PreviewBatches returns every batch in the preview state, ordered by
	// id (per-user limits and the purge of abandoned previews).
	PreviewBatches(ctx context.Context) ([]domain.ImportBatch, error)
}

// Settings stores runtime settings (JSON-encoded values).
type Settings interface {
	All(ctx context.Context) ([]domain.Setting, error)
	Get(ctx context.Context, key string) (domain.Setting, error)
	Set(ctx context.Context, key, value string, by int64, at time.Time) error
	Delete(ctx context.Context, key string) error
}

// Maintenance covers schema, health and housekeeping.
type Maintenance interface {
	// SchemaVersion returns the highest applied migration.
	SchemaVersion(ctx context.Context) (int, error)
	// Ping checks that the database answers (GET /healthz).
	Ping(ctx context.Context) error
	// SetNativeStart changes the start of native id allocation.
	SetNativeStart(n int64)
	// QuickCheck runs the engine's integrity check.
	QuickCheck(ctx context.Context) error
	// Snapshot writes a consistent copy of the database to path, which
	// must not exist or be an empty regular file (its mode is kept);
	// another existing file is an error.
	Snapshot(ctx context.Context, path string) error
	// Vacuum returns up to pages free pages to the file system (0 = all).
	Vacuum(ctx context.Context, pages int) error
	Stats(ctx context.Context) (Stats, error)
	// --- last-data ---
	// LastArrival returns the newest arrival time (epoch ms) of an ingest
	// request that stored points, over all channels (the largest LastPost);
	// 0 when no channel has received any. The retention pruner checks the
	// clock against it.
	LastArrival(ctx context.Context) (int64, error)
	// JobMark returns a mark of the background jobs (an epoch ms value)
	// and whether it is set. Marks are instance state kept in the database
	// so that they survive a restart: the retention pruner keeps the wall
	// time of its last trusted check and the cutoff base of its last run.
	JobMark(ctx context.Context, name string) (int64, bool, error)
	// SetJobMark stores a mark of the background jobs.
	SetJobMark(ctx context.Context, name string, v int64) error
	// --- end last-data ---
	ReapSessions(ctx context.Context, now time.Time) (int64, error)
	ReapTokens(ctx context.Context, now time.Time) (int64, error)
	// --- last-auth ---
	// ReapPendingUsers removes the accounts that were signed up for and
	// never activated: state pending, created before createdBefore, never
	// logged in, holding no unused token that is still valid at now, and
	// owning nothing (no channel, board, chart, device key, notification
	// target or import batch). Their tokens and sessions go with them. It
	// returns how many accounts were removed.
	ReapPendingUsers(ctx context.Context, createdBefore, now time.Time) (int64, error)
	// --- end last-auth ---
}

// Stats summarises the database for the admin "system" page.
type Stats struct {
	SizeBytes int64
	Points    int64
	Channels  int64
	Users     int64
	Boards    int64
}
