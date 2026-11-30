// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package store

import (
	"errors"
	"fmt"
)

// Contract errors.
var (
	// ErrNotFound: the addressed object does not exist.
	ErrNotFound = errors.New("store: not found")
	// ErrConflict: a uniqueness rule failed (id in use, e-mail or user key
	// taken, device key used by another channel of the same user, import
	// file already recorded for the channel).
	ErrConflict = errors.New("store: conflict")
	// ErrQuota: a per-user or per-board object quota is reached; the error
	// is a *QuotaError naming the limit.
	ErrQuota = errors.New("store: quota exceeded")
	// ErrNotImplemented marks methods not implemented yet (M0 stubs).
	ErrNotImplemented = errors.New("store: not implemented")
)

// QuotaError names the limit that was hit, with the SPEC 3.6 member name.
type QuotaError struct {
	Limit string // "maxCh" | "maxBd" | "maxCharts" | "maxNtf"
	Max   int64
}

func (e *QuotaError) Error() string { return fmt.Sprintf("store: quota %s=%d reached", e.Limit, e.Max) }

// Is makes errors.Is(err, ErrQuota) true for a *QuotaError.
func (e *QuotaError) Is(target error) bool { return target == ErrQuota }
