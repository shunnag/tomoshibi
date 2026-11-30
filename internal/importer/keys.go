// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package importer

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Key and text rules of SPEC 1.2, 2.1-2.3 and DESIGN 7 for imported
// objects (the command line and the admin import share them).

// Limits of imported values.
const (
	MaxChannelID     = 1<<31 - 1 // SPEC 1.2: clients print ids with %d
	MaxImportedKey   = 17        // SPEC 1.2: 18-byte client buffers
	MaxUserName      = 32        // SPEC 2.1
	MaxChannelName   = 80        // SPEC 2.2
	MaxFieldName     = 80        // SPEC 2.2
	MinUserKey       = 8         // SPEC 1.2
	MaxUserKey       = 48        // SPEC 1.2
	userKeyBudget    = 69        // SPEC 1.2: key + id digits + host on port 80
	originalHostName = "ambidata.io"
	maxEmail         = 254
)

// newHexKey returns n random lower-case hex characters (n even).
func newHexKey(n int) string {
	b := make([]byte, n/2)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+)
	return hex.EncodeToString(b)
}

// NewChannelKey is a generated write or read key: 16 lower-case hex.
func NewChannelKey() string { return newHexKey(16) }

// IsLowerHex reports whether s is n lower-case hex characters.
func IsLowerHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// CheckChannelKey validates an imported write or read key (DESIGN 7): at
// most 17 bytes of printable ASCII without quote, backslash, ampersand or
// white space. A key that is not 16 lower-case hex is legal but earns a
// warning.
func CheckChannelKey(which, k string) (warning *Problem, err *Problem) {
	if k == "" || len(k) > MaxImportedKey {
		return nil, NewProblem("%s は 1 から %d 文字にしてください（%q）。", "%s must have 1 to %d characters (%q)", which, MaxImportedKey, k)
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if c <= ' ' || c >= 0x7f || c == '"' || c == '\\' || c == '&' {
			return nil, NewProblem("%s に使えない文字があります（%q）。英数字と記号（\" \\ & と空白を除く）だけが使えます。",
				"%s contains a character that is not allowed (%q): use printable ASCII without quote, backslash, ampersand or space", which, k)
		}
	}
	if !IsLowerHex(k, 16) {
		return NewProblem("%s %q は 16 文字の 16 進数ではありません。元のキーをそのまま使うときは問題ありません。",
			"%s %q is not 16 lower-case hex characters; this is fine when it is the original key", which, k), nil
	}
	return nil, nil
}

// CheckUserKey validates an imported user key: 8..48 characters of
// [A-Za-z0-9_-] (SPEC 1.2).
func CheckUserKey(k string) *Problem {
	ok := len(k) >= MinUserKey && len(k) <= MaxUserKey
	for i := 0; ok && i < len(k); i++ {
		c := k[i]
		ok = c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '-'
	}
	if !ok {
		return NewProblem("ユーザーキーは、英数字・_・- の %d から %d 文字にしてください。", "the user key must have %d to %d characters of A-Z, a-z, 0-9, _ and -", MinUserKey, MaxUserKey)
	}
	return nil
}

// UserKeyWarning warns when the official Arduino delete request of channel
// ch, sent to the original host name, would not fit its 180-byte buffer
// (SPEC 1.2: key + id digits + host length <= 69).
func UserKeyWarning(userKey string, ch int64) *Problem {
	if userKey == "" || len(userKey)+len(strconv.FormatInt(ch, 10))+len(originalHostName) <= userKeyBudget {
		return nil
	}
	return NewProblem("ユーザーキーが長いため、公式 Arduino ライブラリはチャネル %d のデータ削除の要求を正しく作れない場合があります。",
		"the user key is long: the official Arduino library may not be able to build the delete request for channel %d", ch)
}

// CheckDeviceKey validates a device key: 1..max bytes of UTF-8 without
// control characters (SPEC 1.2, 2.3).
func CheckDeviceKey(k string, max int64) *Problem {
	if k == "" || int64(len(k)) > max {
		return NewProblem("デバイスキーは 1 から %d バイトにしてください（%q）。", "a device key must have 1 to %d bytes (%q)", max, k)
	}
	if !utf8.ValidString(k) || strings.IndexFunc(k, func(r rune) bool { return r < ' ' || r == 0x7f }) >= 0 {
		return NewProblem("デバイスキーに使えない文字があります（%q）。", "the device key %q contains a control character", k)
	}
	return nil
}

// CheckText validates a name of at most max characters.
func CheckText(what, whatJa, s string, max int) *Problem {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return &Problem{Ja: fmt.Sprintf("%s は %d 文字以内にしてください。", whatJa, max), En: fmt.Sprintf("%s must have at most %d characters", what, max)}
	}
	return nil
}

// CheckEmail does the minimal syntax check of an e-mail address.
func CheckEmail(e string) *Problem {
	local, domain, ok := strings.Cut(e, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") || len(e) > maxEmail ||
		strings.IndexFunc(e, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0 {
		return NewProblem("メールアドレス %q の形が正しくありません。", "%q is not an e-mail address", e)
	}
	return nil
}

// FieldIndex returns N for "dN" (1..8), or 0.
func FieldIndex(s string) int {
	if len(s) == 2 && (s[0] == 'd' || s[0] == 'D') && s[1] >= '1' && s[1] <= '8' {
		return int(s[1] - '0')
	}
	return 0
}
