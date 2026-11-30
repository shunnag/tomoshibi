// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"context"
	"crypto/tls"
)

// TLSFromContext returns the TLS state of the connection that carries the
// request, or nil for a plain connection. On a TLS listener the wire layer
// sits on the plaintext side of the TLS connection (the head repair must
// see the request), so net/http does not recognise the connection as TLS
// and leaves Request.TLS nil; handlers that need it ask here.
func TLSFromContext(ctx context.Context) *tls.ConnectionState {
	c, ok := ctx.Value(ctxKey{}).(*Conn)
	if !ok {
		return nil
	}
	cs, ok := c.Conn.(interface{ ConnectionState() tls.ConnectionState })
	if !ok {
		return nil
	}
	st := cs.ConnectionState()
	return &st
}
