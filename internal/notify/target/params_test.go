// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package target

import (
	"bytes"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/internal/domain"
)

func TestSealOpenMask(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	p := Params{Param: "https://hooks.example.invalid/services/T000/B000/secretpart", Secret: "s"}
	enc, err := Seal(key, p)
	if err != nil || bytes.Contains(enc, []byte("secretpart")) {
		t.Fatalf("seal: %v %q", err, enc)
	}
	got, err := Open(key, enc)
	if err != nil || got != p {
		t.Fatalf("open: %+v %v", got, err)
	}
	if _, err := Open(bytes.Repeat([]byte{8}, 32), enc); err == nil {
		t.Fatal("opened with another key")
	}
	for _, tc := range []struct {
		s    domain.NotifyService
		p    string
		want string
	}{
		{domain.ServiceSlack, p.Param, "https://hooks.example.invalid/…part"},
		{domain.ServiceWebhook, "http://10.0.0.5:8080/h?token=abcdef", "http://10.0.0.5:8080/…cdef"},
		{domain.ServiceEmail, "alerts@example.invalid", "a…@example.invalid"},
		{domain.ServiceLine, "tokenvalue1234", "…1234"},
		{domain.ServiceLine, "abc", "…"},
	} {
		m := Mask(tc.s, Params{Param: tc.p})
		if m != tc.want {
			t.Errorf("Mask(%s, %q) = %q, want %q", tc.s, tc.p, m, tc.want)
		}
		if len(tc.p) > 8 && strings.Contains(m, tc.p[len(tc.p)-8:]) && tc.s != domain.ServiceEmail {
			t.Errorf("mask %q shows too much of %q", m, tc.p)
		}
	}
}
