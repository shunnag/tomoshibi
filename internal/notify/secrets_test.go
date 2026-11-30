// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notify

import (
	"bytes"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"
)

func TestTargetEncryption(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	for _, params := range [][]byte{nil, []byte(`{"param":"a synthetic secret"}`)} {
		sealed, err := Seal(key, params)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Seal(key, params)
		if err != nil || bytes.Equal(sealed, again) || len(sealed) != len(params)+chacha20poly1305.NonceSizeX+chacha20poly1305.Overhead {
			t.Fatal("invalid envelope", err)
		}
		got, err := Open(key, sealed)
		if err != nil || !bytes.Equal(got, params) {
			t.Fatal("round trip", err)
		}
		if len(params) > 0 && bytes.Contains(sealed, params) {
			t.Fatal("plaintext in envelope")
		}
		for _, pos := range []int{0, len(sealed) - 1} {
			bad := bytes.Clone(sealed)
			bad[pos] ^= 1
			if got, err := Open(key, bad); err == nil || got != nil {
				t.Fatal("accepted modified envelope")
			}
		}
		if _, err = Open(key, sealed[:len(sealed)-1]); err == nil {
			t.Fatal("accepted truncation")
		}
		if _, err = Open(bytes.Repeat([]byte{8}, 32), sealed); err == nil {
			t.Fatal("accepted wrong key")
		}
	}
	for _, n := range []int{0, 16, 31, 33} {
		if _, err := Seal(make([]byte, n), nil); err == nil {
			t.Error("accepted key length", n)
		}
		if _, err := Open(make([]byte, n), nil); err == nil {
			t.Error("opened with key length", n)
		}
	}
}
