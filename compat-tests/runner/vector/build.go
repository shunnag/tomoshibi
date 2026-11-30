// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package vector

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// Built is the byte form of one request: Head is everything up to and
// including the blank line that ends the header block, Body the rest.
type Built struct {
	Head []byte
	Body []byte
}

// Bytes returns head and body concatenated.
func (b Built) Bytes() []byte {
	return append(append([]byte{}, b.Head...), b.Body...)
}

// Build assembles the exact request bytes of r.
func (r *Request) Build() (Built, error) {
	if r.Raw != "" {
		body := ""
		raw := r.Raw
		if i := strings.Index(raw, "\r\n\r\n"); i >= 0 {
			body = raw[i+4:]
		} else if i := strings.Index(raw, "\n\n"); i >= 0 {
			body = raw[i+2:]
		}
		raw = strings.ReplaceAll(raw, "{len}", strconv.Itoa(len(body)))
		return splitHead([]byte(raw)), nil
	}
	var body []byte
	switch {
	case r.BodyGen != nil:
		b, err := r.BodyGen.Generate()
		if err != nil {
			return Built{}, err
		}
		body = b
	default:
		body = []byte(r.Body)
	}
	eol := "\r\n"
	if r.EOL == "lf" {
		eol = "\n"
	}
	n := strconv.Itoa(len(body))
	var head bytes.Buffer
	head.WriteString(strings.ReplaceAll(r.Line, "{len}", n))
	head.WriteString(eol)
	for _, h := range r.Headers {
		head.WriteString(strings.ReplaceAll(h, "{len}", n))
		head.WriteString(eol)
	}
	head.WriteString(eol)
	return Built{Head: head.Bytes(), Body: body}, nil
}

func splitHead(raw []byte) Built {
	if i := bytes.Index(raw, []byte("\r\n\r\n")); i >= 0 {
		return Built{Head: raw[:i+4], Body: raw[i+4:]}
	}
	if i := bytes.Index(raw, []byte("\n\n")); i >= 0 {
		return Built{Head: raw[:i+2], Body: raw[i+2:]}
	}
	return Built{Head: raw}
}

// Generate produces the body described by g.
func (g *BodyGen) Generate() ([]byte, error) {
	if g.Count < 0 {
		return nil, fmt.Errorf("body_gen: negative count")
	}
	var b bytes.Buffer
	b.WriteString(g.Prefix)
	for i := 0; i < g.Count; i++ {
		if i > 0 {
			b.WriteString(g.Separator)
		}
		item := strings.ReplaceAll(g.Item, "{i}", strconv.Itoa(i))
		item = strings.ReplaceAll(item, "{n}", strconv.Itoa(i+1))
		item = strings.ReplaceAll(item, "{ts}", strconv.FormatInt(g.TsStart+int64(i)*g.TsStep, 10))
		b.WriteString(item)
	}
	if g.PadTo > 0 {
		pad := g.PadTo - b.Len() - len(g.Suffix)
		if pad < 0 {
			return nil, fmt.Errorf("body_gen: content (%d bytes) already exceeds pad_to %d", b.Len()+len(g.Suffix), g.PadTo)
		}
		b.Write(bytes.Repeat([]byte{' '}, pad))
	}
	b.WriteString(g.Suffix)
	return b.Bytes(), nil
}

// Segments splits the built request according to r.Writes. Each segment
// carries the pause to apply after writing it.
func (r *Request) Segments(b Built) ([]Segment, error) {
	all := b.Bytes()
	if len(r.Writes) == 0 {
		return []Segment{{Data: all}}, nil
	}
	var segs []Segment
	off := 0
	for i, w := range r.Writes {
		var n int
		switch w.Len {
		case "head":
			if off != 0 {
				return nil, fmt.Errorf("write %d: head must be the first write", i+1)
			}
			n = len(b.Head)
		case "rest":
			n = len(all) - off
		default:
			v, err := strconv.Atoi(w.Len)
			if err != nil {
				return nil, err
			}
			n = v
		}
		if off+n > len(all) {
			n = len(all) - off
		}
		segs = append(segs, Segment{Data: all[off : off+n], PauseAfterMs: w.PauseAfterMs})
		off += n
	}
	if off < len(all) {
		segs = append(segs, Segment{Data: all[off:]})
	}
	return segs, nil
}

// Segment is one write of a request.
type Segment struct {
	Data         []byte
	PauseAfterMs int64
}
