// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

// FreeBytes returns the bytes available to an unprivileged user on the
// volume that holds dir (the restore command bounds the database it
// unpacks beside the data directory with it).
func FreeBytes(dir string) (uint64, error) { return freeBytes(dir) }
