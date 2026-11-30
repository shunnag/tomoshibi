// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Key and text rules of SPEC 1.2, 2.1-2.3 and DESIGN 7 as the offline
// commands apply them. When M2 implements channel import in core and the
// importer, these move there.

const (
	maxChannelID     = 1<<31 - 1 // SPEC 1.2: clients print ids with %d
	maxImportedKey   = 17        // SPEC 1.2: 18-byte client buffers
	maxUserName      = 32        // SPEC 2.1
	maxChannelName   = 80        // SPEC 2.2
	maxFieldName     = 80        // SPEC 2.2
	minUserKey       = 8         // SPEC 1.2
	maxUserKey       = 48        // SPEC 1.2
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

// newChannelKey is a generated write or read key: 16 lower-case hex.
func newChannelKey() string { return newHexKey(16) }

// isLowerHex reports whether s is n lower-case hex characters.
func isLowerHex(s string, n int) bool {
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

// checkChannelKey validates an imported write or read key (DESIGN 7): at
// most 17 bytes of printable ASCII without quote, backslash, ampersand or
// white space. A key that is not 16 lower-case hex is legal but earns a
// warning.
func checkChannelKey(which, k string) (warning *problem, err *problem) {
	if k == "" || len(k) > maxImportedKey {
		return nil, newProblem("%s は 1 から %d 文字にしてください（%q）。", "%s must have 1 to %d characters (%q)", which, maxImportedKey, k)
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if c <= ' ' || c >= 0x7f || c == '"' || c == '\\' || c == '&' {
			return nil, newProblem("%s に使えない文字があります（%q）。英数字と記号（\" \\ & と空白を除く）だけが使えます。",
				"%s contains a character that is not allowed (%q): use printable ASCII without quote, backslash, ampersand or space", which, k)
		}
	}
	if !isLowerHex(k, 16) {
		return newProblem("%s %q は 16 文字の 16 進数ではありません。元のキーをそのまま使うときは問題ありません。",
			"%s %q is not 16 lower-case hex characters; this is fine when it is the original key", which, k), nil
	}
	return nil, nil
}

// checkUserKey validates an imported user key: 8..48 characters of
// [A-Za-z0-9_-] (SPEC 1.2).
func checkUserKey(k string) *problem {
	ok := len(k) >= minUserKey && len(k) <= maxUserKey
	for i := 0; ok && i < len(k); i++ {
		c := k[i]
		ok = c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '-'
	}
	if !ok {
		return newProblem("ユーザーキーは、英数字・_・- の %d から %d 文字にしてください。", "the user key must have %d to %d characters of A-Z, a-z, 0-9, _ and -", minUserKey, maxUserKey)
	}
	return nil
}

// userKeyWarning warns when the official Arduino delete request of channel
// ch, sent to the original host name, would not fit its 180-byte buffer
// (SPEC 1.2: key + id digits + host length <= 69).
func userKeyWarning(userKey string, ch int64) *problem {
	if userKey == "" || len(userKey)+len(strconv.FormatInt(ch, 10))+len(originalHostName) <= userKeyBudget {
		return nil
	}
	return newProblem("ユーザーキーが長いため、公式 Arduino ライブラリはチャネル %d のデータ削除の要求を正しく作れない場合があります。",
		"the user key is long: the official Arduino library may not be able to build the delete request for channel %d", ch)
}

// checkDeviceKey validates a device key: 1..max bytes of UTF-8 without
// control characters (SPEC 1.2, 2.3).
func checkDeviceKey(k string, max int64) *problem {
	if k == "" || int64(len(k)) > max {
		return newProblem("デバイスキーは 1 から %d バイトにしてください（%q）。", "a device key must have 1 to %d bytes (%q)", max, k)
	}
	if !utf8.ValidString(k) || strings.IndexFunc(k, func(r rune) bool { return r < ' ' || r == 0x7f }) >= 0 {
		return newProblem("デバイスキーに使えない文字があります（%q）。", "the device key %q contains a control character", k)
	}
	return nil
}

// checkText validates a name of at most max characters.
func checkText(what, whatJa, s string, max int) *problem {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return &problem{ja: fmt.Sprintf("%s は %d 文字以内にしてください。", whatJa, max), en: fmt.Sprintf("%s must have at most %d characters", what, max)}
	}
	return nil
}

// checkEmail does the minimal syntax check of an e-mail address.
func checkEmail(e string) *problem {
	local, domain, ok := strings.Cut(e, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") || len(e) > maxEmail ||
		strings.IndexFunc(e, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0 {
		return newProblem("メールアドレス %q の形が正しくありません。", "%q is not an e-mail address", e)
	}
	return nil
}

// fieldIndex returns N for "dN" (1..8), or 0.
func fieldIndex(s string) int {
	if len(s) == 2 && (s[0] == 'd' || s[0] == 'D') && s[1] >= '1' && s[1] <= '8' {
		return int(s[1] - '0')
	}
	return 0
}
