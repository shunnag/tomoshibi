// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"errors"
	"io/fs"

	"golang.org/x/sys/unix"
)

// evict drops path's pages from the unified buffer cache without
// privileges: msync with MS_INVALIDATE over a shared mapping of the whole
// file (what vmtouch -e does on macOS). A missing file is not an error.
func evict(path string) error {
	mem, f, err := mapFile(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && mem == nil {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() {
		_ = unix.Munmap(mem)
		_ = f.Close()
	}()
	return unix.Msync(mem, unix.MS_INVALIDATE)
}
