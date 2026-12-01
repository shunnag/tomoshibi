// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build unix && !darwin && !linux

package backup

import "errors"

func exchangeDirs(stage, data string) error {
	return errors.New("this platform cannot atomically exchange populated directories; specify an empty destination")
}
