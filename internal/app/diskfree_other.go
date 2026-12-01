// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build !linux && !darwin && !windows

package app

import "errors"

// freeBytes is not implemented on this system: the disk guard stays off.
func freeBytes(string) (uint64, error) {
	return 0, errors.New("free space unknown on this system")
}
