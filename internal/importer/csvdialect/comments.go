// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package csvdialect

import (
	"bufio"
	"strings"
)

// exportLines gives encoding/csv one physical line at a time so that Parse
// can distinguish the start of a record from a quoted field's continuation.
// In legacy exports a quote inside a plain comment is literal text.
type exportLines struct {
	source        *bufio.Reader
	commentColumn int
	first         bool
	pending       string
	err           error
}

func (r *exportLines) Read(p []byte) (int, error) {
	if r.pending == "" && r.err == nil {
		r.pending, r.err = r.source.ReadString('\n')
		if r.first && r.pending != "\n" && r.pending != "\r\n" {
			r.first = false
			if r.commentColumn > 0 {
				r.pending = quoteLegacyComment(r.pending, r.commentColumn)
			}
		}
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	if len(r.pending) == 0 {
		return n, r.err
	}
	return n, nil
}

func quoteLegacyComment(line string, column int) string {
	if !strings.Contains(line, `"`) {
		return line
	}
	// All cells before cmnt are timestamps or numbers. Their valid spellings
	// contain no comma, even when quoted. Let encoding/csv decode those cells.
	tail := line
	for range column {
		var ok bool
		_, tail, ok = strings.Cut(tail, ",")
		if !ok {
			return line
		}
	}
	if strings.HasPrefix(tail, `"`) || !strings.Contains(tail, `"`) {
		return line
	}
	text := strings.TrimSuffix(strings.TrimSuffix(tail, "\n"), "\r")
	return line[:len(line)-len(tail)] + `"` + strings.ReplaceAll(text, `"`, `""`) + `"` + tail[len(text):]
}
