// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/importer"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Background jobs (DESIGN 4.1 "retention pruner, backup scheduler"):
//
//   - Scheduled backups (backup.schedule): daily at 03:30 in the instance
//     time zone, or on Sundays at 03:30 for "weekly"; afterwards the
//     scheduled backups beyond backup.keep_daily and backup.keep_weekly
//     are deleted (backup.Manager.Rotate). A backup is made when the
//     server is running at that time; one that was missed (the server was
//     off) or failed is made once the server has been running for an hour
//     and the newest scheduled backup is older than the period plus an
//     hour, at most once an hour. A backup needs the size of the database
//     plus storage.min_free_bytes free: short of it, the scheduled
//     backups that the rotation after it would delete are deleted first
//     when that frees enough, otherwise it is skipped with an error in the
//     log (and a warning on the admin system page). Leftovers of
//     interrupted backups are removed at the start and before each backup.
//   - Retention (retention.days and the per-channel override, SPEC 2.5):
//     nightly at 04:00 in the instance zone, and once an hour after the
//     start (a night the server was off), every channel with an effective
//     retention of at least one day loses, in batches, its rows with
//     created before the cutoff (from 2000-01-01 on) and its rows with
//     created before 2000-01-01 that arrived before the cutoff. Channels
//     without a retention setting (0) are not touched. A run is skipped,
//     with a warning, and not made up before the next night when the
//     wall clock moved more than an hour further than the monotonic clock
//     since the previous check, when now is more than two days after the
//     newest arrival recorded in the database, or when the scheduled
//     backup of the same check failed (the clock or the last backup cannot
//     be trusted, and deleted rows are gone).
//   - Data imports: abandoned previews and staged files are purged at the
//     start and every hour (importer.DataImports.Sweep).
//   - Sign-ups (last-auth): accounts that were signed up for and never
//     activated are deleted once their activation links have expired, at
//     the first tick and every hour (auth.Service.ReapPending); after a
//     check in which the wall clock jumped as above, only once the clock
//     has run steadily for a day of uptime.
//
// Times come from the app clock (a fake clock in tests); the uptime that
// allows catching up is real time.

const (
	// jobsTick is how often the jobs check whether something is due.
	jobsTick = time.Minute
	// catchUpUptime is the uptime after which missed runs are made.
	catchUpUptime = time.Hour
	// backupHour, backupMinute: when scheduled backups are written.
	backupHour, backupMinute = 3, 30
	// pruneHour, pruneMinute: when the retention job runs.
	pruneHour, pruneMinute = 4, 0
	// pruneBatch is the number of rows deleted per write.
	pruneBatch = 5000
	// vacuumPages bounds the pages returned to the file system after a
	// pruning run (about 100 MB at the default page size).
	vacuumPages = 25_000
	// maxRetentionDays bounds retention.days in the cutoff computation.
	maxRetentionDays = 100_000
	// importSweepEvery is the period of the import purge.
	importSweepEvery = time.Hour
	// --- last-data: clock trust of the pruner ---
	// clockJumpLimit is the largest difference between the wall-clock and
	// the monotonic time since the previous check that the pruner accepts.
	clockJumpLimit = time.Hour
	// arrivalLimit is how long after the newest arrival in the database the
	// pruner still trusts the clock.
	arrivalLimit = 48 * time.Hour
	// --- end last-data ---
)

// epoch2000 is 2000-01-01T00:00:00Z in epoch ms (SPEC 2.5).
var epoch2000 = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()

// jobs runs the background jobs of an App.
type jobs struct {
	a       *App
	log     *slog.Logger
	backups *backup.Manager
	imports *importer.DataImports
	started time.Time // real time of the start (uptime)

	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once

	mu            sync.Mutex // serialises tick
	lastTick      time.Time  // app clock at the previous tick (the start before the first)
	lastBackupTry time.Time  // app clock of the last scheduled backup attempt
	retryBackup   bool       // the last attempt met another backup being written
	lastPrune     time.Time  // app clock of the last pruning run; zero: none since the start
	lastSweep     time.Time  // app clock of the last import purge
	// --- last-data ---
	futureWarned map[string]bool // future-dated backup names already logged
	lastUp       time.Duration   // uptime at the previous tick (0 before the first)
	// --- end last-data ---
	// --- last-auth ---
	lastReap time.Time     // app clock of the last purge of expired sign-ups
	reapHeld time.Duration // uptime before which the purge waits (a clock jump)
	// --- end last-auth ---
}

func newJobs(a *App, backups *backup.Manager, imports *importer.DataImports) *jobs {
	return &jobs{a: a, log: a.log, backups: backups, imports: imports, stop: make(chan struct{}), done: make(chan struct{}),
		futureWarned: map[string]bool{}}
}

// startJobs purges the import directory and starts the job loop.
func (a *App) startJobs(ctx context.Context) {
	j := a.jobs
	now := a.clock.Now()
	j.started, j.lastTick, j.lastSweep = time.Now(), now, now
	if err := j.imports.Sweep(ctx, true); err != nil {
		j.log.Warn("import directory not purged at start", "err", err)
	}
	// --- last-data: what interrupted backups left (also before each backup) ---
	removed, err := j.backups.CleanLeftovers()
	for _, name := range removed {
		j.log.Info("backup directory: leftover of an interrupted backup removed", "file", name, "dir", j.backups.Dir())
	}
	if err != nil {
		j.log.Warn("backup directory: leftovers of interrupted backups not removed", "dir", j.backups.Dir(), "err", err)
	}
	// --- end last-data ---
	go j.loop()
}

// stopJobs ends the job loop and waits for a job in progress, which is
// cancelled.
func (a *App) stopJobs() {
	j := a.jobs
	if j == nil {
		return
	}
	j.stopOnce.Do(func() { close(j.stop) })
	if !j.started.IsZero() {
		<-j.done
	}
}

func (j *jobs) loop() {
	defer close(j.done)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-j.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	t := time.NewTicker(jobsTick)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			j.tick(ctx, j.a.clock.Now(), time.Since(j.started))
		case <-j.stop:
			return
		}
	}
}

// tick runs the jobs that are due at now (app clock); up is the uptime.
func (j *jobs) tick(ctx context.Context, now time.Time, up time.Duration) {
	j.mu.Lock()
	defer j.mu.Unlock()
	prev := j.lastTick
	j.lastTick = now
	// --- last-data: how far the wall clock moved beyond the monotonic one
	// (Round(0) drops the monotonic readings, which Sub would use) ---
	drift := now.Round(0).Sub(prev.Round(0)) - (up - j.lastUp)
	j.lastUp = up
	// --- end last-data ---
	s := j.a.Settings()
	loc := instanceLocation(s)
	backupFailed := j.backupIfDue(ctx, s, loc, prev, now, up)
	j.pruneIfDue(ctx, s, loc, prev, now, up, drift, backupFailed)
	if now.Sub(j.lastSweep) >= importSweepEvery {
		j.lastSweep = now
		if err := j.imports.Sweep(ctx, false); err != nil {
			j.log.Warn("import directory not purged", "err", err)
		}
	}
	j.reapSignupsIfDue(ctx, now, up, drift) // --- last-auth ---
}

// instanceLocation is the instance time zone; an unknown name falls back
// to JST for the default name and to UTC otherwise.
func instanceLocation(s config.Snapshot) *time.Location {
	name := s.String(config.KeyInstanceTimezone)
	if name != "Local" {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	if name == "Asia/Tokyo" {
		return time.FixedZone("JST", 9*3600)
	}
	return time.UTC
}

// lastAt returns the latest time at or before now that is hour:minute in
// loc, on a Sunday when sunday is set.
func lastAt(now time.Time, loc *time.Location, hour, minute int, sunday bool) time.Time {
	t := now.In(loc)
	at := time.Date(t.Year(), t.Month(), t.Day(), hour, minute, 0, 0, loc)
	if at.After(t) {
		at = time.Date(t.Year(), t.Month(), t.Day()-1, hour, minute, 0, 0, loc)
	}
	for sunday && at.Weekday() != time.Sunday {
		at = time.Date(at.Year(), at.Month(), at.Day()-1, hour, minute, 0, 0, loc)
	}
	return at
}

// backupIfDue writes a scheduled backup when one is due (see the package
// comment of this file) and rotates the scheduled backups. It reports
// whether a backup was due and none was written.
func (j *jobs) backupIfDue(ctx context.Context, s config.Snapshot, loc *time.Location, prev, now time.Time, up time.Duration) (failed bool) {
	period := 24 * time.Hour
	switch s.String(config.KeyBackupSchedule) {
	case "daily":
	case "weekly":
		period = 7 * 24 * time.Hour
	default:
		j.retryBackup = false
		return false
	}
	slot := lastAt(now, loc, backupHour, backupMinute, period > 24*time.Hour)
	var newest *backup.Info
	list, err := j.backups.List()
	if err != nil {
		j.log.Warn("scheduled backup: backups not listed", "err", err)
		return true
	}
	for i := range list {
		if list[i].Kind != backup.KindScheduled {
			continue
		}
		// --- last-data: a name dated after now (written while the clock
		// was wrong, or copied in) is not this period's backup ---
		if list[i].Created.After(now) {
			if !j.futureWarned[list[i].Name] {
				j.futureWarned[list[i].Name] = true
				j.log.Warn("scheduled backup: ignoring a backup whose name is dated in the future; check the clock and delete or rename it",
					"name", list[i].Name, "dir", j.backups.Dir(), "now", now.UTC().Format(time.RFC3339))
			}
			continue
		}
		// --- end last-data ---
		newest = &list[i]
		break
	}
	if newest != nil && !newest.Created.Before(slot) {
		j.retryBackup = false
		return false // this period's backup exists
	}
	crossed := prev.Before(slot)
	overdue := up >= catchUpUptime && now.Sub(j.lastBackupTry) >= time.Hour &&
		(newest == nil || now.Sub(newest.Created) >= period+time.Hour)
	if !crossed && !overdue && !j.retryBackup {
		return false
	}
	j.lastBackupTry, j.retryBackup = now, false
	began := time.Now()
	keepDaily, keepWeekly := int(s.Int(config.KeyBackupKeepDaily)), int(s.Int(config.KeyBackupKeepWeekly))
	info, err := j.backups.Create(ctx, backup.KindScheduled)
	// --- last-data: short of space, rotate first when that frees enough ---
	var se *backup.SpaceError
	if errors.As(err, &se) {
		deleted, freed, rerr := j.backups.RotateToFree(se.Need-se.Free, keepDaily, keepWeekly, loc)
		for _, name := range deleted {
			j.log.Info("old scheduled backup deleted to make room", "name", name)
		}
		if rerr != nil {
			j.log.Warn("old scheduled backups not deleted", "err", rerr)
		}
		if freed {
			info, err = j.backups.Create(ctx, backup.KindScheduled)
		}
	}
	if errors.As(err, &se) {
		j.log.Error("scheduled backup skipped: not enough free space (the size of the database plus storage.min_free_bytes); free some space, delete old backups or set backup.dir to a larger volume",
			"dir", se.Dir, "free_bytes", se.Free, "need_bytes", se.Need)
		return true
	}
	// --- end last-data ---
	if errors.Is(err, backup.ErrBusy) {
		j.retryBackup = true // another backup is being written: next tick
		return true
	}
	if err != nil {
		j.log.Error("scheduled backup failed", "dir", j.backups.Dir(), "err", err)
		return true
	}
	j.log.Info("scheduled backup written", "name", info.Name, "bytes", info.Bytes, "dir", j.backups.Dir(),
		"took", time.Since(began).Round(time.Millisecond).String())
	deleted, err := j.backups.Rotate(keepDaily, keepWeekly, loc)
	for _, name := range deleted {
		j.log.Info("old scheduled backup deleted", "name", name)
	}
	if err != nil {
		j.log.Warn("old scheduled backups not deleted", "err", err)
	}
	return false
}

// pruneIfDue runs the retention job at 04:00 and once an hour after the
// start, unless the clock or the backup of this check cannot be trusted
// (drift: how far the wall clock moved beyond the monotonic clock since
// the previous check; backupFailed: the scheduled backup of this check
// failed). A skipped run is not made up before the next night.
func (j *jobs) pruneIfDue(ctx context.Context, s config.Snapshot, loc *time.Location, prev, now time.Time, up, drift time.Duration, backupFailed bool) {
	slot := lastAt(now, loc, pruneHour, pruneMinute, false)
	crossed := prev.Before(slot)
	catchUp := j.lastPrune.IsZero() && up >= catchUpUptime
	if !crossed && !catchUp {
		return
	}
	j.lastPrune = now
	// --- last-data: clock trust ---
	if why, attrs := j.distrust(ctx, now, drift, backupFailed); why != "" {
		j.log.Warn("retention: run skipped: "+why+"; old rows are kept until a later night", attrs...)
		return
	}
	// --- end last-data ---
	began := time.Now()
	rows, channels, err := pruneRetention(ctx, j.a.Store, s, now)
	if err != nil {
		j.log.Error("retention: pruning failed", "rows", rows, "err", err)
		return
	}
	if channels > 0 {
		j.log.Info("retention: old rows deleted", "rows", rows, "channels", channels,
			"took", time.Since(began).Round(time.Millisecond).String())
	}
}

// --- last-data: clock trust ---

// distrust returns why the pruner must not run at now ("" = it may), with
// log attributes.
func (j *jobs) distrust(ctx context.Context, now time.Time, drift time.Duration, backupFailed bool) (string, []any) {
	if drift.Abs() > clockJumpLimit {
		return "the system clock jumped since the previous check (check the clock and its time source)",
			[]any{"jump", drift.Round(time.Second).String(), "now", now.UTC().Format(time.RFC3339)}
	}
	if backupFailed {
		return "the scheduled backup of this check failed", nil
	}
	last, err := j.a.Store.Maintenance().LastArrival(ctx)
	if err != nil {
		return "the newest arrival could not be read", []any{"err", err}
	}
	if last > 0 {
		if since := now.Sub(time.UnixMilli(last)); since > arrivalLimit {
			return "now is more than two days after the newest arrival recorded in the database (no data arrived since, or the clock is wrong)",
				[]any{"newest_arrival", time.UnixMilli(last).UTC().Format(time.RFC3339), "now", now.UTC().Format(time.RFC3339)}
		}
	}
	return "", nil
}

// --- end last-data ---

// pruneRetention deletes, channel by channel and in batches, the rows
// older than each channel's effective retention (its override, else
// retention.days; 0 = keep forever): rows with created before the cutoff
// and on or after 2000-01-01, and rows with created before 2000-01-01
// that arrived before the cutoff (SPEC 2.5). Channels without a retention
// are not touched. It reports the rows deleted and the channels that have
// a retention.
func pruneRetention(ctx context.Context, st store.Store, s config.Snapshot, now time.Time) (rows int64, channels int, err error) {
	instance := s.Int(config.KeyRetentionDays)
	list, _, err := st.Channels().List(ctx, store.Page{})
	if err != nil {
		return 0, 0, err
	}
	for _, c := range list {
		days := instance
		if c.RetentionDays != nil {
			days = *c.RetentionDays
		}
		if days <= 0 || c.ID <= 0 {
			continue
		}
		channels++
		days = min(days, maxRetentionDays)
		cutoff := now.Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
		n, err := st.Points().Prune(ctx, store.PruneRequest{Channel: c.ID, Cutoff: cutoff, Epoch2000: epoch2000, BatchSize: pruneBatch})
		rows += n
		if err != nil {
			return rows, channels, err
		}
	}
	if rows > 0 {
		if err := st.Maintenance().Vacuum(ctx, vacuumPages); err != nil {
			return rows, channels, err
		}
	}
	return rows, channels, nil
}
