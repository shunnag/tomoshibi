// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build !(linux || darwin || freebsd || openbsd || netbsd || dragonfly || windows)

package sqlite

import "os"

// lockDir is a no-op on platforms without a supported file lock.
func lockDir(path string) (*os.File, error) { return nil, nil }

func unlockDir(f *os.File) error { return nil }
