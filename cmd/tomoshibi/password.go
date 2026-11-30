// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/term"
)

// Password hashing with the start parameters of DESIGN 11.2: argon2id,
// 19 MiB, 2 passes, 1 lane. The result is the standard PHC string, which
// records its parameters, so the verifier that internal/auth adds in M2 reads
// it whatever parameters it calibrates by then. This file moves to
// internal/auth when M2 implements accounts.
const (
	argonMemoryKiB = 19 * 1024
	argonTime      = 2
	argonThreads   = 1
	argonSaltLen   = 16
	argonKeyLen    = 32

	minPassword      = 8 // SPEC 2.1
	maxPasswordBytes = 1024
)

// hashPassword returns the argon2id PHC string of password.
func hashPassword(password string) string {
	salt := make([]byte, argonSaltLen)
	_, _ = rand.Read(salt) // crypto/rand.Read never fails (Go 1.24+)
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemoryKiB, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

// checkPassword applies the password policy of DESIGN 11.2 that needs no
// deny list: at least 8 characters and not the e-mail address.
func checkPassword(password, email string) *problem {
	switch {
	case utf8.RuneCountInString(password) < minPassword:
		return newProblem("パスワードは %d 文字以上にしてください。", "the password must have at least %d characters", minPassword)
	case len(password) > maxPasswordBytes:
		return newProblem("パスワードが長すぎます（%d バイトまで）。", "the password is too long (at most %d bytes)", maxPasswordBytes)
	case strings.EqualFold(password, email):
		return newProblem("メールアドレスはパスワードに使えません。", "the e-mail address cannot be the password")
	}
	return nil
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
	b, err := io.ReadAll(io.LimitReader(stdin, maxPasswordBytes+3))
	if err != nil {
		return "", err
	}
	s := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	if strings.ContainsAny(s, "\r\n") {
		return "", newProblem("パスワードは 1 行で渡してください。", "give the password on one line")
	}
	return s, nil
}
