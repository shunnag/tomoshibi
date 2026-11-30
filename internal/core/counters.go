// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"sync"
	"time"
)

// maxPendingChannels bounds the channels whose rejection counts wait in
// memory for the next flush. Counts for further channels are dropped and
// the number dropped is logged at the flush.
const maxPendingChannels = 16384

// ScoreInterval is the shortest time between two gallery score updates of
// the boards that chart one channel (SPEC 4.9, C-20). The score is the
// arrival time of recent data in epoch seconds, so a lag of up to a minute
// does not change the gallery order in any way that matters.
const ScoreInterval = 60 * time.Second

// rejectCounts holds the rejected-request counts per channel and reason
// (bad_key, too_fast, daily_cap, too_large, bad_json) until FlushRejected
// writes them: a rejected request never costs a store write (SPEC A5).
type rejectCounts struct {
	mu      sync.Mutex
	pending map[int64]map[string]int64
	dropped int64
}

// add counts n rejections of reason for channel ch.
func (c *rejectCounts) add(ch int64, reason string, n int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = map[int64]map[string]int64{}
	}
	m, ok := c.pending[ch]
	if !ok {
		if len(c.pending) >= maxPendingChannels {
			c.dropped += n
			return
		}
		m = map[string]int64{}
		c.pending[ch] = m
	}
	m[reason] += n
}

// take returns and forgets the pending counts and the number of dropped
// counts.
func (c *rejectCounts) take() (map[int64]map[string]int64, int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	counts, dropped := c.pending, c.dropped
	c.pending, c.dropped = nil, 0
	return counts, dropped
}

// merge puts counts that could not be written back for the next flush.
func (c *rejectCounts) merge(counts map[int64]map[string]int64) {
	for ch, reasons := range counts {
		for reason, n := range reasons {
			c.add(ch, reason, n)
		}
	}
}

// FlushRejected writes the rejection counts gathered since the last flush
// to the channels' diagnostics in one store write and forgets them; when
// the write fails they are kept for the next attempt. The owner of the
// service calls it periodically and at shutdown (SPEC A5).
func (d *DeviceService) FlushRejected(ctx context.Context) error {
	counts, dropped := d.rejected.take()
	if dropped > 0 {
		d.log.Warn("rejection counters dropped: too many channels between two flushes", "dropped", dropped)
	}
	if len(counts) == 0 {
		return nil
	}
	if err := d.store.Channels().AddRejected(ctx, counts); err != nil {
		d.rejected.merge(counts)
		return err
	}
	return nil
}

// touchScore raises the gallery score of the boards that chart channel ch
// to the arrival time at (epoch seconds), at most once per ScoreInterval of
// arrival time per channel. A failure is logged and never changes the
// answer to the device.
func (d *DeviceService) touchScore(ctx context.Context, ch int64, at time.Time) {
	ms := at.UnixMilli()
	d.scoreMu.Lock()
	if last, ok := d.scored[ch]; ok && ms >= last && ms-last < ScoreInterval.Milliseconds() {
		d.scoreMu.Unlock()
		return
	}
	d.scored[ch] = ms
	d.scoreMu.Unlock()
	if err := d.store.Boards().TouchScore(ctx, ch, at.Unix()); err != nil {
		d.log.Debug("gallery score not updated", "ch", ch, "err", err)
	}
}
