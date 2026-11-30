// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// Restore installs a verified archive, unpacked backup, or SQLite snapshot.
// When force replaces a populated directory, previous names its retained copy.
func Restore(ctx context.Context, from, data string, force bool) (previous string, err error) {
	if from == "" || data == "" {
		return "", errors.New("restore requires a backup source and a data directory")
	}
	data, err = filepath.Abs(data)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(data)
	if parent == data {
		return "", errors.New("cannot restore over a filesystem root")
	}
	stage, err := os.MkdirTemp(parent, ".tomoshibi-restore-")
	if err != nil {
		return "", err
	}
	defer func() {
		if previous != stage {
			err = errors.Join(err, os.RemoveAll(stage))
		}
	}()
	if err := os.Chmod(stage, 0o700); err != nil {
		return "", err
	}
	if err := unpack(from, stage); err != nil {
		return "", fmt.Errorf("read backup: %w", err)
	}
	if err := sqlite.CheckSnapshot(ctx, stage); err != nil {
		return "", err
	}
	db, err := sqlite.Open(ctx, sqlite.Options{Dir: stage})
	if err != nil {
		return "", fmt.Errorf("open restored store: %w", err)
	}
	if err := db.Close(); err != nil {
		return "", err
	}
	if err := os.Remove(filepath.Join(stage, sqlite.LockName)); err != nil {
		return "", err
	}
	// Open may have migrated the database or generated a key. Flush the
	// final bytes after the last SQLite connection has closed.
	files, err := os.ReadDir(stage)
	if err != nil {
		return "", err
	}
	for _, file := range files {
		path := filepath.Join(stage, file.Name())
		if err := os.Chmod(path, 0o600); err != nil {
			return "", err
		}
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return "", err
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return "", err
		}
	}
	if err := syncDir(stage); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return install(stage, data, force)
}

func unpack(from, stage string) error {
	info, err := os.Stat(from)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return copySnapshot(filepath.Join(from, DatabaseName), stage)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", from)
	}
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReader(f)
	const magic = "SQLite format 3\x00"
	if prefix, _ := r.Peek(len(magic)); string(prefix) == magic {
		return copySnapshot(from, stage)
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			// tar EOF can precede the gzip checksum and length trailer.
			_, err = io.Copy(io.Discard, gz)
			return err
		}
		if err != nil {
			return err
		}
		switch h.Name {
		case DatabaseName, ConfigName, SecretsName:
		default:
			return fmt.Errorf("unexpected archive member %q", h.Name)
		}
		if h.Typeflag != tar.TypeReg {
			return fmt.Errorf("archive member %q is not a regular file", h.Name)
		}
		if err := writeMember(stage, h.Name, tr); err != nil {
			return err
		}
	}
}

func copySnapshot(snapshot, stage string) error {
	// A live database or hot rollback journal is not a standalone snapshot.
	for _, suffix := range []string{"-wal", "-journal"} {
		if _, err := os.Lstat(snapshot + suffix); err == nil {
			return fmt.Errorf("%s has a %s sidecar; use a completed snapshot", snapshot, suffix)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, name := range []string{DatabaseName, ConfigName, SecretsName} {
		path := filepath.Join(filepath.Dir(snapshot), name)
		if name == DatabaseName {
			path = snapshot
		}
		info, err := os.Lstat(path)
		if name != DatabaseName && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		if err := errors.Join(writeMember(stage, name, f), f.Close()); err != nil {
			return err
		}
	}
	return nil
}

func writeMember(stage, name string, r io.Reader) error {
	f, err := os.OpenFile(filepath.Join(stage, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Chmod(0o600), f.Close())
}
