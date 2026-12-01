// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// Bounds of the members of a backup during a restore.
const (
	// secretLen is the size of secrets.key.
	secretLen = 32
	// maxConfigBytes bounds tomoshibi.toml.
	maxConfigBytes = 1 << 20
	// restoreReserve is the free space a restore leaves on the volume of
	// the data directory's parent besides the database it unpacks there.
	restoreReserve = 64 << 20
)

// carried are the entries of a replaced data directory that a restore
// with force moves into the restored directory when the backup has none
// of its own: the backup archives, the ACME account and certificates, the
// self-signed certificate and the bootstrap file. A backup never holds
// the folders, and holds tomoshibi.toml only when the instance had one.
// The folder of the replaced instance's backup.dir is carried as well
// when it lies within the data directory (backupDirEntry).
var carried = []string{"backups", "acme", "tls", ConfigName}

// rename moves an entry during the carry-over (tests replace it).
var rename = os.Rename

// RestoreOptions configure Restore.
type RestoreOptions struct {
	// From is a backup archive, an unpacked backup directory or a SQLite
	// snapshot file (with secrets.key and tomoshibi.toml beside it).
	From string
	// Data is the destination data directory.
	Data string
	// Force replaces a populated Tomoshibi data directory (one that holds
	// tomoshibi.db); its previous contents are kept beside it.
	Force bool
	// FreeBytes measures the free space of a volume; nil or an error =
	// the database member is not bounded by the free space.
	FreeBytes func(dir string) (uint64, error)
	// BackupDir is backup.dir of the replaced instance when tomoshibi.toml
	// or the environment sets it (nil: not set there; Restore then reads
	// the value stored in the replaced database, as the server would).
	// When it lies within the data directory, outside its reserved
	// folders, the folder that holds it is carried over like backups.
	BackupDir *string
}

// Result describes a restore.
type Result struct {
	// Data is the restored data directory (absolute).
	Data string
	// Previous is the retained copy of a directory that Force replaced
	// ("" when the destination was empty or new).
	Previous string
	// Carried are the entries moved from Previous into Data (see carried).
	Carried []string
	// NotCarried are the entries that stayed in Previous because they
	// could not be moved (Restore then returns a *CarryError).
	NotCarried []CarryFailure
}

// CarryFailure is an entry of the replaced data directory that could not
// be moved into the restored one.
type CarryFailure struct {
	Name string
	Err  error
	// MountPoint: the move failed with EBUSY or EXDEV, as it does for a
	// mount point (another volume); it stays mounted inside Previous.
	MountPoint bool
}

// CarryError: the restore itself is complete (Data holds the restored
// instance, Previous the replaced one), but some entries of the replaced
// directory could not be carried over and remain in Previous, to be moved
// by hand.
type CarryError struct {
	Data, Previous string
	Carried        []string
	NotCarried     []CarryFailure
}

func (e *CarryError) Error() string {
	var parts []string
	for _, f := range e.NotCarried {
		parts = append(parts, fmt.Sprintf("%s (%v)", f.Name, f.Err))
	}
	return fmt.Sprintf("restored %s, but could not move from the previous data %s: %s", e.Data, e.Previous, strings.Join(parts, ", "))
}

func (e *CarryError) Unwrap() []error {
	out := make([]error, 0, len(e.NotCarried))
	for _, f := range e.NotCarried {
		out = append(out, f.Err)
	}
	return out
}

// ForeignDirError: Force was given for a populated directory that is not
// a Tomoshibi data directory (it has no tomoshibi.db).
type ForeignDirError struct {
	Dir   string
	Found []string // some of its entries
	More  int      // entries not listed
}

func (e *ForeignDirError) Error() string {
	list := strings.Join(e.Found, ", ")
	if e.More > 0 {
		list += fmt.Sprintf(" and %d more", e.More)
	}
	return fmt.Sprintf("%s is not a Tomoshibi data directory (it has no %s but holds %s); restore into an empty or new directory, or name the data directory itself",
		e.Dir, DatabaseName, list)
}

// NotEmptyError: the destination is populated and Force was not given.
type NotEmptyError struct{ Dir string }

func (e *NotEmptyError) Error() string {
	return fmt.Sprintf("data directory %s is not empty; use --force to replace it", e.Dir)
}

// MemberError: a member of the backup exceeds its bound.
type MemberError struct {
	Name   string
	Bytes  int64
	Reason string
}

func (e *MemberError) Error() string {
	return fmt.Sprintf("%s in the backup holds %d bytes: %s", e.Name, e.Bytes, e.Reason)
}

// Restore installs a verified archive, unpacked backup, or SQLite snapshot
// as the data directory o.Data. The destination is checked first, before
// anything is unpacked: a populated directory needs o.Force and must be a
// Tomoshibi data directory, and its server lock is taken (sqlite.ErrLocked
// while a server uses it) and held until the end. The backup is unpacked
// beside the destination (members bounded), verified and migrated, then
// published. When o.Force replaced a populated directory, Result.Previous
// names its retained copy, and the entries of carried (with the folder of
// the replaced instance's backup.dir) that the backup lacks are moved from
// there into the restored directory. Every entry is tried; those that
// cannot be moved are returned in a *CarryError after the restore itself
// has completed.
func Restore(ctx context.Context, o RestoreOptions) (res Result, err error) {
	if o.From == "" || o.Data == "" {
		return res, errors.New("restore requires a backup source and a data directory")
	}
	data, err := filepath.Abs(o.Data)
	if err != nil {
		return res, err
	}
	res.Data = data
	parent := filepath.Dir(data)
	if parent == data {
		return res, errors.New("cannot restore over a filesystem root")
	}
	populated, lock, err := checkDestination(data, o.Force)
	if err != nil {
		return res, err
	}
	if lock != nil {
		defer func() { _ = lock.Close() }()
	}
	// The folder of the replaced instance's backup.dir, read while that
	// instance is still in place (its server lock is held).
	var backupEntry string
	if populated {
		backupEntry = backupDirEntry(ctx, data, o.BackupDir)
	}

	stage, err := os.MkdirTemp(parent, ".tomoshibi-restore-")
	if err != nil {
		return res, err
	}
	defer func() {
		if res.Previous != stage {
			err = errors.Join(err, os.RemoveAll(stage))
		}
	}()
	if err := os.Chmod(stage, 0o700); err != nil {
		return res, err
	}
	var maxDB int64 = -1
	if o.FreeBytes != nil {
		if free, err := o.FreeBytes(parent); err == nil {
			maxDB = max(int64(min(free, 1<<62))-restoreReserve, 0)
		}
	}
	if err := unpack(o.From, stage, maxDB); err != nil {
		return res, fmt.Errorf("read backup: %w", err)
	}
	if err := sqlite.CheckSnapshot(ctx, stage); err != nil {
		return res, err
	}
	db, err := sqlite.Open(ctx, sqlite.Options{Dir: stage})
	if err != nil {
		return res, fmt.Errorf("open restored store: %w", err)
	}
	if err := db.Close(); err != nil {
		return res, err
	}
	if err := os.Remove(filepath.Join(stage, sqlite.LockName)); err != nil {
		return res, err
	}
	// Open may have migrated the database or generated a key. Flush the
	// final bytes after the last SQLite connection has closed.
	files, err := os.ReadDir(stage)
	if err != nil {
		return res, err
	}
	staged := map[string]bool{}
	for _, file := range files {
		staged[file.Name()] = true
		path := filepath.Join(stage, file.Name())
		if err := os.Chmod(path, 0o600); err != nil {
			return res, err
		}
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return res, err
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return res, err
		}
	}
	if err := syncDir(stage); err != nil {
		return res, err
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	res.Previous, err = install(stage, data, populated)
	if err != nil || res.Previous == "" {
		return res, err
	}
	// Keep the state the backup does not carry with the restored data:
	// moved within one file system, so nothing is copied. Every entry is
	// tried: one that cannot be moved stays in Previous and is reported.
	names := carried
	if backupEntry != "" {
		names = append(append([]string{}, carried...), backupEntry)
	}
	for _, name := range names {
		if staged[name] {
			continue
		}
		from := filepath.Join(res.Previous, name)
		_, lerr := os.Lstat(from)
		if errors.Is(lerr, fs.ErrNotExist) {
			continue
		}
		merr := lerr
		if merr == nil {
			merr = rename(from, filepath.Join(data, name))
		}
		if merr == nil {
			res.Carried = append(res.Carried, name)
			continue
		}
		res.NotCarried = append(res.NotCarried, CarryFailure{Name: name, Err: merr,
			MountPoint: errors.Is(merr, syscall.EBUSY) || errors.Is(merr, syscall.EXDEV)})
	}
	if len(res.Carried) > 0 {
		err = errors.Join(syncDir(data), syncDir(res.Previous))
	}
	if len(res.NotCarried) > 0 {
		return res, errors.Join(&CarryError{Data: data, Previous: res.Previous, Carried: res.Carried, NotCarried: res.NotCarried}, err)
	}
	return res, err
}

// backupDirEntry returns the entry of the data directory data that holds
// the backup directory of the instance in it, when that lies within data
// and is not already carried: backup.dir from pinned (tomoshibi.toml or
// the environment; nil = not pinned) or else as stored in its database.
// As the server does, a stored value outside data, and any value inside
// a reserved folder, leaves the backups in the default folder. "" when
// there is nothing more to carry.
func backupDirEntry(ctx context.Context, data string, pinned *string) string {
	var dir string
	if pinned != nil {
		dir = *pinned
	} else {
		raw, ok, err := sqlite.StoredSetting(ctx, data, config.KeyBackupDir)
		if err != nil || !ok || json.Unmarshal([]byte(raw), &dir) != nil {
			return ""
		}
	}
	if dir == "" || !Within(data, dir) || Reserved(data, dir) {
		return ""
	}
	p := dir
	if !filepath.IsAbs(p) {
		p = filepath.Join(data, p)
	}
	rel, err := filepath.Rel(filepath.Clean(data), filepath.Clean(p))
	if err != nil || rel == "." {
		return ""
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	for _, name := range append([]string{DatabaseName, DatabaseName + "-wal", DatabaseName + "-shm", DatabaseName + "-journal",
		SecretsName, sqlite.LockName}, carried...) {
		if strings.EqualFold(first, name) {
			return ""
		}
	}
	return first
}

// checkDestination checks the destination data directory before anything
// is unpacked. It reports whether the directory is populated and, for a
// populated one, holds its server lock (the caller closes it).
func checkDestination(data string, force bool) (populated bool, lock *os.File, err error) {
	info, err := os.Lstat(data)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	if !info.IsDir() {
		return false, nil, fmt.Errorf("restore destination %s is not a directory", data)
	}
	entries, err := os.ReadDir(data)
	if err != nil {
		return false, nil, err
	}
	if len(entries) == 0 {
		// Not locked: the lock file would populate it. The publishing
		// rename refuses a directory populated meanwhile.
		return false, nil, nil
	}
	hasLock, hasDB := false, false
	for _, entry := range entries {
		switch entry.Name() {
		case sqlite.LockName:
			if !entry.Type().IsRegular() {
				return true, nil, fmt.Errorf("%s is not a regular lock file", filepath.Join(data, entry.Name()))
			}
			hasLock = true
		case DatabaseName:
			hasDB = entry.Type().IsRegular()
		}
	}
	if !hasLock && !force {
		return true, nil, &NotEmptyError{Dir: data}
	}
	if force && !hasDB {
		// Nothing is written into a directory that is not ours.
		fe := &ForeignDirError{Dir: data}
		for _, e := range entries {
			if len(fe.Found) == 5 {
				fe.More = len(entries) - 5
				break
			}
			fe.Found = append(fe.Found, e.Name())
		}
		return true, nil, fe
	}
	lock, err = sqlite.LockDataDir(data)
	if err != nil {
		return true, nil, err
	}
	if !force {
		_ = lock.Close()
		return true, nil, &NotEmptyError{Dir: data}
	}
	return true, lock, nil
}

// unpack writes the members of the backup at from into stage. maxDB
// bounds the database member (-1 = unbounded).
func unpack(from, stage string, maxDB int64) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return copySnapshot(filepath.Join(from, DatabaseName), stage, maxDB)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", from)
	}
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReader(f)
	const magic = "SQLite format 3\x00"
	if prefix, _ := r.Peek(len(magic)); string(prefix) == magic {
		return copySnapshot(from, stage, maxDB)
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			// tar EOF can precede the gzip checksum and length trailer.
			_, err = io.Copy(io.Discard, gz)
			return err
		}
		if err != nil {
			return err
		}
		switch h.Name {
		case DatabaseName, ConfigName, SecretsName:
		default:
			return fmt.Errorf("unexpected archive member %q", h.Name)
		}
		if h.Typeflag != tar.TypeReg {
			return fmt.Errorf("archive member %q is not a regular file", h.Name)
		}
		if err := checkMember(h.Name, h.Size, maxDB); err != nil {
			return err
		}
		if err := writeMember(stage, h.Name, tr); err != nil {
			return err
		}
	}
}

// checkMember bounds a member before it is written: secrets.key is 32
// bytes, tomoshibi.toml at most 1 MiB, the database at most maxDB (the
// free space less a reserve; -1 = unbounded).
func checkMember(name string, size, maxDB int64) error {
	switch {
	case name == SecretsName && size != secretLen:
		return &MemberError{Name: name, Bytes: size, Reason: fmt.Sprintf("want %d", secretLen)}
	case name == ConfigName && size > maxConfigBytes:
		return &MemberError{Name: name, Bytes: size, Reason: fmt.Sprintf("more than %d", maxConfigBytes)}
	case name == DatabaseName && maxDB >= 0 && size > maxDB:
		return &MemberError{Name: name, Bytes: size,
			Reason: fmt.Sprintf("more than the free space beside the data directory allows (%d bytes, keeping %d MiB free)", maxDB, restoreReserve>>20)}
	}
	return nil
}

func copySnapshot(snapshot, stage string, maxDB int64) error {
	// A live database or hot rollback journal is not a standalone snapshot.
	for _, suffix := range []string{"-wal", "-journal"} {
		if _, err := os.Lstat(snapshot + suffix); err == nil {
			return fmt.Errorf("%s has a %s sidecar; use a completed snapshot", snapshot, suffix)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, name := range []string{DatabaseName, ConfigName, SecretsName} {
		path := filepath.Join(filepath.Dir(snapshot), name)
		if name == DatabaseName {
			path = snapshot
		}
		info, err := os.Lstat(path)
		if name != DatabaseName && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		if err := checkMember(name, info.Size(), maxDB); err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		// The size may change while the file is read: copy at most what
		// was checked.
		if err := errors.Join(writeMember(stage, name, io.LimitReader(f, info.Size())), f.Close()); err != nil {
			return err
		}
	}
	return nil
}

func writeMember(stage, name string, r io.Reader) error {
	f, err := os.OpenFile(filepath.Join(stage, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Chmod(0o600), f.Close())
}
