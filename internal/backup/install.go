// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

func install(stage, data string, force bool) (string, error) {
	info, err := os.Lstat(data)
	exists := !errors.Is(err, os.ErrNotExist)
	if exists && err != nil {
		return "", err
	}
	if exists && !info.IsDir() {
		return "", fmt.Errorf("restore destination %s is not a directory", data)
	}
	var entries []os.DirEntry
	if exists {
		entries, err = os.ReadDir(data)
		if err != nil {
			return "", err
		}
	}
	if len(entries) == 0 {
		// The rename itself must refuse a directory populated between the
		// listing and publication (including a just-created server lock).
		if err := installEmpty(stage, data, exists); err != nil {
			return "", err
		}
		return "", syncDir(filepath.Dir(data))
	}

	nonempty := fmt.Errorf("data directory %s is not empty; use --force to replace it", data)
	hasLock := false
	for _, entry := range entries {
		if entry.Name() == sqlite.LockName {
			if !entry.Type().IsRegular() {
				return "", fmt.Errorf("%s is not a regular lock file", filepath.Join(data, entry.Name()))
			}
			hasLock = true
		}
	}
	if !hasLock && !force {
		return "", nonempty
	}
	lock, err := sqlite.LockDataDir(data)
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }()
	if !force {
		return "", nonempty
	}
	// Keep the previous tree. In particular --from may be an admin archive
	// in the default <data>/backups directory inside the tree being replaced.
	previous, err := replaceLocked(stage, data)
	if err != nil {
		return "", fmt.Errorf("replace %s atomically: %w", data, err)
	}
	return previous, syncDir(filepath.Dir(data))
}
