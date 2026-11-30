// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Free space, leftovers and warnings of backups (review: backups ignore
// the free-space guard; a crash leaves the uncompressed snapshot).

// Warning codes of Manager.Warnings (components/schemas/SystemInfo
// backupWarnings).
const (
	// WarnInsufficientSpace: the last backup was refused for lack of free
	// space (no backup has been written since).
	WarnInsufficientSpace = "insufficient_space"
	// WarnFutureBackup: a scheduled backup's name carries a time after now;
	// the schedule ignores it.
	WarnFutureBackup = "future_backup"
)

// SpaceError: the volume of the backup directory has less free space than
// a backup needs, the size of the database plus storage.min_free_bytes.
type SpaceError struct {
	Dir        string
	Free, Need uint64
}

func (e *SpaceError) Error() string {
	return fmt.Sprintf("backup: not enough free space in %s: %d bytes free, %d needed (the size of the database plus storage.min_free_bytes)",
		e.Dir, e.Free, e.Need)
}

// leftoverRE matches the temporary files of Create: the uncompressed
// snapshot with the journals SQLite may leave beside it, and the archive
// before it is renamed.
var leftoverRE = regexp.MustCompile(`^\.tmp-[0-9a-f]{16}\.(?:db|db-journal|db-wal|db-shm|tar\.gz)$`)

// removeLeftovers deletes the temporary files of interrupted backups in
// dir (regular files whose names Create writes) and returns their names.
// The caller holds the busy flag, so no backup of this manager is writing
// them.
func removeLeftovers(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("backup: %w", err)
	}
	var removed []string
	var errs []error
	for _, e := range entries {
		if !e.Type().IsRegular() || !leftoverRE.MatchString(e.Name()) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		removed = append(removed, e.Name())
	}
	return removed, errors.Join(errs...)
}

// CleanLeftovers deletes the temporary files that interrupted backups
// (a crash or power loss while a backup was written) left in the backup
// directory, and returns their names. ErrBusy while a backup is written.
func (m *Manager) CleanLeftovers() ([]string, error) {
	if !m.acquire() {
		return nil, ErrBusy
	}
	defer m.release()
	return removeLeftovers(m.Dir())
}

// acquire sets the busy flag; false when it is set already.
func (m *Manager) acquire() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy {
		return false
	}
	m.busy = true
	return true
}

func (m *Manager) release() {
	m.mu.Lock()
	m.busy = false
	m.mu.Unlock()
}

// databaseBytes is the size of the database files of the data directory
// (with a write-ahead log), an upper bound of the snapshot.
func (m *Manager) databaseBytes() uint64 {
	var n uint64
	for _, suffix := range []string{"", "-wal"} {
		if fi, err := os.Stat(filepath.Join(m.o.DataDir, DatabaseName+suffix)); err == nil && fi.Mode().IsRegular() {
			n += uint64(fi.Size())
		}
	}
	return n
}

// checkSpace returns a *SpaceError when the volume of dir has less free
// space than a backup needs, and records the outcome for Warnings. A
// volume that cannot be measured passes.
func (m *Manager) checkSpace(dir string) error {
	if m.o.FreeBytes == nil {
		return nil
	}
	free, err := m.o.FreeBytes(dir)
	if err != nil {
		return nil
	}
	need := m.databaseBytes() + uint64(max(m.o.MinFreeBytes, 0))
	if free >= need {
		return nil
	}
	se := &SpaceError{Dir: dir, Free: free, Need: need}
	m.mu.Lock()
	m.short = se
	m.mu.Unlock()
	return se
}

// Warnings returns the conditions an administrator should know about
// (WarnInsufficientSpace, WarnFutureBackup).
func (m *Manager) Warnings() []string {
	out := []string{}
	m.mu.Lock()
	short := m.short != nil
	m.mu.Unlock()
	if short {
		out = append(out, WarnInsufficientSpace)
	}
	if list, err := m.List(); err == nil {
		now := m.o.Now()
		for _, b := range list {
			if b.Kind == KindScheduled && b.Created.After(now) {
				out = append(out, WarnFutureBackup)
				break
			}
		}
	}
	return out
}

// RotateToFree makes room for the next scheduled backup when the backup
// directory lacks shortfall bytes: it deletes the scheduled backups that
// the rotation after that backup would delete (Rotate with keepDaily and
// keepWeekly, counting the next backup as written now), but only when
// they free at least shortfall bytes, and never the newest existing
// scheduled backup (it stays until the new one exists). It reports the
// names deleted and whether they freed enough.
func (m *Manager) RotateToFree(shortfall uint64, keepDaily, keepWeekly int, loc *time.Location) ([]string, bool, error) {
	list, err := m.List() // newest first
	if err != nil {
		return nil, false, err
	}
	now := m.o.Now()
	sched := []Info{{Created: now.UTC().Truncate(time.Second), Kind: KindScheduled}} // the next backup
	for _, b := range list {
		if b.Kind == KindScheduled && !b.Created.After(now) {
			sched = append(sched, b)
		}
	}
	if len(sched) < 2 {
		return nil, false, nil
	}
	keep := keptScheduled(sched, keepDaily, keepWeekly, loc)
	keep[sched[1].Name] = true
	var victims []string
	var freed uint64
	for _, b := range sched[1:] {
		if !keep[b.Name] {
			victims = append(victims, b.Name)
			freed += uint64(max(b.Bytes, 0))
		}
	}
	if len(victims) == 0 || freed < shortfall {
		return nil, false, nil
	}
	var deleted []string
	for _, name := range victims {
		if err := m.Delete(name); err != nil {
			return deleted, false, err
		}
		deleted = append(deleted, name)
	}
	return deleted, true, nil
}
