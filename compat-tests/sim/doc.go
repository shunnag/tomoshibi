// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package sim holds device parser simulators (DESIGN 19.1 layer 2): our own
// code, written from SPEC section 1 and Appendix C only, that reads
// responses the way constrained clients do (status search by literal, header
// skip to the blank line, one line up to LF, substring extraction of id and
// key into a 20-byte buffer, the fixed-pattern read parse). Every class-K
// response of the vectors is meant to be fed through them (Check); the
// vector runner calls Classify and Check after each exchange. Milestone M1.
//
// The simulators model the receive side of a socket whose peer has sent a
// complete response and closed the connection: a read-until-LF call that
// runs out of bytes before it sees the LF does not return at end-of-stream
// but only when its stream timeout expires (SPEC T7, C-17). The device calls
// read that line for non-200 replies too, so an error body without LF stalls
// them as well (SPEC amendment A1). That case is reported as Waited instead
// of being timed.
//
// Owner rules: the orchestrator or an Opus agent writes these from the SPEC;
// implementers of the server never edit them to make a test pass. Nothing
// here is derived from a client library's source. Dependency direction:
// standard library only (tests may import compat-tests/runner/vector).
package sim
