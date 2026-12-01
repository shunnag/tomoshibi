// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/api/admin"
	"github.com/shunnag/tomoshibi/internal/api/imports"
	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/importer"
	"github.com/shunnag/tomoshibi/internal/mailer"
	"github.com/shunnag/tomoshibi/internal/notify"
)

// Administration, accounts and imports (M3 admin package): the SMTP
// mailer, the backup manager, the data imports and the admin handlers.

// ImportsDir is the directory of the data directory where uploaded data
// files wait between preview and commit.
const ImportsDir = "imports"

// sealedPrefix marks a stored setting value that is encrypted with a key
// derived from secrets.key (DESIGN 11.4).
const sealedPrefix = "sealed:v1:"

// settingsKey is the purpose of the subkey that encrypts secret settings.
const settingsKey = "settings.secret"

// sealSetting encrypts the value of a secret runtime setting.
func (a *App) sealSetting(plain string) (string, error) {
	env, err := notify.Seal(a.Store.SubKey(settingsKey), []byte(plain))
	if err != nil {
		return "", err
	}
	return sealedPrefix + base64.RawURLEncoding.EncodeToString(env), nil
}

// openSetting decrypts a value written by sealSetting; a value without
// the prefix (set before encryption existed) is returned as it is.
func (a *App) openSetting(stored string) (string, error) {
	rest, ok := strings.CutPrefix(stored, sealedPrefix)
	if !ok {
		return stored, nil
	}
	env, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		return "", errors.New("malformed sealed setting")
	}
	b, err := notify.Open(a.Store.SubKey(settingsKey), env)
	if err != nil {
		return "", errors.New("sealed setting cannot be opened (was secrets.key replaced?)")
	}
	return string(b), nil
}

// adminServices are the services of the admin package.
type adminServices struct {
	mailer  mailer.Mailer
	backups *backup.Manager
	imports *importer.DataImports
	admin   *admin.Handlers
}

// newAdmin builds the mailer, backups, data imports and admin handlers.
func (a *App) newAdmin(o Options, n *nativeServices) adminServices {
	var s adminServices
	s.mailer = o.Mailer
	if s.mailer == nil {
		s.mailer = mailer.NewSMTP(a.Settings, mailer.SMTPOptions{Open: a.openSetting})
	}
	// --- last-data: free space of backups and imports ---
	free := o.diskFree
	if free == nil {
		free = freeBytes
	}
	// --- end last-data ---
	// --- fix-auth: backup.dir ---
	var warned, reserved sync.Once // reserved: last-data
	s.backups = backup.New(backup.Options{DataDir: o.DataDir, Snapshot: a.Store.Maintenance().Snapshot,
		Dir: func() string { return a.backupDir(o.DataDir, &warned, &reserved) }, Now: a.clock.Now,
		FreeBytes: free, MinFreeBytes: o.MinFreeBytes}) // last-data: FreeBytes, MinFreeBytes
	// --- end fix-auth ---
	s.imports = &importer.DataImports{Store: a.Store, Settings: a.Settings, Dir: filepath.Join(o.DataDir, ImportsDir),
		Now: a.clock.Now, Log: a.log}
	// --- fix-data: import limits and the background jobs (jobs.go) ---
	s.imports.FreeBytes, s.imports.MinFreeBytes = free, o.MinFreeBytes
	a.jobs = newJobs(a, s.backups, s.imports)
	// --- end fix-data ---
	proxies := append([]string{}, o.TrustedProxies...)
	pinned := make(map[string]config.Source, len(o.Pinned))
	for k, p := range o.Pinned {
		pinned[k] = p.Source
	}
	s.admin = &admin.Handlers{Store: a.Store, Auth: n.auth, Settings: a, Reload: a.ReloadSettings, Seal: a.sealSetting, Pinned: pinned,
		Mailer: s.mailer, Backups: s.backups, DataDir: o.DataDir, FreeBytes: freeBytes, Version: o.Version,
		Started: a.clock.Now(), Clock: a.clock, Log: a.log,
		Bootstrap: []admin.BootstrapValue{
			{Key: "storage.data_dir", Value: o.DataDir, Doc: "Data directory (--data)."},
			{Key: "storage.min_free_bytes", Value: o.MinFreeBytes, Doc: "Disk guard: below this free space ingest answers 507; 0 = off."},
			{Key: "server.public_url", Value: o.PublicURL, Doc: "Canonical origin for links in e-mail, the cookie scope and the Origin check; empty = the address the browser used."},
			{Key: "http.read_timeout_s", Value: int64(o.ReadTimeout / time.Second), Doc: "Time allowed to read a request."},
			{Key: "http.write_timeout_s", Value: int64(o.WriteTimeout / time.Second), Doc: "Time allowed to write a response."},
			{Key: "http.idle_timeout_s", Value: int64(o.IdleTimeout / time.Second), Doc: "Keep-alive idle timeout."},
			{Key: "http.max_connections", Value: int64(o.MaxConnections), Doc: "Connections open at a time; 0 = no cap."},
			{Key: "http.max_connections_per_ip", Value: int64(o.MaxConnectionsPerIP), Doc: "Connections per client address; 0 = no limit."},
			{Key: "http.trusted_proxies", Value: proxies, Doc: "Reverse proxies whose X-Forwarded-For is trusted."},
		}}
	for i, b := range s.admin.Bootstrap {
		if src, ok := o.Sources[b.Key]; ok {
			s.admin.Bootstrap[i].Source = src
		}
	}
	s.admin.PublicURLWarning = a.publicURLWarning        // --- fix-auth ---
	s.admin.RetentionWarnings = a.jobs.retentionWarnings // --- last-data ---
	return s
}

// --- fix-auth: backup.dir ---

// backupDir returns backup.dir for the backup manager. A value pinned in
// tomoshibi.toml or the environment is the operator's choice and applies
// as given; a value stored through the admin API applies only when it lies
// within the data directory (backup.Within; the API refuses others, and
// earlier versions accepted any path), otherwise the default is used and
// a warning logged once. A value inside a reserved folder (backup.Reserved)
// is never used, pinned or not.
func (a *App) backupDir(dataDir string, warned, reserved *sync.Once) string {
	d := a.Settings().String(config.KeyBackupDir)
	// --- last-data: never a folder whose contents the server purges or
	// replaces (imports, acme, tls), stored or pinned ---
	if backup.Reserved(dataDir, d) {
		reserved.Do(func() {
			a.log.Warn("ignoring backup.dir inside a folder of the data directory that the server purges or replaces (imports, acme, tls); backups go to the default directory",
				"dir", d)
		})
		return ""
	}
	// --- end last-data ---
	if _, pinned := a.pinned[config.KeyBackupDir]; pinned || backup.Within(dataDir, d) {
		return d
	}
	warned.Do(func() {
		a.log.Warn("ignoring the stored backup.dir outside the data directory; set it in tomoshibi.toml or "+
			config.EnvName(config.KeyBackupDir)+" to use it", "dir", d)
	})
	return ""
}

// --- end fix-auth ---

// isImportUpload is the multipart rule of the native-API guard.
var isImportUpload = imports.IsUpload
