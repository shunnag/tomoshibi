// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// The offline commands (user, channel, device-key, export) open the data
// directory through the store. The running server holds the directory lock,
// so they work only while it is stopped (SPEC amendment A6); on a running
// instance the web setup and the admin import pages are the documented path.

// problem is a mistake in the input or the data, reported in Japanese and
// English. Both texts take the same arguments in the same order.
type problem struct{ ja, en string }

func (p *problem) Error() string { return p.en }

func newProblem(ja, en string, args ...any) *problem {
	return &problem{ja: fmt.Sprintf(ja, args...), en: fmt.Sprintf(en, args...)}
}

// report prints err for the user and returns exit status 1.
func report(stderr io.Writer, err error) int {
	var p *problem
	if errors.As(err, &p) {
		fmt.Fprintf(stderr, "エラー: %s\nerror: %s\n", p.ja, p.en)
		return 1
	}
	fmt.Fprintf(stderr, "エラー / error: %v\n", err)
	return 1
}

// warn prints a warning in both languages.
func warn(stderr io.Writer, p *problem) {
	fmt.Fprintf(stderr, "注意: %s\nwarning: %s\n", p.ja, p.en)
}

// lockedProblem is the answer when the server holds the data directory.
func lockedProblem(dir string) *problem {
	return newProblem(
		"データディレクトリ %s は、動いている Tomoshibi サーバーが使っています。"+
			"このコマンドは、サーバーを止めてから実行してください（例: docker compose stop、sudo systemctl stop tomoshibi）。"+
			"終わったら、サーバーをもう一度起動します。"+
			"サーバーを動かしたままで同じことをする機能は、Web の管理画面に用意する予定です。",
		"the data directory %s is in use by a running Tomoshibi server. "+
			"Stop the server first (for example: docker compose stop, or sudo systemctl stop tomoshibi), "+
			"run this command again, then start the server. "+
			"The web admin pages will offer the same function on a running server.",
		dir)
}

// permissionProblem is the answer when the data directory belongs to
// another user (the systemd unit runs the server as user tomoshibi).
func permissionProblem(dir string) *problem {
	return newProblem("データディレクトリ %s を使う権限がありません。サーバーと同じユーザーで実行してください（例: sudo -u tomoshibi tomoshibi ...）。",
		"no permission to use the data directory %s; run the command as the server's user (for example: sudo -u tomoshibi tomoshibi ...)", dir)
}

// offline is a data directory opened by an offline command.
type offline struct {
	db       *sqlite.DB
	settings config.Snapshot
	dir      string
}

// openOffline opens the data directory dir. With create unset the database
// must already exist, so that a mistyped --data never creates an empty
// instance. The caller must call close on every path: the directory lock
// also keeps a second open in the same process out.
func openOffline(ctx context.Context, dir string, create bool) (*offline, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if !create {
		if _, err := os.Stat(filepath.Join(abs, sqlite.FileName)); err != nil {
			switch {
			case errors.Is(err, fs.ErrNotExist):
				return nil, newProblem("%s に Tomoshibi のデータが見つかりません。--data でデータディレクトリを指定してください。",
					"no Tomoshibi data in %s; name the data directory with --data", abs)
			case errors.Is(err, fs.ErrPermission):
				return nil, permissionProblem(abs)
			}
			return nil, err
		}
	}
	db, err := sqlite.Open(ctx, sqlite.Options{Dir: abs})
	switch {
	case errors.Is(err, sqlite.ErrLocked):
		return nil, lockedProblem(abs)
	case errors.Is(err, fs.ErrPermission):
		return nil, permissionProblem(abs)
	case err != nil:
		return nil, err
	}
	s, err := loadSettings(ctx, db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	db.Maintenance().SetNativeStart(s.Int(config.KeyIDsNativeStart))
	return &offline{db: db, settings: s, dir: abs}, nil
}

func (o *offline) close() error { return o.db.Close() }

// loadSettings builds the runtime settings snapshot from the settings
// table as the server does; invalid stored values are ignored.
func loadSettings(ctx context.Context, db *sqlite.DB) (config.Snapshot, error) {
	rows, err := db.Settings().All(ctx)
	if err != nil {
		return config.Snapshot{}, err
	}
	s := config.Defaults()
	for _, row := range rows {
		var v any
		if json.Unmarshal([]byte(row.Value), &v) != nil {
			continue
		}
		if next, err := s.With(row.Key, v); err == nil {
			s = next
		}
	}
	return s, nil
}

// newFlagSet returns a flag set that reports errors to stderr.
func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// dataFlag adds --data with the server's default.
func dataFlag(fs *flag.FlagSet) *string {
	return fs.String("data", config.DefaultBootstrap().Storage.DataDir, "data directory (the same as the server's --data)")
}

// parseArgs parses flags placed before, between or after positional
// arguments; everything after "--" is positional.
func parseArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos, rest []string
	for i, a := range args {
		if a == "--" {
			args, rest = args[:i], args[i+1:]
			break
		}
	}
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	return append(pos, rest...), nil
}

// parseStatus is the exit status of a flag error: 0 for -h, else 2.
func parseStatus(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	return 2
}

// setFlags reports which flags were given on the command line.
func setFlags(fs *flag.FlagSet) map[string]bool {
	m := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { m[f.Name] = true })
	return m
}

// usageProblem prints a usage mistake and returns exit status 2.
func usageProblem(stderr io.Writer, p *problem) int {
	report(stderr, p)
	return 2
}
