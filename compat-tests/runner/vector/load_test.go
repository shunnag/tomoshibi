// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package vector

import (
	"path/filepath"
	"runtime"
	"testing"
)

func vectorsDir(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "vectors")
}

// TestLoadSeedVectors parses every vector file and builds every request, so
// that a malformed vector fails here rather than at run time.
func TestLoadSeedVectors(t *testing.T) {
	vs, err := LoadDir(vectorsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) < 25 {
		t.Fatalf("only %d vectors", len(vs))
	}
	for _, v := range vs {
		for i := range v.Steps {
			r := &v.Steps[i].Request
			b, err := r.Build()
			if err != nil {
				t.Errorf("%s step %d: %v", v.ID, i+1, err)
				continue
			}
			if _, err := r.Segments(b); err != nil {
				t.Errorf("%s step %d: %v", v.ID, i+1, err)
			}
		}
	}
}

func TestBuildContentLength(t *testing.T) {
	r := Request{Line: "POST /x HTTP/1.1", Headers: []string{"Content-Length: {len}"}, Body: "abc\r\n"}
	b, err := r.Build()
	if err != nil {
		t.Fatal(err)
	}
	want := "POST /x HTTP/1.1\r\nContent-Length: 5\r\n\r\nabc\r\n"
	if string(b.Bytes()) != want {
		t.Fatalf("got %q want %q", b.Bytes(), want)
	}
	r.EOL = "lf"
	b, _ = r.Build()
	if string(b.Head) != "POST /x HTTP/1.1\nContent-Length: 5\n\n" {
		t.Fatalf("lf head %q", b.Head)
	}
}

func TestBodyGenPad(t *testing.T) {
	g := BodyGen{Prefix: "[", Item: "{i}", Separator: ",", Suffix: "]", Count: 3, PadTo: 10}
	b, err := g.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "[0,1,2   ]" {
		t.Fatalf("got %q", b)
	}
}

func TestParseInterim(t *testing.T) {
	r, err := Parse([]byte("HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nOK"))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Interim) != 1 || r.Status != 200 || string(r.Body) != "OK" {
		t.Fatalf("parsed %+v", r)
	}
}
