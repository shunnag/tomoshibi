// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notify

import (
	"crypto/rand"
	"errors"

	"golang.org/x/crypto/chacha20poly1305"
)

// Seal encrypts target parameters for NotifyTarget.ParamEnc. The envelope is
// a fresh 24-byte nonce followed by the authenticated ciphertext.
func Seal(key, params []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, params, nil), nil
}

// Open authenticates the complete envelope before returning the parameters.
func Open(key, envelope []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	n := aead.NonceSize()
	if len(envelope) < n+aead.Overhead() {
		return nil, errors.New("truncated target parameters")
	}
	return aead.Open(nil, envelope[:n], envelope[n:], nil)
}
