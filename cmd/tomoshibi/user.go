// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/importer"
	"github.com/shunnag/tomoshibi/internal/store"
)

func cmdUser(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "create" {
		return cmdUserCreate(ctx, args[1:], stdin, stdout, stderr)
	}
	fmt.Fprintln(stderr, "usage: tomoshibi user create --email E --name N --password-stdin [--admin] [--user-key KEY] [--data DIR]")
	return 2
}

// cmdUserCreate creates an account (DESIGN 4.3, 11.2). The data directory is
// created when it does not exist yet, so that the first administrator can
// be made before the first start.
func cmdUserCreate(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("user create", stderr)
	data := dataFlag(fs)
	email := fs.String("email", "", "e-mail address used to sign in (required)")
	name := fs.String("name", "", "display name, at most 32 characters (required)")
	pwStdin := fs.Bool("password-stdin", false, "read the password from standard input; on a terminal it is asked twice without echo (required)")
	admin := fs.Bool("admin", false, "make the user an administrator")
	userKey := fs.String("user-key", "", "existing user key to import (8-48 characters of A-Z a-z 0-9 _ -), so that devices that use it keep working")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return parseStatus(err)
	}
	if len(pos) > 0 {
		return usageProblem(stderr, newProblem("余分な引数があります: %q", "unexpected argument %q", pos[0]))
	}
	*email = strings.TrimSpace(*email)
	switch {
	case *email == "":
		return usageProblem(stderr, newProblem("--email でメールアドレスを指定してください。", "--email is required"))
	case strings.TrimSpace(*name) == "":
		return usageProblem(stderr, newProblem("--name で表示名を指定してください。", "--name is required"))
	case !*pwStdin:
		return usageProblem(stderr, newProblem("--password-stdin を付けて、パスワードを標準入力から渡してください。", "--password-stdin is required: the password is read from standard input"))
	}
	if p := importer.CheckEmail(*email); p != nil {
		return report(stderr, p)
	}
	if p := importer.CheckText("--name", "表示名", *name, importer.MaxUserName); p != nil {
		return report(stderr, p)
	}
	if *userKey != "" {
		if p := importer.CheckUserKey(*userKey); p != nil {
			return report(stderr, p)
		}
	}

	o, err := openOffline(ctx, *data, true)
	if err != nil {
		return report(stderr, err)
	}
	defer func() { _ = o.close() }()
	users := o.db.Users()
	if _, err := users.ByEmail(ctx, *email); err == nil {
		return report(stderr, newProblem("メールアドレス %s のユーザーはすでにいます。", "a user with the e-mail address %s already exists", *email))
	} else if !errors.Is(err, store.ErrNotFound) {
		return report(stderr, err)
	}
	if *userKey != "" {
		if _, err := users.ByUserKey(ctx, *userKey); err == nil {
			return report(stderr, newProblem("そのユーザーキーは、ほかのユーザーが使っています。", "the user key belongs to another user"))
		} else if !errors.Is(err, store.ErrNotFound) {
			return report(stderr, err)
		}
	}
	password, err := readPassword(stdin, stderr)
	if err != nil {
		return report(stderr, err)
	}
	if p := checkPassword(password, *email, int(o.settings.Int(config.KeyAuthPasswordMin))); p != nil {
		return report(stderr, p)
	}
	role := domain.RoleMember
	if *admin {
		role = domain.RoleAdmin
	}
	u, err := users.Create(ctx, store.UserCreate{
		Email: *email, Name: *name, PasswordHash: hashPassword(password), Role: role,
		State: domain.UserActive, UserKey: *userKey, Now: time.Now(),
	})
	if errors.Is(err, store.ErrConflict) {
		return report(stderr, newProblem("メールアドレスかユーザーキーが、ほかのユーザーと重なっています。", "the e-mail address or the user key is already in use"))
	}
	if err != nil {
		return report(stderr, err)
	}
	key := u.UserKey
	if key == "" {
		key = "-"
	}
	fmt.Fprintf(stdout, "ユーザーを作りました / user created\n  id:      %d\n  email:   %s\n  name:    %s\n  role:    %s\n  userKey: %s\n  data:    %s\n",
		u.ID, u.Email, u.Name, u.Role, key, o.dir)
	return 0
}
