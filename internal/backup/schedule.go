// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"fmt"
	"time"
)

// Rotate deletes the scheduled backups that are no longer kept
// (backup.keep_daily, backup.keep_weekly; DESIGN 17.1): it keeps the
// newest scheduled backup of each of the keepDaily most recent days that
// have one and of each of the keepWeekly most recent ISO weeks that have
// one (days and weeks in loc), and always the newest scheduled backup.
// Manual and pre-migration backups are never deleted, and neither are
// scheduled backups whose name carries a time after now (written while
// the clock was wrong, or copied in): they take no place of the newest
// backup, a day or a week. It returns the names it deleted; on an error
// the deletions before it are done.
func (m *Manager) Rotate(keepDaily, keepWeekly int, loc *time.Location) ([]string, error) {
	list, err := m.List() // newest first
	if err != nil {
		return nil, err
	}
	now := m.o.Now()
	var sched []Info
	for _, b := range list {
		if b.Kind == KindScheduled && !b.Created.After(now) {
			sched = append(sched, b)
		}
	}
	if len(sched) == 0 {
		return nil, nil
	}
	keep := keptScheduled(sched, keepDaily, keepWeekly, loc)
	var deleted []string
	for _, b := range sched {
		if keep[b.Name] {
			continue
		}
		if err := m.Delete(b.Name); err != nil {
			return deleted, err
		}
		deleted = append(deleted, b.Name)
	}
	return deleted, nil
}

// keptScheduled returns the names of the scheduled backups sched (newest
// first, at least one) that the rotation keeps: the newest, and the newest
// of each of the keepDaily most recent days and keepWeekly most recent ISO
// weeks that have one (in loc).
func keptScheduled(sched []Info, keepDaily, keepWeekly int, loc *time.Location) map[string]bool {
	keep := map[string]bool{sched[0].Name: true}
	days, weeks := map[string]bool{}, map[string]bool{}
	for _, b := range sched {
		t := b.Created.In(loc)
		if day := t.Format("2006-01-02"); !days[day] && len(days) < keepDaily {
			days[day] = true
			keep[b.Name] = true
		}
		y, w := t.ISOWeek()
		if week := fmt.Sprintf("%d-W%02d", y, w); !weeks[week] && len(weeks) < keepWeekly {
			weeks[week] = true
			keep[b.Name] = true
		}
	}
	return keep
}
