// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package notify defines notification events, encrypted target parameters,
// outbound URL checks and outbox scheduling (DESIGN 13). The target
// subpackage builds HTTP requests and email messages. HTTP delivery takes
// a caller-supplied transport responsible for DNS resolution and pinning.
package notify
