// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package limit holds the small limiters of the request paths: a weighted
// semaphore whose capacity follows a runtime setting (Budget), per-key
// token buckets (Buckets) and a per-key log line sampler (Sampler). Each
// keeps a bounded amount of state whatever the traffic.
//
// Dependency direction: standard library only; any package may import it.
package limit
