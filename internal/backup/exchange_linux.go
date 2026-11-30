// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import "golang.org/x/sys/unix"

func exchangeDirs(stage, data string) error {
	return unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, data, unix.RENAME_EXCHANGE)
}
