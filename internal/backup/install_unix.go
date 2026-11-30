// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build unix

package backup

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func installEmpty(stage, data string, _ bool) error {
	// POSIX rename may replace an existing directory only when it is empty.
	// os.Rename rejects even empty directories.
	return unix.Rename(stage, data)
}

func replaceLocked(stage, data string) (string, error) {
	return stage, exchangeDirs(stage, data)
}
