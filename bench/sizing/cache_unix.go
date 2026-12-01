// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build darwin || linux

package main

import (
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// mapFile maps path read-only and shared; unmap with unix.Munmap.
func mapFile(path string) ([]byte, *os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil || fi.Size() == 0 {
		_ = f.Close()
		return nil, nil, err
	}
	mem, err := unix.Mmap(int(f.Fd()), 0, int(fi.Size()), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return mem, f, nil
}

// residentFraction returns the share of path's pages that are in the OS
// page cache (mincore over a mapping, which faults nothing in), or -1.
func residentFraction(path string) float64 {
	mem, f, err := mapFile(path)
	if err != nil || mem == nil {
		return -1
	}
	defer func() {
		_ = unix.Munmap(mem)
		_ = f.Close()
	}()
	page := os.Getpagesize()
	vec := make([]byte, (len(mem)+page-1)/page)
	// x/sys has no mincore wrapper; on macOS its raw syscall numbers are
	// marked deprecated in favour of libSystem wrappers, which do not exist
	// for mincore there.
	if _, _, e := unix.Syscall(unix.SYS_MINCORE, uintptr(unsafe.Pointer(&mem[0])), uintptr(len(mem)), uintptr(unsafe.Pointer(&vec[0]))); e != 0 { //nolint:staticcheck // SA1019, see above
		return -1
	}
	n := 0
	for _, v := range vec {
		if v&1 != 0 {
			n++
		}
	}
	return float64(n) / float64(len(vec))
}
