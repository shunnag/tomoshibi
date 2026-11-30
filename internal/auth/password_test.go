// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"errors"
	"strings"
	"testing"
)

// cheap are test parameters: correct algorithm, negligible cost.
var cheap = Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

func TestHashVerify(t *testing.T) {
	h := HashPassword("correct horse battery", cheap)
	if !strings.HasPrefix(h, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("hash = %q", h)
	}
	if ok, err := VerifyPassword(h, "correct horse battery"); !ok || err != nil {
		t.Fatalf("verify = %v, %v", ok, err)
	}
	if ok, err := VerifyPassword(h, "correct horse batterx"); ok || err != nil {
		t.Fatalf("wrong password verified: %v, %v", ok, err)
	}
	if a, b := HashPassword("x", cheap), HashPassword("x", cheap); a == b {
		t.Fatal("salt is not random")
	}
}

func TestDefaultParamsFormat(t *testing.T) {
	h := HashPassword("a long enough password", DefaultParams)
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash = %q", h)
	}
}

func TestVerifyMalformed(t *testing.T) {
	for _, phc := range []string{
		"",
		"plain",
		"$argon2i$v=19$m=64,t=1,p=1$c2FsdHNhbHQ$a2V5",
		"$argon2id$v=18$m=64,t=1,p=1$c2FsdHNhbHQ$a2V5",
		"$argon2id$v=19$m=64,t=1$c2FsdHNhbHQ$a2V5x",
		"$argon2id$v=19$m=0,t=1,p=1$c2FsdHNhbHQ$a2V5",
		"$argon2id$v=19$m=99999999,t=1,p=1$c2FsdHNhbHQ$a2V5",
		"$argon2id$v=19$m=64,t=1,p=1$!!$a2V5",
		"$argon2id$v=19$m=64,t=1,p=1,x=2$c2FsdHNhbHQ$a2V5",
	} {
		if ok, err := VerifyPassword(phc, "x"); ok || !errors.Is(err, errMalformedHash) {
			t.Errorf("%q: %v, %v", phc, ok, err)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	tests := []struct {
		pw, email string
		min       int
		want      error
	}{
		{"correct horse", "a@example.invalid", 8, nil},
		{"short", "", 8, ErrPasswordTooShort},
		{"seven77", "", 0, ErrPasswordTooShort}, // never below MinPassword
		{"ninechars", "", 10, ErrPasswordTooShort},
		{"日本語のパスワード", "", 8, nil}, // characters, not bytes
		{strings.Repeat("x", MaxPasswordBytes+1), "", 8, ErrPasswordTooLong},
		{"A@Example.Invalid", "a@example.invalid", 8, ErrPasswordIsEmail},
		{"PassWord1", "", 8, ErrPasswordCommon},
	}
	for _, tt := range tests {
		if err := CheckPassword(tt.pw, tt.email, tt.min); !errors.Is(err, tt.want) {
			t.Errorf("CheckPassword(%q) = %v, want %v", tt.pw, err, tt.want)
		}
	}
}
