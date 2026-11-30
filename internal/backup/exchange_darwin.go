// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import "golang.org/x/sys/unix"

func exchangeDirs(stage, data string) error {
	return unix.RenamexNp(stage, data, unix.RENAME_SWAP)
}
