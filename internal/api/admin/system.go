// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package admin

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/core"
)

// systemJSON is components/schemas/SystemInfo.
type systemJSON struct {
	Version       string  `json:"version"`
	GoVersion     string  `json:"goVersion"`
	Schema        int     `json:"schema"`
	DatabaseBytes int64   `json:"databaseBytes"`
	Points        int64   `json:"points"`
	Channels      int64   `json:"channels"`
	Users         int64   `json:"users"`
	Boards        int64   `json:"boards"`
	DataDir       string  `json:"dataDir"`
	DataDirBytes  int64   `json:"dataDirBytes"`
	FreeBytes     *int64  `json:"freeBytes,omitempty"`
	BackupDir     string  `json:"backupDir"`
	LastBackup    *string `json:"lastBackup"`
	Started       string  `json:"started"`
	UptimeSeconds int64   `json:"uptimeSeconds"`
	// --- fix-auth ---
	PublicURLWarning bool `json:"publicUrlWarning"`
	// --- end fix-auth ---
	// --- last-data ---
	BackupWarnings    []string `json:"backupWarnings,omitempty"`
	RetentionWarnings []string `json:"retentionWarnings,omitempty"`
	// --- end last-data ---
}

// dirBytes sums the sizes of the regular files below dir.
func dirBytes(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable parts are skipped
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func (h *Handlers) system(w http.ResponseWriter, r *http.Request, _ httpx.Principal) {
	ctx := r.Context()
	schema, err := h.Store.Maintenance().SchemaVersion(ctx)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	st, err := h.Store.Maintenance().Stats(ctx)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	now := h.Clock.Now()
	out := systemJSON{Version: h.Version, GoVersion: runtime.Version(), Schema: schema, DatabaseBytes: st.SizeBytes,
		Points: st.Points, Channels: st.Channels, Users: st.Users, Boards: st.Boards, DataDir: h.DataDir,
		DataDirBytes: dirBytes(h.DataDir), Started: httpx.Time(h.Started), UptimeSeconds: int64(now.Sub(h.Started).Seconds())}
	if h.FreeBytes != nil {
		if free, err := h.FreeBytes(h.DataDir); err == nil {
			f := int64(min(free, uint64(1<<63-1)))
			out.FreeBytes = &f
		}
	}
	if h.PublicURLWarning != nil { // --- fix-auth ---
		out.PublicURLWarning = h.PublicURLWarning()
	}
	if h.RetentionWarnings != nil { // --- last-data ---
		out.RetentionWarnings = h.RetentionWarnings()
	}
	if h.Backups != nil {
		out.BackupDir = h.Backups.Dir()
		out.BackupWarnings = h.Backups.Warnings() // last-data
		if b, ok := h.Backups.Last(); ok {
			t := httpx.Time(b.Created)
			out.LastBackup = &t
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// backupJSON is components/schemas/Backup.
type backupJSON struct {
	Name    string `json:"name"`
	Bytes   int64  `json:"bytes"`
	Created string `json:"created"`
	Kind    string `json:"kind"`
}

func backupOf(b backup.Info) backupJSON {
	return backupJSON{Name: b.Name, Bytes: b.Bytes, Created: httpx.Time(b.Created), Kind: b.Kind}
}

// codeInsufficientStorage is the problem code of a backup refused for
// lack of free space (507; last-data).
const codeInsufficientStorage = "insufficient_storage"

func backupError(err error) error {
	if errors.Is(err, backup.ErrNotFound) {
		return core.ErrNotFound
	}
	return err
}

func (h *Handlers) listBackups(w http.ResponseWriter, r *http.Request, _ httpx.Principal) {
	list, err := h.Backups.List()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]backupJSON, 0, len(list))
	for _, b := range list {
		out = append(out, backupOf(b))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) createBackup(w http.ResponseWriter, r *http.Request, p httpx.Principal) {
	b, err := h.Backups.Create(r.Context(), backup.KindManual)
	if errors.Is(err, backup.ErrBusy) {
		conflict(w, "a backup is already being written; try again when it has finished")
		return
	}
	// --- last-data ---
	var se *backup.SpaceError
	if errors.As(err, &se) {
		h.Log.Warn("backup refused: not enough free space", "dir", se.Dir, "free_bytes", se.Free, "need_bytes", se.Need, "user", p.User.ID)
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusInsufficientStorage, codeInsufficientStorage,
			fmt.Sprintf("not enough free space for a backup: %d bytes free, %d needed (the size of the database plus storage.min_free_bytes)", se.Free, se.Need)))
		return
	}
	// --- end last-data ---
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Log.Info("admin created a backup", "name", b.Name, "bytes", b.Bytes, "user", p.User.ID)
	w.Header().Set("Location", "/api/t1/admin/backups/"+b.Name)
	httpx.WriteJSON(w, http.StatusCreated, backupOf(b))
}

func (h *Handlers) getBackup(w http.ResponseWriter, r *http.Request, p httpx.Principal) {
	f, info, err := h.Backups.Open(r.PathValue("name"))
	if err != nil {
		httpx.WriteError(w, r, backupError(err))
		return
	}
	defer func() { _ = f.Close() }()
	hd := w.Header()
	hd.Set("Content-Type", "application/gzip")
	hd.Set("Content-Length", strconv.FormatInt(info.Bytes, 10))
	hd.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", info.Name))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	h.Log.Info("admin downloaded a backup", "name", info.Name, "user", p.User.ID)
	if _, err := io.CopyN(w, f, info.Bytes); err != nil {
		h.Log.Debug("backup download ended early", "name", info.Name, "err", err)
	}
}

func (h *Handlers) deleteBackup(w http.ResponseWriter, r *http.Request, p httpx.Principal) {
	name := r.PathValue("name")
	if err := h.Backups.Delete(name); err != nil {
		httpx.WriteError(w, r, backupError(err))
		return
	}
	h.Log.Info("admin deleted a backup", "name", name, "user", p.User.ID)
	w.WriteHeader(http.StatusNoContent)
}
