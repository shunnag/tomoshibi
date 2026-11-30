// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package sim holds device parser simulators (DESIGN 19.1 layer 2): our own
// code, written from SPEC section 1 and Appendix C only, that reads
// responses the way constrained clients do (status search by literal, header
// skip to the blank line, one line up to LF, substring extraction of id and
// key into a 20-byte buffer, the fixed-pattern read parse). Every class-K
// response of the vectors is fed through them. Milestone M1 (W8).
//
// Owner rules: the orchestrator or an Opus agent writes these from the SPEC;
// implementers of the server never edit them to make a test pass.
package sim
