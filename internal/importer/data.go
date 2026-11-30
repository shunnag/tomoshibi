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
	"github.com/shunnag/tomoshibi/internal/store"
)

// CSV data import of a channel (DESIGN 14.2): upload and preview, commit,
// rollback. The uploaded file waits in <data>/imports until it is
// committed: preview rows never reach the channel. Imported rows bypass
// limits, the day counter, monitors and lastpost (store.Imports).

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
)

// Errors of data imports besides the store and domain errors.
var (
	// ErrForbidden: the caller may not import into that channel.
	ErrForbidden = errors.New("importer: forbidden")
	// ErrNotFound: no such channel or batch for this caller.
	ErrNotFound = errors.New("importer: not found")
)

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
}

// DataImports runs the data imports.
type DataImports struct {
	Store    store.Store
	Settings func() config.Snapshot
	// Dir holds uploads between preview and commit (<data>/imports).
	Dir string
	Now func() time.Time
	Log *slog.Logger
	mu  sync.Mutex // state changes of batches
}

func (d *DataImports) log() *slog.Logger {
	if d.Log == nil {
		return slog.Default()
	}
	return d.Log
}

// sidecar records how the waiting file is read.
type sidecar struct {
	Zone string `json:"zone"`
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

// parse reads the file at path.
func parse(path string, loc *time.Location) (*csvdialect.Result, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	res, err := csvdialect.Parse(f, csvdialect.Options{Zone: loc, MaxRows: MaxImportRows})
	if err != nil {
		return nil, domain.Invalid("file", "invalid", err.Error())
	}
	// Comments are at most 64 characters (SPEC 2.5): longer ones reject
	// the row rather than being cut.
	kept := res.Rows[:0]
	for _, r := range res.Rows {
		if utf8.RuneCountInString(r.Cmnt) > maxComment {
			res.Errors = append(res.Errors, csvdialect.RowError{Msg: fmt.Sprintf("comment longer than %d characters at %s", maxComment, time.UnixMilli(r.Created).UTC().Format(time.RFC3339))})
			continue
		}
		kept = append(kept, r)
	}
	res.Rows = kept
	return res, nil
}

func point(r csvdialect.Row) domain.Point {
	return domain.Point{Created: r.Created, D: r.D, Has: r.Has, HasLoc: r.HasLoc, Lat: r.Lat, Lng: r.Lng, Cmnt: r.Cmnt}
}

func previewOf(b domain.ImportBatch, zone string, res *csvdialect.Result) Preview {
	p := Preview{Batch: b, Zone: zone, Dialect: res.Dialect, Fields: res.Fields, Parsed: len(res.Rows), ErrorCount: len(res.Errors)}
	for i := 0; i < len(res.Rows) && i < PreviewRows; i++ {
		p.First = append(p.First, point(res.Rows[i]))
	}
	for i := 0; i < len(res.Errors) && i < maxPreviewErrors; i++ {
		p.Errors = append(p.Errors, RowProblem{Line: res.Errors[i].Line, Msg: res.Errors[i].Msg})
	}
	return p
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
// preview or rolled-back batch of it is replaced.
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
	res, err := parse(s.path, loc)
	if err != nil {
		return Preview{}, err
	}
	if len(res.Rows) == 0 {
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
	b, err := d.Store.Imports().CreateBatch(ctx, domain.ImportBatch{UserID: a.UserID, Channel: c.ID, SHA256: sum,
		Filename: cleanName(filename), State: domain.ImportPreview, Created: d.Now().UTC().Truncate(time.Millisecond)})
	if err != nil {
		return Preview{}, err
	}
	file, meta := d.paths(b.ID)
	mb, _ := json.Marshal(sidecar{Zone: zoneName})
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

// TooLargeError: the upload exceeds Max bytes (413).
type TooLargeError struct{ Max int64 }

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("importer: the file is larger than %d bytes", e.Max)
}

// reread parses the waiting file of a preview batch.
func (d *DataImports) reread(b domain.ImportBatch) (*csvdialect.Result, string, error) {
	file, meta := d.paths(b.ID)
	var sc sidecar
	mb, err := os.ReadFile(meta)
	if err != nil {
		return nil, "", &ConflictError{Reason: "the uploaded file is no longer available; upload it again"}
	}
	if err := json.Unmarshal(mb, &sc); err != nil {
		return nil, "", err
	}
	loc, zoneName, err := d.zone(sc.Zone)
	if err != nil {
		return nil, "", err
	}
	if _, err := os.Stat(file); err != nil {
		return nil, "", &ConflictError{Reason: "the uploaded file is no longer available; upload it again"}
	}
	res, err := parse(file, loc)
	return res, zoneName, err
}

// Get returns a batch; a preview batch with its preview.
func (d *DataImports) Get(ctx context.Context, a domain.Actor, id int64) (Preview, error) {
	b, err := d.batch(ctx, a, id)
	if err != nil {
		return Preview{}, err
	}
	if b.State != domain.ImportPreview {
		return Preview{Batch: b}, nil
	}
	res, zone, err := d.reread(b)
	if err != nil {
		var ce *ConflictError
		if errors.As(err, &ce) {
			return Preview{Batch: b}, nil
		}
		return Preview{}, err
	}
	return previewOf(b, zone, res), nil
}

// Commit stores the rows of a preview batch (a row identical to an
// existing row is skipped) and, with fieldNames, takes the header names
// as the channel's field names.
func (d *DataImports) Commit(ctx context.Context, a domain.Actor, id int64, fieldNames bool) (Preview, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	b, err := d.changeableBatch(ctx, a, id)
	if err != nil {
		return Preview{}, err
	}
	if b.State != domain.ImportPreview {
		return Preview{}, &ConflictError{Reason: "the import is " + strings.ReplaceAll(string(b.State), "_", " ")}
	}
	res, zone, err := d.reread(b)
	if err != nil {
		return Preview{}, err
	}
	rows := make([]domain.Point, 0, appendChunk)
	var stored int64
	for i := 0; i < len(res.Rows); i += appendChunk {
		rows = rows[:0]
		for _, r := range res.Rows[i:min(i+appendChunk, len(res.Rows))] {
			rows = append(rows, point(r))
		}
		n, err := d.Store.Imports().AppendRows(ctx, b.ID, rows, true)
		if err != nil {
			if rbErr := d.Store.Imports().Rollback(context.WithoutCancel(ctx), b.ID); rbErr != nil {
				d.log().Error("import failed and could not be rolled back", "batch", b.ID, "err", rbErr)
			}
			return Preview{}, err
		}
		stored += n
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
	p.First, p.Skipped = nil, int64(len(res.Rows))-stored
	d.log().Info("data import committed", "batch", b.ID, "channel", b.Channel, "rows", stored, "skipped", p.Skipped)
	return p, nil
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
