// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"github.com/shunnag/tomoshibi/internal/store/sqlite"
	"golang.org/x/sys/windows"
)

var (
	ktm               = windows.NewLazySystemDLL("ktmw32.dll")
	createTransaction = ktm.NewProc("CreateTransaction")
	commitTransaction = ktm.NewProc("CommitTransaction")
	kernel            = windows.NewLazySystemDLL("kernel32.dll")
	moveTransacted    = kernel.NewProc("MoveFileTransactedW")
	removeTransacted  = kernel.NewProc("RemoveDirectoryTransactedW")
)

// File contents have already been flushed. Windows persists the publication
// with a write-through move or a synchronous filesystem transaction commit.
func syncDir(string) error { return nil }

func transaction(fn func(uintptr) error) error {
	for _, proc := range []*windows.LazyProc{createTransaction, commitTransaction, moveTransacted, removeTransacted} {
		if err := proc.Find(); err != nil {
			return fmt.Errorf("Windows filesystem transactions are unavailable: %w", err)
		}
	}
	tx, _, err := createTransaction.Call(0, 0, 0, 0, 0, 0, 0)
	if windows.Handle(tx) == windows.InvalidHandle {
		return err
	}
	// Closing the last handle rolls back an uncommitted transaction.
	defer windows.CloseHandle(windows.Handle(tx))
	if err := fn(tx); err != nil {
		return err
	}
	if ok, _, err := commitTransaction.Call(tx); ok == 0 {
		return err
	}
	return nil
}

func moveInTransaction(tx uintptr, src, dst string) error {
	from, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	ok, _, err := moveTransacted.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), 0, 0, 0, tx)
	if ok == 0 {
		return &os.LinkError{Op: "move", Old: src, New: dst, Err: err}
	}
	return nil
}

func installEmpty(stage, data string, exists bool) error {
	dst, err := windows.UTF16PtrFromString(data)
	if err != nil {
		return err
	}
	if !exists {
		src, err := windows.UTF16PtrFromString(stage)
		if err != nil {
			return err
		}
		return windows.MoveFileEx(src, dst, windows.MOVEFILE_WRITE_THROUGH)
	}
	return transaction(func(tx uintptr) error {
		if ok, _, err := removeTransacted.Call(uintptr(unsafe.Pointer(dst)), tx); ok == 0 {
			return err
		}
		return moveInTransaction(tx, stage, data)
	})
}

func replaceLocked(stage, data string) (string, error) {
	// The server's lock handle denies all sharing. Keep that file in place
	// and commit the moves of the other children as a single transaction.
	old, err := os.MkdirTemp(filepath.Dir(data), ".tomoshibi-previous-")
	if err != nil {
		return "", err
	}
	moveContents := func(tx uintptr, src, dst string) error {
		files, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, f := range files {
			if f.Name() == sqlite.LockName {
				continue
			}
			if err := moveInTransaction(tx, filepath.Join(src, f.Name()), filepath.Join(dst, f.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	err = transaction(func(tx uintptr) error {
		if err := moveContents(tx, data, old); err != nil {
			return err
		}
		return moveContents(tx, stage, data)
	})
	if err != nil {
		_ = os.Remove(old)
		return "", err
	}
	return old, nil
}
