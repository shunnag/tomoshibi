// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package target

import (
	"encoding/json"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/notify"
)

// Seal encrypts the parameters of a target for NotifyTarget.ParamEnc with
// the instance key (XChaCha20-Poly1305, notify.Seal).
func Seal(key []byte, p Params) ([]byte, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return notify.Seal(key, b)
}

// Open decrypts NotifyTarget.ParamEnc. It fails when the envelope was made
// with another key (a replaced secrets file) or was altered.
func Open(key, enc []byte) (Params, error) {
	b, err := notify.Open(key, enc)
	if err != nil {
		return Params{}, err
	}
	var p Params
	if err := json.Unmarshal(b, &p); err != nil {
		return Params{}, err
	}
	return p, nil
}

// Mask returns a display form of the parameter that never contains the
// secret part: the scheme and host of a URL with the last four characters,
// the domain of an e-mail address, the last four characters of a token.
func Mask(service domain.NotifyService, p Params) string {
	tail := func(s string) string {
		r := []rune(s)
		if len(r) <= 4 {
			return "…"
		}
		return "…" + string(r[len(r)-4:])
	}
	switch service {
	case domain.ServiceSlack, domain.ServiceWebhook:
		u, err := url.Parse(p.Param)
		if err != nil || u.Host == "" {
			return tail(p.Param)
		}
		return u.Scheme + "://" + u.Host + "/" + tail(strings.TrimPrefix(u.RequestURI(), "/"))
	case domain.ServiceEmail:
		local, host, ok := strings.Cut(p.Param, "@")
		if !ok {
			return tail(p.Param)
		}
		first, _ := utf8.DecodeRuneInString(local)
		return string(first) + "…@" + host
	}
	return tail(p.Param)
}
