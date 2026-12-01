// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"syscall"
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
//     without a retention setting (0) are not touched. Deleted rows are
//     gone, so a run that is due waits (held, with one warning per reason
//     in the log) until a check at which the clock and the last backup
//     can be trusted, and then runs (a host asleep at 04:00 prunes at the
//     first such check after it wakes). A check is not trusted when the
//     wall clock moved more than an hour further than the monotonic clock
//     since the previous check (a jump, a suspend or a paused VM), or when
//     now is more than 48 hours after the last trusted check, which is
//     kept in the database (a long stop or sleep, or a clock that is
//     wrong; such a hold ends once the server has run for 48 hours, time
//     asleep not counted, without the clock jumping by more than 48 hours;
//     a restart starts the 48 hours over). With backups scheduled, a run also needs a scheduled backup
//     written at or after the latest backup time (03:30, on Sundays for
//     "weekly"): a failed scheduled backup holds pruning until one is
//     written, except when it failed for lack of space or the data volume
//     is short of storage.min_free_bytes, since pruning is what frees
//     space (the run then goes ahead without it, with a warning). A run
//     also waits while now is more than two days after the newest
//     arrival, as read at the start and at trusted checks. The cutoff of
//     a run is computed from now, but from at most 48 hours after the
//     base of the previous run (kept in the database), so a clock that is
//     ahead deletes at most two days more per night. Holds and a limited
//     cutoff are shown on the admin system page (retentionWarnings).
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
	// trustGap: a check more than this after the last trusted check (wall
	// clock) is not trusted: the server was stopped or asleep that long,
	// or the clock is wrong.
	trustGap = 48 * time.Hour
	// holdRelease: such a hold ends once the server has run this long
	// (monotonic: time asleep does not count) without a jump of the clock
	// of more than trustGap; a restart starts it over.
	holdRelease = 48 * time.Hour
	// cutoffStep: the cutoff base of a run is at most this long after the
	// base of the previous run.
	cutoffStep = 48 * time.Hour
	// trustedSaveEvery: how often the trusted wall time is written.
	trustedSaveEvery = 10 * time.Minute
	// --- end last-data ---
)

// --- last-data: marks of the pruner (store.Maintenance.JobMark) and its
// warnings (components/schemas/SystemInfo retentionWarnings) ---
const (
	markTrusted = "retention.trusted"     // wall time (epoch ms) of the last trusted check
	markBase    = "retention.cutoff_base" // cutoff base (epoch ms) of the last run

	// warnClockHold: pruning waits because now is more than 48 hours
	// after the last trusted check.
	warnClockHold = "clock_hold"
	// warnBackupHold: pruning waits for a scheduled backup.
	warnBackupHold = "backup_hold"
	// warnNoBackupSpace: the last run went ahead without a scheduled
	// backup, which had failed for lack of space.
	warnNoBackupSpace = "no_backup_space"
	// warnCutoffLimited: the cutoff of the last run was limited to 48
	// hours after the previous run's.
	warnCutoffLimited = "cutoff_limited"
)

// retentionWarningOrder is the order of retentionWarnings.
var retentionWarningOrder = []string{warnClockHold, warnBackupHold, warnNoBackupSpace, warnCutoffLimited}

// --- end last-data ---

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
	// clock trust of the pruner (see the comment at the top)
	trusted      time.Time     // wall time of the last trusted check
	trustedSaved time.Time     // the value of trusted last written to the store
	holding      bool          // the last check was more than trustGap after trusted
	calmSince    time.Duration // uptime of the last clock jump past trustGap (0: none since the start)
	arrival      int64         // arrival reference (epoch ms; 0 = none)
	base         time.Time     // cutoff base of the last run (zero: none)
	prunePending bool          // a run is due and has not run yet
	heldWhy      string        // why the pending run was held, as last logged
	backupShort  bool          // the last scheduled backup failed for lack of space
	warnMu       sync.Mutex
	warn         map[string]bool // retention warnings (warnMu)
	// --- end last-data ---
	// --- last-auth ---
	lastReap time.Time     // app clock of the last purge of expired sign-ups
	reapHeld time.Duration // uptime before which the purge waits (a clock jump)
	// --- end last-auth ---
}

func newJobs(a *App, backups *backup.Manager, imports *importer.DataImports) *jobs {
	return &jobs{a: a, log: a.log, backups: backups, imports: imports, stop: make(chan struct{}), done: make(chan struct{}),
		futureWarned: map[string]bool{}, warn: map[string]bool{}}
}

// startJobs purges the import directory and starts the job loop.
func (a *App) startJobs(ctx context.Context) {
	j := a.jobs
	now := a.clock.Now()
	j.started = time.Now()
	j.begin(ctx, now) // last-data: before ingest is served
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

// --- last-data ---

// begin sets the state of a start at now (app clock): the first tick
// counts from now and from an uptime of 0, the start's catch-up is still
// to come, and the pruner reads its marks and the arrival reference. A
// trusted wall time that was never written (the first start of this
// version) is the newest arrival, else now; a missing cutoff base is the
// trusted wall time.
func (j *jobs) begin(ctx context.Context, now time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.lastTick, j.lastSweep, j.lastUp, j.lastPrune = now, now, 0, time.Time{}
	j.holding, j.calmSince, j.prunePending, j.heldWhy, j.backupShort = false, 0, false, "", false
	m := j.a.Store.Maintenance()
	last, err := m.LastArrival(ctx)
	if err != nil {
		j.log.Warn("retention: the newest arrival could not be read", "err", err)
	}
	j.arrival = last
	j.trusted, j.trustedSaved, j.base = time.Time{}, time.Time{}, time.Time{}
	if v, ok, err := m.JobMark(ctx, markTrusted); err != nil {
		j.log.Warn("retention: the last trusted check could not be read", "err", err)
	} else if ok {
		j.trusted, j.trustedSaved = time.UnixMilli(v), time.UnixMilli(v)
	}
	switch {
	case !j.trusted.IsZero():
	case last > 0:
		j.trusted = time.UnixMilli(last)
	default:
		j.trusted = now
	}
	if v, ok, err := m.JobMark(ctx, markBase); err != nil {
		j.log.Warn("retention: the cutoff base of the last run could not be read", "err", err)
	} else if ok {
		j.base = time.UnixMilli(v)
	}
	if j.base.IsZero() {
		j.base = j.trusted
	}
	j.warnMu.Lock()
	clear(j.warn)
	j.warnMu.Unlock()
}

// setWarn sets or clears a retention warning.
func (j *jobs) setWarn(code string, on bool) {
	j.warnMu.Lock()
	j.warn[code] = on
	j.warnMu.Unlock()
}

// retentionWarnings returns the conditions of the pruner that an
// administrator should know about (the admin system page).
func (j *jobs) retentionWarnings() []string {
	j.warnMu.Lock()
	defer j.warnMu.Unlock()
	out := []string{}
	for _, code := range retentionWarningOrder {
		if j.warn[code] {
			out = append(out, code)
		}
	}
	return out
}

// --- end last-data ---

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
	// --- last-data: whether this check trusts the clock ---
	clockWhy, clockAttrs := j.checkClock(ctx, now, up, drift)
	hold := j.holding
	if hold {
		active, err := hasRetention(ctx, j.a.Store, s)
		hold = err == nil && active
	}
	j.setWarn(warnClockHold, hold)
	// --- end last-data ---
	j.backupIfDue(ctx, s, loc, prev, now, up)
	j.pruneIfDue(ctx, s, loc, prev, now, up, clockWhy, clockAttrs)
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
// comment of this file) and rotates the scheduled backups. It records
// whether the last attempt failed for lack of space (backupShort).
func (j *jobs) backupIfDue(ctx context.Context, s config.Snapshot, loc *time.Location, prev, now time.Time, up time.Duration) {
	period := 24 * time.Hour
	switch s.String(config.KeyBackupSchedule) {
	case "daily":
	case "weekly":
		period = 7 * 24 * time.Hour
	default:
		j.retryBackup, j.backupShort = false, false
		return
	}
	slot := lastAt(now, loc, backupHour, backupMinute, period > 24*time.Hour)
	var newest *backup.Info
	list, err := j.backups.List()
	if err != nil {
		j.log.Warn("scheduled backup: backups not listed", "err", err)
		j.backupShort = false
		return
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
		j.retryBackup, j.backupShort = false, false
		return // this period's backup exists
	}
	crossed := prev.Before(slot)
	overdue := up >= catchUpUptime && now.Sub(j.lastBackupTry) >= time.Hour &&
		(newest == nil || now.Sub(newest.Created) >= period+time.Hour)
	if !crossed && !overdue && !j.retryBackup {
		return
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
		j.backupShort = true
		return
	}
	// --- end last-data ---
	if errors.Is(err, backup.ErrBusy) {
		j.retryBackup = true // another backup is being written: next tick
		return
	}
	if err != nil {
		j.log.Error("scheduled backup failed", "dir", j.backups.Dir(), "err", err)
		j.backupShort = errors.Is(err, syscall.ENOSPC) // last-data: the volume filled up while writing
		return
	}
	j.backupShort = false // last-data
	j.log.Info("scheduled backup written", "name", info.Name, "bytes", info.Bytes, "dir", j.backups.Dir(),
		"took", time.Since(began).Round(time.Millisecond).String())
	deleted, err := j.backups.Rotate(keepDaily, keepWeekly, loc)
	for _, name := range deleted {
		j.log.Info("old scheduled backup deleted", "name", name)
	}
	if err != nil {
		j.log.Warn("old scheduled backups not deleted", "err", err)
	}
}

// pruneIfDue marks the retention job due at 04:00 and once an hour after
// the start, and runs a due job at the first check that trusts the clock
// and the last backup (clockWhy: why this check does not trust the clock,
// "" when it does; see the comment at the top). A run that fails is not
// retried before the next night.
func (j *jobs) pruneIfDue(ctx context.Context, s config.Snapshot, loc *time.Location, prev, now time.Time, up time.Duration, clockWhy string, clockAttrs []any) {
	slot := lastAt(now, loc, pruneHour, pruneMinute, false)
	if prev.Before(slot) || (j.lastPrune.IsZero() && up >= catchUpUptime) {
		j.lastPrune, j.prunePending = now, true
	}
	if !j.prunePending {
		return
	}
	// --- last-data: trust ---
	active, err := hasRetention(ctx, j.a.Store, s)
	if err != nil {
		j.log.Error("retention: channels not listed", "err", err)
		return
	}
	why, attrs, exempt := clockWhy, clockAttrs, false
	if why == "" && active {
		why, attrs, exempt = j.backupHold(s, loc, now)
		j.setWarn(warnBackupHold, why != "")
	}
	if why == "" && active {
		why, attrs = j.arrivalHold(now)
	}
	if why != "" {
		if active && why != j.heldWhy {
			j.heldWhy = why
			j.log.Warn("retention: run held: "+why+"; old rows are kept until it can run", attrs...)
		}
		return
	}
	j.prunePending, j.heldWhy = false, ""
	base, limited := now, false
	if !j.base.IsZero() && now.Sub(j.base) > cutoffStep {
		base, limited = j.base.Add(cutoffStep), true
	}
	j.setWarn(warnCutoffLimited, active && limited)
	j.setWarn(warnNoBackupSpace, active && exempt)
	if !active {
		j.advanceBase(ctx, base) // nothing to delete; the base keeps up
		return
	}
	if exempt {
		j.log.Warn("retention: pruning without a scheduled backup since the last backup time: it failed for lack of space (or the data volume is short of storage.min_free_bytes), and pruning is what frees space (a failed scheduled backup holds pruning until one is written, except for lack of space)",
			"dir", j.backups.Dir())
	}
	if limited {
		j.log.Warn("retention: cutoff limited to 48 hours after the previous run's (the clock moved ahead, or the server was stopped or asleep for long; check the clock); later nights catch up",
			"cutoff_base", base.UTC().Format(time.RFC3339), "now", now.UTC().Format(time.RFC3339))
	}
	// --- end last-data ---
	began := time.Now()
	rows, channels, err := pruneRetention(ctx, j.a.Store, s, base)
	if err != nil {
		j.log.Error("retention: pruning failed", "rows", rows, "err", err)
		return
	}
	j.advanceBase(ctx, base) // last-data
	if channels > 0 {
		j.log.Info("retention: old rows deleted", "rows", rows, "channels", channels,
			"took", time.Since(began).Round(time.Millisecond).String())
	}
}

// --- last-data: clock trust ---

// checkClock decides whether this check trusts the clock: "" when it does,
// else why not, with log attributes. drift is how far the wall clock moved
// beyond the monotonic clock since the previous check. A trusted check
// moves the trusted wall time to now (written at most every
// trustedSaveEvery) and refreshes the arrival reference.
func (j *jobs) checkClock(ctx context.Context, now time.Time, up, drift time.Duration) (string, []any) {
	if drift.Abs() > clockJumpLimit {
		if drift.Abs() > trustGap {
			j.calmSince = up // a hold counts from the last jump of more than trustGap
		}
		return "the system clock moved more than an hour further than the time the server ran since the previous check (the host was asleep or paused, or the clock was set; check the clock and its time source)",
			[]any{"jump", drift.Round(time.Second).String(), "now", now.UTC().Format(time.RFC3339)}
	}
	if now.Sub(j.trusted) > trustGap {
		if up-j.calmSince < holdRelease {
			j.holding = true
			return "now is more than 48 hours after the last check the pruner trusted (the server was stopped or asleep that long, or the clock is wrong; check the clock); pruning resumes once the server has run for 48 hours (time asleep does not count, a restart starts over) without the clock jumping by more than 48 hours",
				[]any{"last_trusted", j.trusted.UTC().Format(time.RFC3339), "now", now.UTC().Format(time.RFC3339)}
		}
		if j.heldWhy != "" {
			j.log.Warn("retention: the server has run for 48 hours without a large clock jump; pruning resumes, each run's cutoff at most 48 hours after the previous run's",
				"last_trusted", j.trusted.UTC().Format(time.RFC3339), "now", now.UTC().Format(time.RFC3339))
		}
	}
	j.holding, j.trusted = false, now
	m := j.a.Store.Maintenance()
	if now.Sub(j.trustedSaved).Abs() >= trustedSaveEvery {
		if err := m.SetJobMark(ctx, markTrusted, now.UnixMilli()); err != nil {
			j.log.Warn("retention: the trusted check not stored", "err", err)
		} else {
			j.trustedSaved = now
		}
	}
	if last, err := m.LastArrival(ctx); err == nil {
		j.arrival = last
	} else {
		j.log.Warn("retention: the newest arrival could not be read", "err", err)
	}
	return "", nil
}

// backupHold returns why a run waits for a scheduled backup ("" = it need
// not): with backups scheduled, a run needs a scheduled backup written at
// or after the latest backup time; exempt reports a run that goes ahead
// without one because the last scheduled backup failed for lack of space
// or the data volume is short of storage.min_free_bytes (so that a full
// disk is never kept full by this guard).
func (j *jobs) backupHold(s config.Snapshot, loc *time.Location, now time.Time) (why string, attrs []any, exempt bool) {
	weekly := false
	switch s.String(config.KeyBackupSchedule) {
	case "daily":
	case "weekly":
		weekly = true
	default:
		return "", nil, false
	}
	slot := lastAt(now, loc, backupHour, backupMinute, weekly)
	list, err := j.backups.List() // newest first
	if err == nil {
		for _, b := range list {
			if b.Kind == backup.KindScheduled && !b.Created.After(now) {
				if !b.Created.Before(slot) {
					return "", nil, false
				}
				break
			}
		}
	}
	if j.backupShort || j.a.disk.Low() {
		return "", nil, true // pruning is what frees space: never held for lack of it
	}
	if err != nil {
		return "the backups could not be listed", []any{"err", err}, false
	}
	return "no scheduled backup was written since the last backup time (it failed or was not made yet); pruning waits until one is written",
		[]any{"since", slot.UTC().Format(time.RFC3339), "dir", j.backups.Dir()}, false
}

// arrivalHold returns why a run waits for an arrival ("" = it need not):
// now is more than two days after the arrival reference.
func (j *jobs) arrivalHold(now time.Time) (string, []any) {
	if j.arrival > 0 {
		if since := now.Sub(time.UnixMilli(j.arrival)); since > arrivalLimit {
			return "now is more than two days after the newest arrival recorded in the database (no data arrived since, or the clock is wrong)",
				[]any{"newest_arrival", time.UnixMilli(j.arrival).UTC().Format(time.RFC3339), "now", now.UTC().Format(time.RFC3339)}
		}
	}
	return "", nil
}

// advanceBase records base as the cutoff base of the last run (it never
// moves back).
func (j *jobs) advanceBase(ctx context.Context, base time.Time) {
	if !base.After(j.base) {
		return
	}
	j.base = base
	if err := j.a.Store.Maintenance().SetJobMark(ctx, markBase, base.UnixMilli()); err != nil {
		j.log.Warn("retention: the cutoff base not stored", "err", err)
	}
}

// hasRetention reports whether a channel may have a retention: retention.days
// is set, or a channel has its own.
func hasRetention(ctx context.Context, st store.Store, s config.Snapshot) (bool, error) {
	if s.Int(config.KeyRetentionDays) > 0 {
		return true, nil
	}
	list, _, err := st.Channels().List(ctx, store.Page{})
	if err != nil {
		return false, err
	}
	for _, c := range list {
		if c.ID > 0 && c.RetentionDays != nil && *c.RetentionDays > 0 {
			return true, nil
		}
	}
	return false, nil
}

// --- end last-data ---

// pruneRetention deletes, channel by channel and in batches, the rows
// older than each channel's effective retention (its override, else
// retention.days; 0 = keep forever) counted back from now (the cutoff
// base): rows with created before the cutoff and on or after 2000-01-01,
// and rows with created before 2000-01-01 that arrived before the cutoff
// (SPEC 2.5). Channels without a retention are not touched. It reports
// the rows deleted and the channels that have a retention.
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
