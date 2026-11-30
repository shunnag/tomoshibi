// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import "errors"

// Errors of the native-API services.
var (
	ErrForbidden = errors.New("core: forbidden")
	ErrNotFound  = errors.New("core: not found")
	ErrInvalid   = errors.New("core: invalid input")
)
