// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/shunnag/tomoshibi/internal/app"
	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/config"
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
	force := fs.Bool("force", false, "replace a Tomoshibi data directory and keep its previous contents beside it")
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
	// --- last-data: say where the data goes before anything happens ---
	fmt.Fprintf(stdout, "復元先 / Destination: %s\n", dir)
	if *force {
		fmt.Fprintln(stdout, "ここに Tomoshibi のデータがあれば、今の内容は隣の .tomoshibi- で始まるフォルダーに残します。")
		fmt.Fprintln(stdout, "If it holds Tomoshibi data, its current contents are kept in a folder beside it whose name starts with .tomoshibi-.")
	}
	res, err := backup.Restore(ctx, backup.RestoreOptions{From: *from, Data: dir, Force: *force, FreeBytes: app.FreeBytes,
		BackupDir: pinnedBackupDir(dir)})
	if res.Previous != "" {
		fmt.Fprintf(stdout, "復元前のデータ / Previous data: %s\n", res.Previous)
	}
	for _, name := range res.Carried {
		fmt.Fprintf(stdout, "前のデータから移したもの / Moved from the previous data: %s\n", filepath.Join(dir, name))
	}
	// --- last-data: the restore is complete even when not everything
	// could be carried over; say so, and what is left to move ---
	var carry *backup.CarryError
	if errors.As(err, &carry) {
		for _, f := range carry.NotCarried {
			fmt.Fprintf(stdout, "前のデータから移せなかったもの / Not moved from the previous data: %s (%v)\n", filepath.Join(res.Previous, f.Name), f.Err)
		}
		fmt.Fprintf(stdout, "復元先 / Restored directory: %s\n", dir)
		fmt.Fprintln(stdout, "復元そのものは完了しています。データディレクトリは、バックアップから戻したデータに入れかわりました。")
		fmt.Fprintln(stdout, "The restore itself is complete: the data directory now holds the data restored from the backup.")
		return report(stderr, carryProblem(carry))
	}
	// --- end last-data ---
	if err != nil {
		return report(stderr, restoreProblem(err, dir))
	}
	// --- end last-data ---
	fmt.Fprintf(stdout, "復元先 / Restored directory: %s\n", dir)
	fmt.Fprintln(stdout, "このディレクトリを --data に指定して Tomoshibi を起動し、Web 画面で復元したチャネルを確認してください。")
	fmt.Fprintln(stdout, "Start Tomoshibi with this directory as --data, then verify the restored channels in the web UI.")
	if res.Previous != "" {
		fmt.Fprintln(stdout, "上で「移したもの」と表示したもの（バックアップ、証明書、tomoshibi.toml）は、復元先のディレクトリに入っています。復元前のデータは、動作を確認するまで消さないでください。")
		fmt.Fprintln(stdout, "The items listed above as moved (backups, certificates, tomoshibi.toml) are now in the restored directory. Keep the previous data until you have checked the restored instance.")
	}
	return 0
}

// --- last-data: restore errors with next steps in both languages ---

// pinnedBackupDir returns backup.dir as tomoshibi.toml in dir or the
// environment of this command sets it, nil when neither does (or the
// configuration cannot be read): the restore then reads the value stored
// in the replaced database.
func pinnedBackupDir(dir string) *string {
	l, err := config.Load(config.LoadOptions{Environ: environ(),
		Flags: []config.FlagValue{{Key: config.KeyStorageDataDir, Flag: "--data", Values: []string{dir}}}})
	if err != nil {
		return nil
	}
	p, ok := l.Pinned[config.KeyBackupDir]
	if !ok {
		return nil
	}
	s, ok := p.Value.(string)
	if !ok {
		return nil
	}
	return &s
}

// carryProblem says what to do with the entries that a completed restore
// could not carry over from the previous data.
func carryProblem(e *backup.CarryError) error {
	var names []string
	var mountJa, mountEn strings.Builder
	for _, f := range e.NotCarried {
		names = append(names, f.Name)
		if f.MountPoint {
			from, to := filepath.Join(e.Previous, f.Name), filepath.Join(e.Data, f.Name)
			fmt.Fprintf(&mountJa, "%s はマウントポイント（別のボリューム）のため移せません。今は %s にマウントされています。アンマウントしてから、%s にマウントし直してください。", f.Name, from, to)
			fmt.Fprintf(&mountEn, " %s is a mount point (another volume) and cannot be moved; it is now mounted at %s. Unmount it and mount it again at %s.", f.Name, from, to)
		}
	}
	list := strings.Join(names, ", ")
	return &problem{
		Ja: fmt.Sprintf("復元は完了しましたが、%s は前のデータから移せず、復元前のデータのフォルダー %s に残っています。サーバーを起動する前に、手で %s に移してください。%s",
			list, e.Previous, e.Data, mountJa.String()),
		En: fmt.Sprintf("the restore is complete, but %s could not be moved from the previous data and remain in the previous data folder %s. Move them into %s by hand before starting the server.%s",
			list, e.Previous, e.Data, mountEn.String()),
	}
}

// restoreProblem words the errors of a restore into dir.
func restoreProblem(err error, dir string) error {
	var foreign *backup.ForeignDirError
	var notEmpty *backup.NotEmptyError
	var member *backup.MemberError
	switch {
	case errors.Is(err, sqlite.ErrLocked):
		return newProblem("データディレクトリ %s は使用中です。サーバーを停止してから復元してください。",
			"the data directory %s is in use. Stop the running server before restoring.", dir)
	case errors.As(err, &foreign):
		found := strings.Join(foreign.Found, ", ")
		if foreign.More > 0 {
			found += fmt.Sprintf(" (+%d)", foreign.More)
		}
		return newProblem("%s は Tomoshibi のデータディレクトリではありません（%s がなく、%s があります）。何も変更していません。--force で置き換えられるのは Tomoshibi のデータディレクトリだけです。空のディレクトリか新しいディレクトリを --data に指定してください。",
			"%s is not a Tomoshibi data directory (there is no %s; it holds %s). Nothing was changed. --force replaces only a Tomoshibi data directory; give an empty or new directory as --data.",
			dir, backup.DatabaseName, found)
	case errors.As(err, &notEmpty):
		return newProblem("データディレクトリ %s は空ではありません。置き換えるときは --force を付けてください（今の内容は隣のフォルダーに残します）。",
			"data directory %s is not empty; use --force to replace it (its contents are kept in a folder beside it).", dir)
	case errors.Is(err, sqlite.ErrSecretsRequired):
		return newProblem("このバックアップには暗号化された設定（通知先や SMTP のパスワード）があるため、バックアップを取ったときの secrets.key が必要です。管理画面からダウンロードしたバックアップ（.tar.gz）には含まれています。手で取り出したファイルから復元するときは、元のデータディレクトリの secrets.key を tomoshibi.db と同じフォルダーに置いてから、もう一度実行してください。",
			"this backup holds encrypted settings (notification targets, the SMTP password) and requires secrets.key from the instance it came from. Backup archives (.tar.gz) downloaded from the admin page include it; to restore unpacked files, put the original data directory's secrets.key next to tomoshibi.db and run the command again.")
	case errors.As(err, &member):
		return newProblem("バックアップの %s（%d バイト）は受け付けられません。壊れたバックアップか、空き容量が足りません（%s）。",
			"%s in the backup (%d bytes) is refused: the backup is damaged or there is not enough free space (%s).",
			member.Name, member.Bytes, member.Reason)
	}
	return err
}

// --- end last-data ---
