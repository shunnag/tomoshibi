// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package importer

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// A channel manifest lists channels to import (DESIGN 14.1) as a CSV file
// with a header row or as a JSON array of objects, UTF-8 with an optional
// BOM. Members and columns:
//
//	ch        existing channel id (required)
//	owner     e-mail address of an existing user (required)
//	writeKey  existing write key (required)
//	readKey   existing read key ("" = generate)
//	name      channel name
//	d1..d8    field names
//	devkeys   device keys: a JSON array, or in CSV one cell separated by ";"
//
// CSV header names are matched case-insensitively; an unknown column or
// member is an error, so that a typo never drops data silently.

// MaxManifestBytes bounds a manifest file.
const MaxManifestBytes = 64 << 20

var manifestColumns = func() map[string]string {
	m := map[string]string{}
	for _, c := range []string{"ch", "owner", "writeKey", "readKey", "name", "d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8", "devkeys"} {
		m[strings.ToLower(c)] = c
	}
	return m
}()

// manifestEntry is one element of a JSON manifest.
type manifestEntry struct {
	Ch       json.Number `json:"ch"`
	Owner    string      `json:"owner"`
	WriteKey string      `json:"writeKey"`
	ReadKey  string      `json:"readKey"`
	Name     string      `json:"name"`
	D1       string      `json:"d1"`
	D2       string      `json:"d2"`
	D3       string      `json:"d3"`
	D4       string      `json:"d4"`
	D5       string      `json:"d5"`
	D6       string      `json:"d6"`
	D7       string      `json:"d7"`
	D8       string      `json:"d8"`
	DevKeys  []string    `json:"devkeys"`
}

// ReadManifest parses a manifest. It returns every problem it finds; the
// entries with problems are marked Bad. No entries are returned when the
// file as a whole cannot be read.
func ReadManifest(r io.Reader) ([]ChannelSpec, []error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxManifestBytes+1))
	if err != nil {
		return nil, []error{err}
	}
	if len(b) > MaxManifestBytes {
		return nil, []error{NewProblem("ファイルが大きすぎます（%d MiB まで）。", "the manifest is too large (at most %d MiB)", MaxManifestBytes>>20)}
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	var specs []ChannelSpec
	var errs []error
	switch t := bytes.TrimLeft(b, " \t\r\n"); {
	case len(t) == 0:
		return nil, []error{NewProblem("ファイルが空です。", "the manifest is empty")}
	case t[0] == '[':
		specs, errs = readManifestJSON(t)
	case t[0] == '{':
		return nil, []error{NewProblem("JSON のファイルは、オブジェクトの配列 [ {...}, {...} ] にしてください。", "a JSON manifest is an array of objects: [ {...}, {...} ]")}
	default:
		specs, errs = readManifestCSV(b)
	}
	if len(errs) == 0 && len(specs) == 0 {
		errs = append(errs, NewProblem("取り込むチャネルがありません。", "the manifest lists no channels"))
	}
	return specs, errs
}

func readManifestJSON(b []byte) ([]ChannelSpec, []error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var entries []manifestEntry
	if err := dec.Decode(&entries); err != nil {
		return nil, []error{NewProblem("JSON を読めません: %v", "cannot read the JSON manifest: %v", err)}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, []error{NewProblem("JSON の配列のあとに余分な内容があります。", "unexpected data after the JSON array")}
	}
	var specs []ChannelSpec
	var errs []error
	for i, e := range entries {
		at := NewProblem("%d 番目の項目", "entry %d", i+1)
		s := ChannelSpec{At: at, Owner: strings.TrimSpace(e.Owner), WriteKey: strings.TrimSpace(e.WriteKey),
			ReadKey: strings.TrimSpace(e.ReadKey), Name: e.Name,
			Fields: [8]string{e.D1, e.D2, e.D3, e.D4, e.D5, e.D6, e.D7, e.D8}}
		for _, k := range e.DevKeys {
			s.DevKeys = append(s.DevKeys, strings.TrimSpace(k))
		}
		bad := append(s.setID(e.Ch.String()), s.requireImport()...)
		s.Bad = len(bad) > 0
		errs = append(errs, bad...)
		specs = append(specs, s)
	}
	return specs, errs
}

func readManifestCSV(b []byte) ([]ChannelSpec, []error) {
	cr := csv.NewReader(bytes.NewReader(b))
	header, err := cr.Read()
	if err != nil {
		return nil, []error{NewProblem("CSV の見出しの行を読めません: %v", "cannot read the CSV header row: %v", err)}
	}
	cols := map[string]int{}
	var errs []error
	for i, h := range header {
		name, ok := manifestColumns[strings.ToLower(strings.TrimSpace(h))]
		switch {
		case !ok:
			errs = append(errs, NewProblem("見出し %q は使えません。使える見出し: ch, owner, writeKey, readKey, name, d1..d8, devkeys",
				"unknown column %q; the columns are ch, owner, writeKey, readKey, name, d1..d8, devkeys", h))
		case cols[name] != 0:
			errs = append(errs, NewProblem("見出し %q が 2 回出てきます。", "column %q appears twice", h))
		default:
			cols[name] = i + 1 // 0 = absent
		}
	}
	for _, need := range []string{"ch", "owner", "writeKey"} {
		if cols[need] == 0 {
			errs = append(errs, NewProblem("見出しに %s の列が必要です。", "the header needs a %s column", need))
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	var specs []ChannelSpec
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, append(errs, NewProblem("CSV を読めません: %v", "cannot read the CSV: %v", err))
		}
		line, _ := cr.FieldPos(0)
		get := func(name string) string {
			if i := cols[name]; i > 0 {
				return strings.TrimSpace(rec[i-1])
			}
			return ""
		}
		s := ChannelSpec{At: NewProblem("%d 行目", "line %d", line), Owner: get("owner"), WriteKey: get("writeKey"),
			ReadKey: get("readKey"), Name: get("name")}
		for i := range s.Fields {
			s.Fields[i] = get(fmt.Sprintf("d%d", i+1))
		}
		for _, k := range strings.Split(get("devkeys"), ";") {
			if k = strings.TrimSpace(k); k != "" {
				s.DevKeys = append(s.DevKeys, k)
			}
		}
		bad := append(s.setID(get("ch")), s.requireImport()...)
		s.Bad = len(bad) > 0
		errs = append(errs, bad...)
		specs = append(specs, s)
	}
	return specs, errs
}

// setID parses the ch member.
func (s *ChannelSpec) setID(v string) []error {
	v = strings.TrimSpace(v)
	if v == "" {
		return []error{s.locate(NewProblem("チャネル番号（ch）がありません。", "ch (the channel id) is missing"))}
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 || id > MaxChannelID {
		return []error{s.locate(NewProblem("チャネル番号 %q は使えません（1 から %d までの整数）。", "channel id %q is not an integer from 1 to %d", v, int64(MaxChannelID)))}
	}
	s.ID = id
	return nil
}

// requireImport checks the members an import needs besides ch (setID) and
// owner (checked when planning).
func (s *ChannelSpec) requireImport() []error {
	if s.WriteKey == "" {
		return []error{s.locate(NewProblem("ライトキー（writeKey）がありません。", "writeKey is missing"))}
	}
	return nil
}
