// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/shunnag/tomoshibi/internal/auth"
)

// The password hash (argon2id with the start parameters of DESIGN 11.2) and
// the password policy live in internal/auth, which the server uses as well;
// this file only reads the password and words the policy errors.

// hashPassword returns the argon2id PHC string of password.
func hashPassword(password string) string { return auth.HashPassword(password, auth.DefaultParams) }

// checkPassword applies the password policy of DESIGN 11.2 (min is
// auth.password_min).
func checkPassword(password, email string, min int) *problem {
	err := auth.CheckPassword(password, email, min)
	if min < auth.MinPassword {
		min = auth.MinPassword
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, auth.ErrPasswordTooShort):
		return newProblem("パスワードは %d 文字以上にしてください。", "the password must have at least %d characters", min)
	case errors.Is(err, auth.ErrPasswordTooLong):
		return newProblem("パスワードが長すぎます（%d バイトまで）。", "the password is too long (at most %d bytes)", auth.MaxPasswordBytes)
	case errors.Is(err, auth.ErrPasswordIsEmail):
		return newProblem("メールアドレスはパスワードに使えません。", "the e-mail address cannot be the password")
	case errors.Is(err, auth.ErrPasswordCommon):
		return newProblem("よく使われるパスワードは使えません。推測されにくいものにしてください。", "this password is too common; choose one that is harder to guess")
	}
	return newProblem("パスワードが使えません: %v", "the password cannot be used: %v", err)
}

// readPassword reads the password from stdin: on a terminal it prompts
// twice without echo; otherwise it takes the whole input, without one
// trailing line end, which must be a single line.
func readPassword(stdin io.Reader, stderr io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(stderr, "パスワード / password: ")
		a, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		fmt.Fprint(stderr, "もう一度 / again: ")
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		if string(a) != string(b) {
			return "", newProblem("2 回入力したパスワードが一致しません。", "the two passwords differ")
		}
		return string(a), nil
	}
	b, err := io.ReadAll(io.LimitReader(stdin, auth.MaxPasswordBytes+3))
	if err != nil {
		return "", err
	}
	s := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if strings.ContainsAny(s, "\r\n") {
		return "", newProblem("パスワードは 1 行で渡してください。", "give the password on one line")
	}
	return s, nil
}
