// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package config

import (
	"fmt"
	"strconv"
	"strings"
)

// SourceKind says where the value of a setting came from.
type SourceKind string

// Source kinds, from the lowest precedence to the highest (database values
// of runtime settings sit between the default and a pin).
const (
	SourceDefault  SourceKind = "default"
	SourceDatabase SourceKind = "database" // runtime setting stored from the admin UI
	SourceFile     SourceKind = "file"     // tomoshibi.toml (--config or <data>/tomoshibi.toml)
	SourceEnv      SourceKind = "env"      // environment variable TOMOSHIBI_<KEY>
	SourceFlag     SourceKind = "flag"     // command-line flag
)

// Source is where one setting's value came from.
type Source struct {
	Kind SourceKind
	// Name is the file path, the environment variable or the flag (with
	// its dashes); empty for the default and the database.
	Name string
	// Line is the line of the key in the file (1-based); 0 = unknown.
	Line int
}

// String describes the source in English, e.g. "environment variable
// TOMOSHIBI_HTTP_LISTEN" or "/data/tomoshibi.toml line 3".
func (s Source) String() string {
	switch s.Kind {
	case SourceFile:
		if s.Line > 0 {
			return s.Name + " line " + strconv.Itoa(s.Line)
		}
		return s.Name
	case SourceEnv:
		return "environment variable " + s.Name
	case SourceFlag:
		return "flag " + s.Name
	case "":
		return string(SourceDefault)
	}
	return string(s.Kind)
}

// Japanese describes the source in Japanese.
func (s Source) Japanese() string {
	switch s.Kind {
	case SourceFile:
		if s.Line > 0 {
			return fmt.Sprintf("%s の %d 行目", s.Name, s.Line)
		}
		return s.Name
	case SourceEnv:
		return "環境変数 " + s.Name
	case SourceFlag:
		return "フラグ " + s.Name
	case SourceDatabase:
		return "データベース"
	}
	return "既定値"
}

// Issue is one problem of the configuration, an error or a warning, in
// English and Japanese. It never carries the value of a secret setting.
type Issue struct {
	Key    string // setting key; "" for the file as a whole
	Source Source
	// Value is the value as it was given, quoted in the message; "" when
	// it is not shown.
	Value string
	En    string // what is wrong, in English
	Ja    string // the same in Japanese
}

// String is the English message.
func (i Issue) String() string {
	var b strings.Builder
	if i.Key != "" {
		b.WriteString(i.Key)
		if i.Value != "" {
			b.WriteString(" = " + strconv.Quote(i.Value))
		}
		b.WriteString(" (" + i.Source.String() + ")")
	} else {
		b.WriteString(i.Source.String())
	}
	b.WriteString(": " + i.En)
	return b.String()
}

// Japanese is the Japanese message.
func (i Issue) Japanese() string {
	var b strings.Builder
	if i.Key != "" {
		b.WriteString(i.Key)
		if i.Value != "" {
			b.WriteString(" = " + strconv.Quote(i.Value))
		}
		b.WriteString("（" + i.Source.Japanese() + "）")
	} else {
		b.WriteString(i.Source.Japanese())
	}
	b.WriteString(": " + i.Ja)
	return b.String()
}

// Errors are the errors found while loading the configuration.
type Errors []Issue

// Error lists every problem, each in Japanese and in English.
func (e Errors) Error() string {
	lines := make([]string, 0, 2*len(e))
	for _, i := range e {
		lines = append(lines, "設定の誤り: "+i.Japanese(), "configuration error: "+i.String())
	}
	return strings.Join(lines, "\n")
}
