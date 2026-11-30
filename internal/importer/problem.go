// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package importer

import "fmt"

// Problem is a mistake in the input or the data, worded in Japanese and
// English (the command line prints both; the web UI shows the one of the
// user's language). Both texts take the same arguments in the same order.
type Problem struct{ Ja, En string }

func (p *Problem) Error() string { return p.En }

// NewProblem formats a problem in both languages.
func NewProblem(ja, en string, args ...any) *Problem {
	return &Problem{Ja: fmt.Sprintf(ja, args...), En: fmt.Sprintf(en, args...)}
}

// Text returns the wording for locale ("ja" or "en").
func (p *Problem) Text(locale string) string {
	if locale == "en" {
		return p.En
	}
	return p.Ja
}

// Locate prefixes p with a position (a manifest line or entry); at nil
// returns p unchanged.
func Locate(at, p *Problem) *Problem {
	if at == nil {
		return p
	}
	return &Problem{Ja: at.Ja + ": " + p.Ja, En: at.En + ": " + p.En}
}
