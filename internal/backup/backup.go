// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Archive members besides the database snapshot: the bootstrap file and
// the instance secret (DESIGN 17.1). Missing files are skipped.
const (
	DatabaseName = "tomoshibi.db"
	ConfigName   = "tomoshibi.toml"
	SecretsName  = "secrets.key"
)

// Kinds of backups (components/schemas/Backup).
const (
	KindManual       = "manual"
	KindScheduled    = "scheduled"
	KindPreMigration = "pre-migration"
)

// Errors of the manager.
var (
	// ErrBusy: another backup is being written.
	ErrBusy = errors.New("backup: a backup is already being written")
	// ErrNotFound: no backup has that name (or the name is not one this
	// package writes).
	ErrNotFound = errors.New("backup: no such backup")
)

// nameRE matches the names Create writes; nothing else is listed, opened
// or deleted, so a request can never name a file outside the directory.
var nameRE = regexp.MustCompile(`^tomoshibi-(\d{8}-\d{6})Z(?:-(\d{1,4}))?-(manual|scheduled|pre-migration)\.tar\.gz$`)

// Info describes one backup archive.
type Info struct {
	Name    string
	Bytes   int64
	Created time.Time
	Kind    string
}

// Options configure New.
type Options struct {
	// DataDir is the data directory (tomoshibi.toml and secrets.key).
	DataDir string
	// Dir returns the backup directory (backup.dir; "" = <data>/backups, a
	// relative path is below the data directory). Read at every call.
	Dir func() string
	// Snapshot writes a consistent copy of the database to a new file
	// (store.Maintenance.Snapshot: VACUUM INTO).
	Snapshot func(ctx context.Context, path string) error
	// Now defaults to time.Now.
	Now func() time.Time
	// --- last-data: free space ---
	// FreeBytes measures the free space of the volume of a directory; nil
	// or an error = not measured (backups are not refused).
	FreeBytes func(dir string) (uint64, error)
	// MinFreeBytes is storage.min_free_bytes: a backup needs the size of
	// the database plus this much free in the backup directory's volume.
	MinFreeBytes int64
	// --- end last-data ---
}

// Manager writes, lists, opens and deletes backup archives (.tar.gz with
// the database snapshot, tomoshibi.toml and secrets.key; files 0600, the
// directory 0700). One backup is written at a time.
type Manager struct {
	o    Options
	mu   sync.Mutex
	busy bool
	// short is the refusal of the last backup for lack of space, nil once
	// a backup was written (last-data).
	short *SpaceError
}

// New returns a manager.
func New(o Options) *Manager {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Dir == nil {
		o.Dir = func() string { return "" }
	}
	return &Manager{o: o}
}

// Dir returns the backup directory.
func (m *Manager) Dir() string {
	d := m.o.Dir()
	switch {
	case d == "":
		return filepath.Join(m.o.DataDir, "backups")
	case filepath.IsAbs(d):
		return filepath.Clean(d)
	}
	return filepath.Join(m.o.DataDir, d)
}

// Within reports whether the backup directory dir (a backup.dir value:
// "" for <data>/backups, a path relative to the data directory, or an
// absolute path) lies within dataDir. The admin API accepts only such
// values: an archive holds the database and secrets.key, so a hijacked
// administrator session must not be able to drop it anywhere on the host
// (other places are set in tomoshibi.toml or the environment).
func Within(dataDir, dir string) bool {
	if dir == "" {
		return true
	}
	p := dir
	if !filepath.IsAbs(p) {
		p = filepath.Join(dataDir, p)
	}
	rel, err := filepath.Rel(filepath.Clean(dataDir), filepath.Clean(p))
	return err == nil && !filepath.IsAbs(rel) && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// --- last-data: reserved folders ---

// reservedDirs are the folders of the data directory whose contents other
// parts of the server delete or replace: the import area (the hourly purge
// removes what is not a waiting preview), the ACME account and
// certificates and the self-signed certificate. A backup directory there
// would lose its archives.
var reservedDirs = []string{"imports", "acme", "tls"}

// Reserved reports whether the backup directory dir (a backup.dir value
// as Within takes it) is one of the reserved folders of dataDir or lies
// below one. Names are compared without regard to case (case-insensitive
// file systems on macOS and Windows).
func Reserved(dataDir, dir string) bool {
	if dir == "" {
		return false
	}
	p := dir
	if !filepath.IsAbs(p) {
		p = filepath.Join(dataDir, p)
	}
	rel, err := filepath.Rel(filepath.Clean(dataDir), filepath.Clean(p))
	if err != nil || rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	for _, r := range reservedDirs {
		if strings.EqualFold(first, r) {
			return true
		}
	}
	return false
}

// --- end last-data ---

// ValidName reports whether name is the name of a backup archive.
func ValidName(name string) bool { return nameRE.MatchString(name) }

// Create writes a new backup of kind and returns it. ErrBusy while
// another one is written. It first removes the leftovers of interrupted
// backups and needs the size of the database plus MinFreeBytes free in
// the backup directory's volume (*SpaceError otherwise). The snapshot is
// created 0600 before the database is copied into it.
func (m *Manager) Create(ctx context.Context, kind string) (Info, error) {
	switch kind {
	case KindManual, KindScheduled, KindPreMigration:
	default:
		return Info{}, fmt.Errorf("backup: unknown kind %q", kind)
	}
	if !m.acquire() {
		return Info{}, ErrBusy
	}
	defer m.release()

	dir := m.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Info{}, fmt.Errorf("backup: %w", err)
	}
	// --- last-data: leftovers of interrupted backups, then free space ---
	_, _ = removeLeftovers(dir) // best effort; CleanLeftovers reports at start
	if err := m.checkSpace(dir); err != nil {
		return Info{}, err
	}
	// --- end last-data ---
	now := m.o.Now().UTC()
	tmp := filepath.Join(dir, ".tmp-"+randomHex())
	snap := tmp + ".db"
	defer func() { _ = os.Remove(snap) }()
	// --- last-data: the snapshot file exists, private, before the copy
	// (VACUUM INTO accepts an empty file and keeps its mode) ---
	if f, err := os.OpenFile(snap, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err != nil {
		return Info{}, fmt.Errorf("backup: %w", err)
	} else if err := f.Close(); err != nil {
		return Info{}, fmt.Errorf("backup: %w", err)
	}
	// --- end last-data ---
	if err := m.o.Snapshot(ctx, snap); err != nil {
		return Info{}, fmt.Errorf("backup: snapshot: %w", err)
	}
	if err := os.Chmod(snap, 0o600); err != nil { // last-data
		return Info{}, fmt.Errorf("backup: %w", err)
	}
	arch := tmp + ".tar.gz"
	if err := m.writeArchive(arch, snap, now); err != nil {
		_ = os.Remove(arch)
		return Info{}, err
	}
	name, err := m.place(dir, arch, now, kind)
	if err != nil {
		_ = os.Remove(arch)
		return Info{}, err
	}
	fi, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		return Info{}, fmt.Errorf("backup: %w", err)
	}
	m.mu.Lock()
	m.short = nil // last-data
	m.mu.Unlock()
	return Info{Name: name, Bytes: fi.Size(), Created: now.Truncate(time.Second), Kind: kind}, nil
}

// place renames the finished archive to a free name of its second.
func (m *Manager) place(dir, arch string, now time.Time, kind string) (string, error) {
	stamp := now.Format("20060102-150405")
	for i := 1; i < 10000; i++ {
		name := "tomoshibi-" + stamp + "Z-" + kind + ".tar.gz"
		if i > 1 {
			name = "tomoshibi-" + stamp + "Z-" + strconv.Itoa(i) + "-" + kind + ".tar.gz"
		}
		final := filepath.Join(dir, name)
		if _, err := os.Lstat(final); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("backup: %w", err)
		}
		// Link fails when the name was taken meanwhile; rename would replace.
		if err := os.Link(arch, final); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			return "", fmt.Errorf("backup: %w", err)
		}
		_ = os.Remove(arch)
		return name, nil
	}
	return "", errors.New("backup: no free name")
}

func randomHex() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// writeArchive writes the gzip-compressed tar of the snapshot and the
// data directory's configuration files to path (mode 0600).
func (m *Manager) writeArchive(path, snap string, now time.Time) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("backup: %w", cerr)
		}
	}()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	members := []struct{ name, src string }{
		{DatabaseName, snap},
		{ConfigName, filepath.Join(m.o.DataDir, ConfigName)},
		{SecretsName, filepath.Join(m.o.DataDir, SecretsName)},
	}
	for i, mb := range members {
		if err := addFile(tw, mb.name, mb.src, now); err != nil {
			if i > 0 && errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return fmt.Errorf("backup: %s: %w", mb.name, err)
		}
	}
	if err := tw.Close(); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	return nil
}

func addFile(tw *tar.Writer, name, src string, now time.Time) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", src)
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: fi.Size(), ModTime: now, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err = io.CopyN(tw, f, fi.Size())
	return err
}

// List returns the backups, newest first.
func (m *Manager) List() ([]Info, error) {
	entries, err := os.ReadDir(m.Dir())
	if errors.Is(err, fs.ErrNotExist) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}
	out := []Info{}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		info, ok := parseName(e.Name())
		if !ok {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		info.Bytes = fi.Size()
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.After(out[j].Created)
		}
		return out[i].Name > out[j].Name
	})
	return out, nil
}

func parseName(name string) (Info, bool) {
	m := nameRE.FindStringSubmatch(name)
	if m == nil {
		return Info{}, false
	}
	t, err := time.Parse("20060102-150405", m[1])
	if err != nil {
		return Info{}, false
	}
	return Info{Name: name, Created: t.UTC(), Kind: m[3]}, true
}

// Open opens a backup for reading. ErrNotFound for a name that is not a
// backup archive or does not exist.
func (m *Manager) Open(name string) (*os.File, Info, error) {
	info, ok := parseName(name)
	if !ok {
		return nil, Info{}, ErrNotFound
	}
	f, err := os.Open(filepath.Join(m.Dir(), name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, Info{}, ErrNotFound
	}
	if err != nil {
		return nil, Info{}, fmt.Errorf("backup: %w", err)
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, Info{}, ErrNotFound
	}
	info.Bytes = fi.Size()
	return f, info, nil
}

// Delete removes a backup.
func (m *Manager) Delete(name string) error {
	if !ValidName(name) {
		return ErrNotFound
	}
	err := os.Remove(filepath.Join(m.Dir(), name))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	return nil
}

// Last returns the newest backup, or false when there is none.
func (m *Manager) Last() (Info, bool) {
	list, err := m.List()
	if err != nil || len(list) == 0 {
		return Info{}, false
	}
	return list[0], true
}
