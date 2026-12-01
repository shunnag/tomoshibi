// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shunnag/tomoshibi/internal/store"

	_ "modernc.org/sqlite" // database/sql driver "sqlite"
)

// FileName is the database file inside the data directory.
const FileName = "tomoshibi.db"

// LockName is the lock file that keeps a second process out of the data
// directory (DESIGN 9.1).
const LockName = "tomoshibi.lock"

// DefaultNativeStart is the default of ids.native_start (SPEC 1.2, C-34).
const DefaultNativeStart = 1_000_000

// DefaultReaders is the default size of the read-only connection pool
// (storage.sqlite_readers).
const DefaultReaders = 4

// Group commit bounds (DESIGN 9.1): a batch takes whatever is already
// queued, up to this many points; it never waits for more work.
const (
	maxBatchPoints = 500
	maxBatchOps    = 256
)

// ErrClosed is returned by writes issued after Close.
var ErrClosed = errors.New("sqlite: store closed")

// ErrLocked means another process holds the data directory.
var ErrLocked = errors.New("sqlite: data directory is in use by another process")

// LockDataDir takes the server's lock without opening or creating a database.
// Close the returned file to release the lock.
func LockDataDir(dir string) (*os.File, error) {
	f, err := lockDir(filepath.Join(dir, LockName))
	if err == nil && f == nil {
		return nil, fmt.Errorf("sqlite: directory locking: %w", errors.ErrUnsupported)
	}
	return f, err
}

func fileURI(path string) string {
	// Escape the native path before adding SQLite's connection parameters.
	return "file:" + (&url.URL{Path: path}).EscapedPath()
}

// Options configure Open.
type Options struct {
	// Dir is the data directory; the database is Dir/tomoshibi.db.
	Dir string
	// NativeStart is the first natively allocated id (0 = default).
	NativeStart int64
	// Synchronous is "normal" (default) or "full".
	Synchronous string
	// Readers is the size of the read-only connection pool (0 = 4).
	Readers int
}

// DB is an open SQLite store. It implements store.Store.
//
// Every mutation is a closure handed to one writer goroutine that owns the
// only writing connection. The goroutine takes whatever closures are queued
// (up to maxBatchPoints points), runs each inside its own savepoint of one
// transaction and answers every caller after the commit (group commit).
// Reads use a separate pool of query-only connections; in WAL mode they
// never block the writer and always see committed data.
type DB struct {
	w           *sql.DB // writer: one connection, used by the writer goroutine only
	db          *sql.DB // readers: query-only pool
	path        string
	nativeStart atomic.Int64
	lock        *os.File
	secret      []byte // instance secret (SecretsName): key of the lookup hashes

	ops  chan *op
	quit chan struct{}
	done chan struct{}

	mu     sync.RWMutex // guards closed against concurrent sends
	closed bool

	// seq is the next point sequence number; owned by the writer goroutine
	// (and Open before the goroutine starts).
	seq int64

	// writes counts the write operations queued since Open (WriteOps).
	writes atomic.Int64
}

// op is one unit of work for the writer goroutine.
type op struct {
	// fn runs inside the batch transaction (under its own savepoint when the
	// batch holds several ops).
	fn func(ctx context.Context, tx *sql.Tx) error
	// raw runs alone on the writer connection outside any transaction
	// (incremental vacuum).
	raw    func(ctx context.Context, c *sql.Conn) error
	weight int
	done   chan error
}

var _ store.Store = (*DB)(nil)

// Open opens (creating if needed) the database in o.Dir, takes the
// directory lock and applies all pending migrations.
func Open(ctx context.Context, o Options) (*DB, error) {
	if o.Dir == "" {
		return nil, errors.New("sqlite: empty data directory")
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("sqlite: create data directory: %w", err)
	}
	lock, err := lockDir(filepath.Join(o.Dir, LockName))
	if err != nil {
		return nil, err
	}
	sync := "NORMAL"
	if o.Synchronous == "full" {
		sync = "FULL"
	}
	path := filepath.Join(o.Dir, FileName)
	wq := url.Values{}
	for _, p := range []string{
		"busy_timeout(5000)", "foreign_keys(1)", "journal_mode(WAL)", "synchronous(" + sync + ")",
		"journal_size_limit(67108864)", "cache_size(-32000)", "temp_store(MEMORY)",
	} {
		wq.Add("_pragma", p)
	}
	wq.Set("_txlock", "immediate")
	w, err := sql.Open("sqlite", fileURI(path)+"?"+wq.Encode())
	if err != nil {
		_ = unlockDir(lock)
		return nil, err
	}
	w.SetMaxOpenConns(1)
	w.SetMaxIdleConns(1)
	w.SetConnMaxLifetime(0)
	w.SetConnMaxIdleTime(0)
	d := &DB{w: w, path: path, lock: lock, ops: make(chan *op, 1024), quit: make(chan struct{}), done: make(chan struct{})}
	n := o.NativeStart
	if n <= 0 {
		n = DefaultNativeStart
	}
	d.nativeStart.Store(n)
	fail := func(err error) (*DB, error) {
		_ = w.Close()
		_ = unlockDir(lock)
		return nil, err
	}
	if d.secret, err = loadSecret(o.Dir); err != nil {
		return fail(err)
	}
	if err := d.migrate(ctx); err != nil {
		return fail(err)
	}
	if err := d.reconcile(ctx); err != nil {
		return fail(err)
	}
	if d.seq, err = loadSeq(ctx, w); err != nil {
		return fail(err)
	}
	rq := url.Values{}
	for _, p := range []string{
		"busy_timeout(5000)", "foreign_keys(1)", "query_only(1)", "cache_size(-32000)", "temp_store(MEMORY)",
	} {
		rq.Add("_pragma", p)
	}
	r, err := sql.Open("sqlite", fileURI(path)+"?"+rq.Encode())
	if err != nil {
		return fail(err)
	}
	readers := o.Readers
	if readers <= 0 {
		readers = DefaultReaders
	}
	r.SetMaxOpenConns(readers)
	r.SetMaxIdleConns(readers)
	r.SetConnMaxIdleTime(0)
	r.SetConnMaxLifetime(0)
	d.db = r
	go d.loop()
	return d, nil
}

// reconcile rebuilds the lookup hashes when the instance secret changed
// since they were made (reconcileMACs), in its own transaction.
func (d *DB) reconcile(ctx context.Context) error {
	tx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := d.reconcileMACs(ctx, tx); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("sqlite: lookup hashes: %w", err)
	}
	return tx.Commit()
}

// loadSeq returns the next point sequence number: the persisted counter, or
// one past the largest stored seq for a database that has none yet.
func loadSeq(ctx context.Context, w *sql.DB) (int64, error) {
	var next int64
	err := w.QueryRowContext(ctx, "SELECT next FROM id_alloc WHERE kind = 'point_seq'").Scan(&next)
	if err == nil {
		return next, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if err := w.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) + 1 FROM points").Scan(&next); err != nil {
		return 0, err
	}
	return next, nil
}

// WriteOps returns the number of write operations (one transaction or
// savepoint each, whatever they change) queued since Open: diagnostics, and
// the tests that bound the writes of a request path (SPEC A5).
func (d *DB) WriteOps() int64 { return d.writes.Load() }

// Path returns the database file path.
func (d *DB) Path() string { return d.path }

// Close implements store.Store: it stops accepting writes, completes every
// queued write and releases the database and the directory lock.
func (d *DB) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	close(d.quit)
	d.mu.Unlock()
	<-d.done
	err := errors.Join(d.db.Close(), d.w.Close())
	return errors.Join(err, unlockDir(d.lock))
}

// write runs fn in the writer goroutine inside a transaction and returns
// after the commit. weight is the number of points fn stores (group-commit
// bound). fn must not call any method of the store that writes.
func (d *DB) write(ctx context.Context, weight int, fn func(ctx context.Context, tx *sql.Tx) error) error {
	return d.submit(ctx, &op{fn: fn, weight: weight})
}

// writeRaw runs fn alone on the writer connection outside a transaction.
func (d *DB) writeRaw(ctx context.Context, fn func(ctx context.Context, c *sql.Conn) error) error {
	return d.submit(ctx, &op{raw: fn})
}

func (d *DB) submit(ctx context.Context, o *op) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	o.done = make(chan error, 1)
	d.mu.RLock()
	if d.closed {
		d.mu.RUnlock()
		return ErrClosed
	}
	d.writes.Add(1)
	d.ops <- o
	d.mu.RUnlock()
	// The answer is awaited even when ctx ends meanwhile: once queued, the
	// write is carried out and the caller must learn whether it committed.
	return <-o.done
}

// loop is the writer goroutine.
func (d *DB) loop() {
	defer close(d.done)
	var carry *op
	for {
		first := carry
		carry = nil
		if first == nil {
			select {
			case first = <-d.ops:
			case <-d.quit:
				// No new sends can start; drain what is queued.
				for {
					select {
					case o := <-d.ops:
						d.run([]*op{o})
					default:
						return
					}
				}
			}
		}
		if first.raw != nil {
			d.run([]*op{first})
			continue
		}
		batch := []*op{first}
		weight := first.weight
	collect:
		for weight < maxBatchPoints && len(batch) < maxBatchOps {
			select {
			case o := <-d.ops:
				if o.raw != nil || weight+o.weight > maxBatchPoints {
					carry = o
					break collect
				}
				batch = append(batch, o)
				weight += o.weight
			default:
				break collect
			}
		}
		d.run(batch)
	}
}

// run executes one batch (or one raw op) and answers its callers. The
// store-lifetime context is used, never a caller's: a client that goes away
// must not roll back the work of the others.
func (d *DB) run(batch []*op) {
	ctx := context.Background()
	if o := batch[0]; o.raw != nil {
		c, err := d.w.Conn(ctx)
		if err == nil {
			err = o.raw(ctx, c)
			err = errors.Join(err, c.Close())
		}
		o.done <- err
		return
	}
	answer := func(errs []error) {
		for i, o := range batch {
			o.done <- errs[i]
		}
	}
	errs := make([]error, len(batch))
	fill := func(err error) []error {
		for i := range errs {
			errs[i] = err
		}
		return errs
	}
	tx, err := d.w.BeginTx(ctx, nil)
	if err != nil {
		answer(fill(err))
		return
	}
	if len(batch) == 1 {
		if err := runOp(ctx, tx, batch[0]); err != nil {
			_ = tx.Rollback()
			answer([]error{err})
			return
		}
	} else {
		for i, o := range batch {
			if _, err := tx.ExecContext(ctx, "SAVEPOINT op"); err != nil {
				_ = tx.Rollback()
				answer(fill(err))
				return
			}
			errs[i] = runOp(ctx, tx, o)
			if errs[i] != nil {
				if _, err := tx.ExecContext(ctx, "ROLLBACK TO op"); err != nil {
					_ = tx.Rollback()
					answer(fill(err))
					return
				}
			}
			if _, err := tx.ExecContext(ctx, "RELEASE op"); err != nil {
				_ = tx.Rollback()
				answer(fill(err))
				return
			}
		}
	}
	if err := tx.Commit(); err != nil {
		answer(fill(err))
		return
	}
	answer(errs)
}

// runOp calls the op's closure, turning a panic into an error so that one
// faulty closure cannot stop the writer goroutine.
func runOp(ctx context.Context, tx *sql.Tx, o *op) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("sqlite: write panicked: %v", r)
		}
	}()
	return o.fn(ctx, tx)
}

// nextSeq reserves n point sequence numbers inside tx and returns the first.
// Called only from the writer goroutine.
func (d *DB) nextSeq(ctx context.Context, tx *sql.Tx, n int) (int64, error) {
	first := d.seq
	d.seq += int64(n)
	_, err := tx.ExecContext(ctx, "INSERT INTO id_alloc(kind, next) VALUES ('point_seq', ?) ON CONFLICT(kind) DO UPDATE SET next = excluded.next", d.seq)
	return first, err
}

// Users implements store.Store.
func (d *DB) Users() store.Users { return users{d} }

// Sessions implements store.Store.
func (d *DB) Sessions() store.Sessions { return sessions{d} }

// Channels implements store.Store.
func (d *DB) Channels() store.Channels { return channels{d} }

// Points implements store.Store.
func (d *DB) Points() store.Points { return points{d} }

// Boards implements store.Store.
func (d *DB) Boards() store.Boards { return boards{d} }

// Monitors implements store.Store.
func (d *DB) Monitors() store.Monitors { return monitors{d} }

// Notify implements store.Store.
func (d *DB) Notify() store.Notify { return notify{d} }

// Imports implements store.Store.
func (d *DB) Imports() store.Imports { return imports{d} }

// Settings implements store.Store.
func (d *DB) Settings() store.Settings { return settings{d} }

// Maintenance implements store.Store.
func (d *DB) Maintenance() store.Maintenance { return maintenance{d} }

func ms(t time.Time) int64 { return t.UnixMilli() }

func fromMs(v int64) time.Time { return time.UnixMilli(v).UTC() }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// nullID maps 0 to NULL.
func nullID(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// nullTime maps nil to NULL.
func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return ms(*t)
}

func timePtr(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := fromMs(v.Int64)
	return &t
}

// isConstraint reports whether err is an SQLite constraint violation.
func isConstraint(err error) bool {
	var ce interface{ Code() int }
	if errors.As(err, &ce) {
		return ce.Code()&0xff == 19 // SQLITE_CONSTRAINT and its extended codes
	}
	return false
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

// mustAffect turns "no row changed" into ErrNotFound.
func mustAffect(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// limitOffset renders a page as LIMIT/OFFSET (PerPage 0 = all).
func limitOffset(p store.Page) string {
	if p.PerPage <= 0 {
		return ""
	}
	page := p.Page
	if page < 1 {
		page = 1
	}
	return " LIMIT " + strconv.Itoa(p.PerPage) + " OFFSET " + strconv.Itoa((page-1)*p.PerPage)
}
