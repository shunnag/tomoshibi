// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

const backupUsage = "usage: tomoshibi backup restore --from FILE|DIR --data DIR [--force]"

func cmdBackup(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "restore" {
		fmt.Fprintln(stderr, backupUsage)
		return 2
	}
	fs := newFlagSet("backup restore", stderr)
	from := fs.String("from", "", "backup archive, SQLite snapshot, or unpacked backup directory")
	data := fs.String("data", "", "destination data directory (required)")
	force := fs.Bool("force", false, "replace a populated directory and keep its previous contents alongside it")
	if err := fs.Parse(args[1:]); err != nil {
		return parseStatus(err)
	}
	if *from == "" || *data == "" || fs.NArg() != 0 {
		fmt.Fprintln(stderr, backupUsage)
		return 2
	}
	dir, err := filepath.Abs(*data)
	if err != nil {
		return report(stderr, err)
	}
	previous, err := backup.Restore(ctx, *from, dir, *force)
	if previous != "" {
		fmt.Fprintf(stdout, "復元前のデータ / Previous data: %s\n", previous)
	}
	if errors.Is(err, sqlite.ErrLocked) {
		return report(stderr, newProblem("データディレクトリ %s は使用中です。サーバーを停止してから復元してください。",
			"the data directory %s is in use. Stop the running server before restoring.", dir))
	}
	if err != nil {
		return report(stderr, err)
	}
	fmt.Fprintf(stdout, "復元先 / Restored directory: %s\n", dir)
	fmt.Fprintln(stdout, "このディレクトリを --data に指定して Tomoshibi を起動し、Web 画面で復元したチャネルを確認してください。")
	fmt.Fprintln(stdout, "Start Tomoshibi with this directory as --data, then verify the restored channels in the web UI.")
	return 0
}
