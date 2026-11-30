// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package importer

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/importer/csvdialect"
	"github.com/shunnag/tomoshibi/internal/limit"
	"github.com/shunnag/tomoshibi/internal/store"
)

// CSV data import of a channel (DESIGN 14.2): upload and preview, commit,
// rollback. The uploaded file waits in <data>/imports until it is
// committed: preview rows never reach the channel. Imported rows bypass
// limits, the day counter, monitors and lastpost (store.Imports).
//
// Resources (security review: CSV import resource exhaustion): files are
// read as a stream, once for the preview, whose summary is stored next to
// the file (GET never parses again), and once for the commit, which stores
// the rows in chunks. An account has one upload or commit in progress at a
// time (Begin), at most MaxParses files are read at a time across the
// server, an account keeps at most MaxPreviewsPerUser previews (a further
// upload discards the oldest), the import directory holds at most
// MaxStagedBytes and an upload needs storage.min_free_bytes to remain
// free; so does every chunk of a commit (a commit short of space is rolled
// back). Sweep purges abandoned previews and staged files.

// Limits of a data import.
const (
	// MaxUploadBytes bounds an uploaded data file.
	MaxUploadBytes = 64 << 20
	// MaxImportRows bounds the data rows of one file.
	MaxImportRows = 1_000_000
	// PreviewRows is the number of rows shown in a preview.
	PreviewRows = 10
	// maxPreviewErrors bounds the row errors listed in a preview.
	maxPreviewErrors = 20
	// appendChunk is the number of rows stored per transaction.
	appendChunk = 5000
	maxFilename = 200
	maxComment  = 64

	// MaxPreviewsPerUser bounds the previews one account has waiting; an
	// upload beyond it discards that account's oldest preview.
	MaxPreviewsPerUser = 3
	// MaxStagedBytes bounds the files in the import directory (previews
	// and uploads being received); an upload that might exceed it is
	// refused.
	MaxStagedBytes = 512 << 20
	// MaxParses bounds the files read (previewed or committed) at a time
	// across the server; a further one waits up to parseWait.
	MaxParses = 2
	parseWait = 30 * time.Second
	// PreviewTTL is how long a preview waits for its commit before Sweep
	// discards it.
	PreviewTTL = 24 * time.Hour
	// stagingTTL is the age from which Sweep treats a staging file as a
	// leftover (an upload is received within the read timeout).
	stagingTTL = time.Hour
)

// Errors of data imports besides the store and domain errors.
var (
	// ErrForbidden: the caller may not import into that channel.
	ErrForbidden = errors.New("importer: forbidden")
	// ErrNotFound: no such channel or batch for this caller.
	ErrNotFound = errors.New("importer: not found")
	// ErrBusy: the account already has an upload or commit in progress,
	// or the server is reading as many files as it may (429).
	ErrBusy = errors.New("importer: busy")
)

// SpaceError: the import directory or its volume cannot take another
// upload, or the volume cannot take the rows of a commit (507).
type SpaceError struct{ Reason string }

func (e *SpaceError) Error() string { return "importer: " + e.Reason }

// ConflictError explains a refused state change (409).
type ConflictError struct{ Reason string }

func (e *ConflictError) Error() string { return "importer: " + e.Reason }

// Is makes a ConflictError match store.ErrConflict.
func (e *ConflictError) Is(target error) bool { return target == store.ErrConflict }

// RowProblem is a rejected data row.
type RowProblem struct {
	Line int
	Msg  string
}

// Preview describes an import batch: the stored batch and, while it is a
// preview, what the file contains.
type Preview struct {
	Batch      domain.ImportBatch
	Dialect    string
	Zone       string
	Fields     []string // header names in d1..d8 order
	Parsed     int      // data rows read from the file
	First      []domain.Point
	Errors     []RowProblem
	ErrorCount int
	Skipped    int64 // rows not stored at commit (identical to existing rows)
	// Warnings of the preview (last-data: rows older than the channel's
	// retention).
	Warnings []*Problem
}

// DataImports runs the data imports.
type DataImports struct {
	Store    store.Store
	Settings func() config.Snapshot
	// Dir holds uploads between preview and commit (<data>/imports).
	Dir string
	Now func() time.Time
	Log *slog.Logger
	// FreeBytes measures the free space of the volume of Dir; nil = not
	// measured. With MinFreeBytes > 0 (storage.min_free_bytes) an upload
	// is refused while less than MinFreeBytes + MaxUploadBytes are free.
	FreeBytes    func(dir string) (uint64, error)
	MinFreeBytes int64

	mu     sync.Mutex   // state changes of batches, the purge
	parses limit.Budget // files being read (MaxParses)
	userMu sync.Mutex
	active map[int64]bool // accounts with an upload or commit in progress
}

func (d *DataImports) log() *slog.Logger {
	if d.Log == nil {
		return slog.Default()
	}
	return d.Log
}

// sidecar records how the waiting file is read and what its preview
// shows, so that reading a preview never parses the file again. Files
// staged by earlier versions have no summary.
type sidecar struct {
	Zone    string   `json:"zone"`
	Summary *summary `json:"summary,omitempty"`
}

// summary is what a preview shows of a file.
type summary struct {
	Dialect    string           `json:"dialect"`
	Fields     []string         `json:"fields"`
	Parsed     int              `json:"parsed"` // data rows that can be stored
	First      []csvdialect.Row `json:"first"`
	Errors     []RowProblem     `json:"errors"`
	ErrorCount int              `json:"errorCount"`
	// --- last-data: rows older than the channel's effective retention
	// when the file was uploaded, and that retention in days ---
	Old           int   `json:"old,omitempty"`
	RetentionDays int64 `json:"retentionDays,omitempty"`
	// --- end last-data ---
}

func (d *DataImports) paths(id int64) (file, meta string) {
	base := filepath.Join(d.Dir, strconv.FormatInt(id, 10))
	return base + ".upload", base + ".json"
}

func (d *DataImports) removeFiles(id int64) {
	f, m := d.paths(id)
	for _, p := range []string{f, m} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			d.log().Warn("cannot remove an import upload", "file", p, "err", err)
		}
	}
}

// channel returns the channel when the actor may import into it: its owner
// or an administrator. Others get ErrNotFound (ids are not probed).
func (d *DataImports) channel(ctx context.Context, a domain.Actor, ch int64) (domain.Channel, error) {
	if a.UserID == 0 || a.Session != domain.SessionFull {
		return domain.Channel{}, ErrForbidden
	}
	c, err := d.Store.Channels().Get(ctx, ch)
	if errors.Is(err, store.ErrNotFound) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	if c.UserID != a.UserID && a.Role != domain.RoleAdmin {
		return c, ErrNotFound
	}
	return c, nil
}

// changeable returns the channel when the actor may change its data: as
// channel, and ErrForbidden for an account demoted to viewer (read only).
func (d *DataImports) changeable(ctx context.Context, a domain.Actor, ch int64) (domain.Channel, error) {
	c, err := d.channel(ctx, a, ch)
	if err != nil {
		return c, err
	}
	if a.Role == domain.RoleViewer {
		return domain.Channel{}, ErrForbidden
	}
	return c, nil
}

// changeableBatch returns the batch when the actor may commit or roll it
// back: as batch, and ErrForbidden for a viewer.
func (d *DataImports) changeableBatch(ctx context.Context, a domain.Actor, id int64) (domain.ImportBatch, error) {
	b, err := d.batch(ctx, a, id)
	if err != nil {
		return b, err
	}
	if a.Role == domain.RoleViewer {
		return domain.ImportBatch{}, ErrForbidden
	}
	return b, nil
}

// batch returns the batch when the actor may see it (owner of its channel
// or administrator).
func (d *DataImports) batch(ctx context.Context, a domain.Actor, id int64) (domain.ImportBatch, error) {
	if a.UserID == 0 || a.Session != domain.SessionFull {
		return domain.ImportBatch{}, ErrForbidden
	}
	b, err := d.Store.Imports().Batch(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return b, ErrNotFound
	}
	if err != nil {
		return b, err
	}
	if _, err := d.channel(ctx, a, b.Channel); err != nil {
		return b, err
	}
	return b, nil
}

func (d *DataImports) zone(name string) (*time.Location, string, error) {
	if name == "" {
		name = d.Settings().String(config.KeyInstanceTimezone)
	}
	if name == "Local" {
		return nil, "", domain.Invalid("zone", "invalid", "unknown IANA time zone")
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, "", domain.Invalid("zone", "invalid", "unknown IANA time zone")
	}
	return loc, name, nil
}

// cleanName keeps the base name of an uploaded file, printable, at most
// 200 characters.
func cleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	if utf8.RuneCountInString(name) > maxFilename {
		name = string([]rune(name)[:maxFilename])
	}
	if name == "" || name == "." || name == "/" {
		name = "upload.csv"
	}
	return name
}

// stopError carries an error of a scanFile callback through the parser.
type stopError struct{ err error }

func (e stopError) Error() string { return e.err.Error() }

// scanFile reads the file at path as a stream and returns its summary;
// each, when not nil, receives every row that can be stored, in file
// order, and its error stops the scan and is returned. Comments are at
// most 64 characters (SPEC 2.5): longer ones reject the row rather than
// being cut. A file that cannot be read is an InvalidError.
func scanFile(path string, loc *time.Location, each func(csvdialect.Row) error) (summary, error) {
	f, err := os.Open(path)
	if err != nil {
		return summary{}, err
	}
	defer func() { _ = f.Close() }()
	var s summary
	bad := func(e csvdialect.RowError) error {
		s.ErrorCount++
		if len(s.Errors) < maxPreviewErrors {
			s.Errors = append(s.Errors, RowProblem{Line: e.Line, Msg: e.Msg})
		}
		return nil
	}
	h, err := csvdialect.Scan(f, csvdialect.Options{Zone: loc, MaxRows: MaxImportRows}, func(r csvdialect.Row) error {
		if utf8.RuneCountInString(r.Cmnt) > maxComment {
			return bad(csvdialect.RowError{Msg: fmt.Sprintf("comment longer than %d characters at %s", maxComment, time.UnixMilli(r.Created).UTC().Format(time.RFC3339))})
		}
		s.Parsed++
		if len(s.First) < PreviewRows {
			s.First = append(s.First, r)
		}
		if each != nil {
			if err := each(r); err != nil {
				return stopError{err}
			}
		}
		return nil
	}, bad)
	if err != nil {
		var stop stopError
		if errors.As(err, &stop) {
			return summary{}, stop.err
		}
		return summary{}, domain.Invalid("file", "invalid", err.Error())
	}
	s.Dialect, s.Fields = h.Dialect, h.Fields
	return s, nil
}

func point(r csvdialect.Row) domain.Point {
	return domain.Point{Created: r.Created, D: r.D, Has: r.Has, HasLoc: r.HasLoc, Lat: r.Lat, Lng: r.Lng, Cmnt: r.Cmnt}
}

func previewOf(b domain.ImportBatch, zone string, s summary) Preview {
	p := Preview{Batch: b, Zone: zone, Dialect: s.Dialect, Fields: s.Fields, Parsed: s.Parsed, ErrorCount: s.ErrorCount,
		Errors: s.Errors}
	for _, r := range s.First {
		p.First = append(p.First, point(r))
	}
	// --- last-data ---
	if s.Old > 0 {
		p.Warnings = append(p.Warnings, NewProblem(
			"%d 行は、このチャネルのデータの保存日数（%d 日）より古いデータです。取り込んでも、毎晩 4:00 の古いデータの削除で消えます。",
			"%d rows are older than this channel's retention (%d days): once imported, they are deleted by the nightly removal of old data at 04:00.",
			s.Old, s.RetentionDays))
	}
	// --- end last-data ---
	return p
}

// --- last-data: retention and the disk guard ---

// epoch2000 is 2000-01-01T00:00:00Z in epoch ms: rows created before it
// are pruned by their arrival, not by created (SPEC 2.5).
var epoch2000 = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()

// maxRetentionDays bounds the retention in the cutoff computation (as the
// pruner does).
const maxRetentionDays = 100_000

// retentionCutoff returns the effective retention of channel c in days
// (its own value, else retention.days; 0 = kept forever) and the created
// time (epoch ms) before which a row from 2000 on is older than it.
func (d *DataImports) retentionCutoff(c domain.Channel) (days, cutoff int64) {
	days = d.Settings().Int(config.KeyRetentionDays)
	if c.RetentionDays != nil {
		days = *c.RetentionDays
	}
	if days <= 0 {
		return 0, 0
	}
	return days, d.Now().Add(-time.Duration(min(days, maxRetentionDays)) * 24 * time.Hour).UnixMilli()
}

// commitRoom reports (as a *SpaceError) whether the data volume keeps
// storage.min_free_bytes free for the next chunk of a commit, the rule of
// device ingest. A volume whose free space cannot be measured passes.
func (d *DataImports) commitRoom() error {
	if d.FreeBytes == nil || d.MinFreeBytes <= 0 {
		return nil
	}
	if free, err := d.FreeBytes(d.Dir); err == nil && free < uint64(d.MinFreeBytes) {
		return &SpaceError{Reason: "not enough free disk space on the server to store the imported rows; free some space and try again"}
	}
	return nil
}

// --- end last-data ---

// Begin reserves the account's one import operation: an upload, from
// before its file is received until its preview is stored. With upload it
// also checks that the import directory can take a file (*SpaceError).
// ErrBusy while the account has an upload or commit in progress. The
// returned function ends the reservation.
func (d *DataImports) Begin(a domain.Actor, upload bool) (end func(), err error) {
	end, err = d.reserve(a.UserID)
	if err != nil {
		return nil, err
	}
	if upload {
		if err := d.room(); err != nil {
			end()
			return nil, err
		}
	}
	return end, nil
}

// reserve marks an import operation of user as in progress.
func (d *DataImports) reserve(user int64) (func(), error) {
	d.userMu.Lock()
	defer d.userMu.Unlock()
	if d.active == nil {
		d.active = map[int64]bool{}
	}
	if d.active[user] {
		return nil, ErrBusy
	}
	d.active[user] = true
	var once sync.Once
	return func() {
		once.Do(func() {
			d.userMu.Lock()
			delete(d.active, user)
			d.userMu.Unlock()
		})
	}, nil
}

// room reports (as an error) whether another upload fits: the files of
// the import directory stay within MaxStagedBytes and the volume keeps
// MinFreeBytes free.
func (d *DataImports) room() error {
	if err := os.MkdirAll(d.Dir, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(d.Dir)
	if err != nil {
		return err
	}
	var used int64
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() {
			used += fi.Size()
		}
	}
	if used+MaxUploadBytes > MaxStagedBytes {
		return &SpaceError{Reason: "too many imported files are waiting for review; commit or discard them, or try again later"}
	}
	if d.FreeBytes != nil && d.MinFreeBytes > 0 {
		if free, err := d.FreeBytes(d.Dir); err == nil && free < uint64(d.MinFreeBytes)+MaxUploadBytes {
			return &SpaceError{Reason: "not enough free disk space for an upload"}
		}
	}
	return nil
}

// parseSlot waits for one of the MaxParses reading slots, up to
// parseWait; ErrBusy when none became free.
func (d *DataImports) parseSlot(ctx context.Context) (func(), error) {
	wctx, cancel := context.WithTimeout(ctx, parseWait)
	defer cancel()
	release, err := d.parses.Acquire(wctx, 1, MaxParses)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrBusy
	}
	return release, nil
}

// CanImport reports (as an error) whether the actor may import into the
// channel: nil for its owner and administrators, ErrForbidden for an owner
// that is a read-only viewer, ErrNotFound for others.
func (d *DataImports) CanImport(ctx context.Context, a domain.Actor, ch int64) error {
	_, err := d.changeable(ctx, a, ch)
	return err
}

// Staged is an uploaded file written to the import directory.
type Staged struct {
	path string
	size int64
	sum  []byte
}

// Discard removes the staged file (after Upload it is gone already).
func (s *Staged) Discard() {
	if s != nil {
		_ = os.Remove(s.path)
	}
}

// Stage writes an upload to a temporary file of the import directory
// while hashing it; *TooLargeError beyond MaxUploadBytes.
func (d *DataImports) Stage(r io.Reader) (*Staged, error) {
	if err := os.MkdirAll(d.Dir, 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(d.Dir, ".upload-*")
	if err != nil {
		return nil, err
	}
	s := &Staged{path: tmp.Name()}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, MaxUploadBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > MaxUploadBytes {
		err = &TooLargeError{Max: MaxUploadBytes}
	}
	if err != nil {
		s.Discard()
		return nil, err
	}
	s.size, s.sum = n, h.Sum(nil)
	return s, nil
}

// Upload turns a staged file into a preview batch. The same file
// (SHA-256) is refused when it is committed for the channel; an earlier
// preview or rolled-back batch of it is replaced, and so is the account's
// oldest preview when it has MaxPreviewsPerUser of them. The file is read
// once, as a stream; its preview is stored with it.
func (d *DataImports) Upload(ctx context.Context, a domain.Actor, ch int64, filename string, s *Staged, zone string) (Preview, error) {
	defer s.Discard()
	c, err := d.changeable(ctx, a, ch)
	if err != nil {
		return Preview{}, err
	}
	loc, zoneName, err := d.zone(zone)
	if err != nil {
		return Preview{}, err
	}
	if s.size == 0 {
		return Preview{}, domain.Invalid("file", "required", "the file is empty")
	}
	release, err := d.parseSlot(ctx)
	if err != nil {
		return Preview{}, err
	}
	// --- last-data: count the rows the next retention run would delete ---
	days, cutoff := d.retentionCutoff(c)
	old := 0
	res, err := scanFile(s.path, loc, func(r csvdialect.Row) error {
		if days > 0 && r.Created >= epoch2000 && r.Created < cutoff {
			old++
		}
		return nil
	})
	if old > 0 {
		res.Old, res.RetentionDays = old, days
	}
	// --- end last-data ---
	release()
	if err != nil {
		return Preview{}, err
	}
	if res.Parsed == 0 {
		return Preview{}, domain.Invalid("file", "empty", "the file has no data rows that can be read")
	}
	sum := s.sum
	tmpName := s.path

	d.mu.Lock()
	defer d.mu.Unlock()
	if old, err := d.Store.Imports().BatchBySHA(ctx, c.ID, sum); err == nil {
		if old.State == domain.ImportCommitted {
			return Preview{}, &ConflictError{Reason: fmt.Sprintf("this file is already imported into channel %d (import %d); undo that import first to import it again", c.ID, old.ID)}
		}
		if err := d.Store.Imports().DeleteBatch(ctx, old.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return Preview{}, err
		}
		d.removeFiles(old.ID)
	} else if !errors.Is(err, store.ErrNotFound) {
		return Preview{}, err
	}
	if err := d.makeRoom(ctx, a.UserID); err != nil {
		return Preview{}, err
	}
	b, err := d.Store.Imports().CreateBatch(ctx, domain.ImportBatch{UserID: a.UserID, Channel: c.ID, SHA256: sum,
		Filename: cleanName(filename), State: domain.ImportPreview, Created: d.Now().UTC().Truncate(time.Millisecond)})
	if err != nil {
		return Preview{}, err
	}
	file, meta := d.paths(b.ID)
	mb, err := json.Marshal(sidecar{Zone: zoneName, Summary: &res})
	if err != nil {
		_ = d.Store.Imports().DeleteBatch(context.WithoutCancel(ctx), b.ID)
		return Preview{}, err
	}
	if err := os.WriteFile(meta, mb, 0o600); err != nil {
		_ = d.Store.Imports().DeleteBatch(context.WithoutCancel(ctx), b.ID)
		return Preview{}, err
	}
	if err := os.Rename(tmpName, file); err != nil {
		_ = d.Store.Imports().DeleteBatch(context.WithoutCancel(ctx), b.ID)
		d.removeFiles(b.ID)
		return Preview{}, err
	}
	return previewOf(b, zoneName, res), nil
}

// makeRoom discards the oldest previews of user so that one more fits
// within MaxPreviewsPerUser. d.mu is held.
func (d *DataImports) makeRoom(ctx context.Context, user int64) error {
	list, err := d.Store.Imports().PreviewBatches(ctx)
	if err != nil {
		return err
	}
	var mine []domain.ImportBatch
	for _, b := range list {
		if b.UserID == user {
			mine = append(mine, b)
		}
	}
	for len(mine) >= MaxPreviewsPerUser {
		if err := d.discard(ctx, mine[0], "replaced by a newer upload of the account"); err != nil {
			return err
		}
		mine = mine[1:]
	}
	return nil
}

// discard deletes a preview batch and its files. d.mu is held.
func (d *DataImports) discard(ctx context.Context, b domain.ImportBatch, why string) error {
	if err := d.Store.Imports().DeleteBatch(ctx, b.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	d.removeFiles(b.ID)
	d.log().Info("import preview discarded", "batch", b.ID, "channel", b.Channel, "user", b.UserID, "reason", why)
	return nil
}

// TooLargeError: the upload exceeds Max bytes (413).
type TooLargeError struct{ Max int64 }

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("importer: the file is larger than %d bytes", e.Max)
}

// errGone: the waiting file of a preview is no longer available.
var errGone = &ConflictError{Reason: "the uploaded file is no longer available; upload it again"}

// waiting returns the waiting file of a preview batch and its sidecar.
func (d *DataImports) waiting(b domain.ImportBatch) (string, sidecar, error) {
	file, meta := d.paths(b.ID)
	var sc sidecar
	mb, err := os.ReadFile(meta)
	if err != nil {
		return "", sc, errGone
	}
	if err := json.Unmarshal(mb, &sc); err != nil {
		return "", sc, err
	}
	if _, err := os.Stat(file); err != nil {
		return "", sc, errGone
	}
	return file, sc, nil
}

// Get returns a batch; a preview batch with the preview stored at upload
// (the file is not read).
func (d *DataImports) Get(ctx context.Context, a domain.Actor, id int64) (Preview, error) {
	b, err := d.batch(ctx, a, id)
	if err != nil {
		return Preview{}, err
	}
	if b.State != domain.ImportPreview {
		return Preview{Batch: b}, nil
	}
	_, sc, err := d.waiting(b)
	if err != nil {
		var ce *ConflictError
		if errors.As(err, &ce) {
			return Preview{Batch: b}, nil
		}
		return Preview{}, err
	}
	if sc.Summary == nil {
		return Preview{Batch: b, Zone: sc.Zone}, nil
	}
	return previewOf(b, sc.Zone, *sc.Summary), nil
}

// Commit stores the rows of a preview batch (a row identical to an
// existing row is skipped) and, with fieldNames, takes the header names
// as the channel's field names. The file is read as a stream and stored
// in chunks of appendChunk rows; a failure rolls the stored rows back.
// ErrBusy while the account has another upload or commit in progress.
func (d *DataImports) Commit(ctx context.Context, a domain.Actor, id int64, fieldNames bool) (Preview, error) {
	end, err := d.reserve(a.UserID)
	if err != nil {
		return Preview{}, err
	}
	defer end()
	release, err := d.parseSlot(ctx)
	if err != nil {
		return Preview{}, err
	}
	defer release()
	d.mu.Lock()
	defer d.mu.Unlock()
	b, err := d.changeableBatch(ctx, a, id)
	if err != nil {
		return Preview{}, err
	}
	if b.State != domain.ImportPreview {
		return Preview{}, &ConflictError{Reason: "the import is " + strings.ReplaceAll(string(b.State), "_", " ")}
	}
	file, sc, err := d.waiting(b)
	if err != nil {
		return Preview{}, err
	}
	loc, zone, err := d.zone(sc.Zone)
	if err != nil {
		return Preview{}, err
	}
	rows := make([]domain.Point, 0, appendChunk)
	var stored int64
	appended := false
	flush := func() error {
		if len(rows) == 0 {
			return nil
		}
		// --- last-data: storage.min_free_bytes before every chunk ---
		if err := d.commitRoom(); err != nil {
			return err
		}
		// --- end last-data ---
		appended = true
		n, err := d.Store.Imports().AppendRows(ctx, b.ID, rows, true)
		if err != nil {
			return err
		}
		stored += n
		rows = rows[:0]
		return nil
	}
	res, err := scanFile(file, loc, func(r csvdialect.Row) error {
		rows = append(rows, point(r))
		if len(rows) == appendChunk {
			return flush()
		}
		return nil
	})
	if err == nil {
		err = flush()
	}
	if err != nil {
		if appended {
			if rbErr := d.Store.Imports().Rollback(context.WithoutCancel(ctx), b.ID); rbErr != nil {
				d.log().Error("import failed and could not be rolled back", "batch", b.ID, "err", rbErr)
			}
		}
		return Preview{}, err
	}
	if err := d.Store.Imports().Commit(ctx, b.ID); err != nil {
		return Preview{}, err
	}
	if fieldNames {
		if err := d.setFieldNames(ctx, b.Channel, res.Fields); err != nil {
			d.log().Warn("field names not taken from the import", "channel", b.Channel, "err", err)
		}
	}
	d.removeFiles(b.ID)
	b, err = d.Store.Imports().Batch(ctx, b.ID)
	if err != nil {
		return Preview{}, err
	}
	p := previewOf(b, zone, res)
	p.First, p.Skipped = nil, int64(res.Parsed)-stored
	d.log().Info("data import committed", "batch", b.ID, "channel", b.Channel, "rows", stored, "skipped", p.Skipped)
	return p, nil
}

// Sweep purges what abandoned imports leave behind: previews older than
// PreviewTTL, of a channel that no longer exists or whose file is gone,
// with their files; files of the import directory that belong to no
// preview; and staging files of uploads (.upload-*) older than an hour,
// or all of them at start-up (no upload is being received then).
func (d *DataImports) Sweep(ctx context.Context, startup bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	list, err := d.Store.Imports().PreviewBatches(ctx)
	if err != nil {
		return err
	}
	now := d.Now()
	keep := map[int64]bool{}
	for _, b := range list {
		why := ""
		if now.Sub(b.Created) > PreviewTTL {
			why = "not committed within a day"
		} else if _, err := d.Store.Channels().Get(ctx, b.Channel); errors.Is(err, store.ErrNotFound) {
			why = "the channel was deleted"
		} else if err != nil {
			return err
		} else if file, _ := d.paths(b.ID); !regular(file) {
			why = "the uploaded file is gone"
		}
		if why == "" {
			keep[b.ID] = true
			continue
		}
		if err := d.discard(ctx, b, why); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(d.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".upload-") {
			if fi, err := e.Info(); err != nil || !startup && time.Since(fi.ModTime()) < stagingTTL {
				continue
			}
		} else if base, ok := waitingBase(name); ok && keep[base] {
			continue
		}
		p := filepath.Join(d.Dir, name)
		if err := os.RemoveAll(p); err != nil {
			d.log().Warn("cannot remove a file of the import directory", "file", p, "err", err)
			continue
		}
		d.log().Info("import directory: leftover removed", "file", name)
	}
	return nil
}

// waitingBase returns the batch id of a waiting file's name (<id>.upload
// or <id>.json).
func waitingBase(name string) (int64, bool) {
	base, ok := strings.CutSuffix(name, ".upload")
	if !ok {
		if base, ok = strings.CutSuffix(name, ".json"); !ok {
			return 0, false
		}
	}
	id, err := strconv.ParseInt(base, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == base
}

// regular reports whether path is a regular file.
func regular(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular()
}

// setFieldNames names d1..d8 after the header; "dN" in column N and empty
// names leave the field unnamed. Colours are kept.
func (d *DataImports) setFieldNames(ctx context.Context, ch int64, names []string) error {
	c, err := d.Store.Channels().Get(ctx, ch)
	if err != nil {
		return err
	}
	fields := c.Fields
	for i := range fields {
		n := ""
		if i < len(names) {
			n = strings.TrimSpace(names[i])
		}
		if n == fmt.Sprintf("d%d", i+1) {
			n = ""
		}
		if utf8.RuneCountInString(n) > MaxFieldName {
			n = string([]rune(n)[:MaxFieldName])
		}
		fields[i].Name = n
	}
	_, err = d.Store.Channels().Update(ctx, ch, store.ChannelPatch{Fields: &fields, Now: d.Now().UTC()})
	return err
}

// Rollback undoes a batch: a committed batch loses its rows (and stays
// listed as rolled back); a preview is discarded. Rolling back twice is
// not an error.
func (d *DataImports) Rollback(ctx context.Context, a domain.Actor, id int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	b, err := d.changeableBatch(ctx, a, id)
	if err != nil {
		return err
	}
	switch b.State {
	case domain.ImportCommitted:
		if err := d.Store.Imports().Rollback(ctx, b.ID); err != nil {
			return err
		}
		d.log().Info("data import rolled back", "batch", b.ID, "channel", b.Channel)
	case domain.ImportPreview:
		if err := d.Store.Imports().Rollback(ctx, b.ID); err != nil {
			return err
		}
		d.removeFiles(b.ID)
	}
	return nil
}
