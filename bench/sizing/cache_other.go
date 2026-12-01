// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build !darwin && !linux

package main

import "errors"

// evict is not available here: cold reads then run after a restart only.
func evict(string) error { return errors.ErrUnsupported }

func residentFraction(string) float64 { return -1 }
