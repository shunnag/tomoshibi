// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build !unix

package main

import "os"

func terminate(p *os.Process) error { return p.Kill() }

func peakRSS(*os.ProcessState) int64 { return -1 }

func currentRSS(int) int64 { return -1 }
