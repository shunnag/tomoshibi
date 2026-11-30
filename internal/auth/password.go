// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Params are the argon2id cost parameters of new hashes. Stored hashes are
// PHC strings that record their own parameters, so changing Params never
// invalidates existing passwords.
type Params struct {
	MemoryKiB uint32
	Time      uint32
	Threads   uint8
	SaltLen   uint32
	KeyLen    uint32
}

// DefaultParams are the start parameters of DESIGN 11.2: argon2id, 19 MiB,
// 2 passes, 1 lane.
var DefaultParams = Params{MemoryKiB: 19 * 1024, Time: 2, Threads: 1, SaltLen: 16, KeyLen: 32}

// Password policy limits (SPEC 2.1, DESIGN 11.2).
const (
	// MinPassword is the smallest allowed auth.password_min.
	MinPassword = 8
	// MaxPasswordBytes bounds the work an attacker can request per hash.
	MaxPasswordBytes = 1024
)

// Policy errors returned by CheckPassword.
var (
	ErrPasswordTooShort = errors.New("auth: password too short")
	ErrPasswordTooLong  = errors.New("auth: password too long")
	ErrPasswordIsEmail  = errors.New("auth: password equals the e-mail address")
	ErrPasswordCommon   = errors.New("auth: password is on the deny list")
)

// denyList holds passwords that meet the length rule but are guessed first
// (compared case-insensitively). Kept deliberately short: the length rule
// does most of the work.
var denyList = map[string]bool{
	"password": true, "password1": true, "password12": true, "password123": true,
	"12345678": true, "123456789": true, "1234567890": true, "87654321": true,
	"11111111": true, "00000000": true, "88888888": true, "abcd1234": true,
	"qwertyui": true, "qwerty123": true, "iloveyou": true, "letmein1": true,
	"abcdefgh": true, "asdfghjk": true, "1qaz2wsx": true, "passw0rd": true,
	"tomoshibi": true, "ambient1": true, "administrator": true, "changeme": true,
}

// CheckPassword applies the password policy of DESIGN 11.2: at least min
// characters (never below MinPassword), at most MaxPasswordBytes bytes, not
// the e-mail address and not on the deny list.
func CheckPassword(password, email string, min int) error {
	if min < MinPassword {
		min = MinPassword
	}
	switch {
	case len(password) > MaxPasswordBytes:
		return ErrPasswordTooLong
	case utf8.RuneCountInString(password) < min:
		return ErrPasswordTooShort
	case email != "" && strings.EqualFold(password, email):
		return ErrPasswordIsEmail
	case denyList[strings.ToLower(password)]:
		return ErrPasswordCommon
	}
	return nil
}

// HashPassword returns the argon2id PHC string of password with p.
func HashPassword(password string, p Params) string {
	salt := make([]byte, p.SaltLen)
	_, _ = rand.Read(salt) // crypto/rand.Read never fails (Go 1.24+)
	key := argon2.IDKey([]byte(password), salt, p.Time, p.MemoryKiB, p.Threads, p.KeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.MemoryKiB, p.Time, p.Threads,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

// errMalformedHash reports a stored hash that is not an argon2id PHC string
// this package can verify.
var errMalformedHash = errors.New("auth: malformed password hash")

// Upper bounds of parameters accepted from a stored hash, so that a damaged
// database row cannot make one verification allocate gigabytes.
const (
	maxMemoryKiB = 1 << 20 // 1 GiB
	maxTime      = 64
	maxKeyLen    = 1024
)

// VerifyPassword reports whether password matches the PHC string phc, in
// constant time with respect to the key. A hash it cannot parse is an error.
func VerifyPassword(phc, password string) (bool, error) {
	parts := strings.Split(phc, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return false, errMalformedHash
	}
	var m, t uint64
	var p uint64
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return false, errMalformedHash
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return false, errMalformedHash
		}
		switch k {
		case "m":
			m = n
		case "t":
			t = n
		case "p":
			p = n
		default:
			return false, errMalformedHash
		}
	}
	if m == 0 || m > maxMemoryKiB || t == 0 || t > maxTime || p == 0 || p > 255 {
		return false, errMalformedHash
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false, errMalformedHash
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) == 0 || len(want) > maxKeyLen {
		return false, errMalformedHash
	}
	got := argon2.IDKey([]byte(password), salt, uint32(t), uint32(m), uint8(p), uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
