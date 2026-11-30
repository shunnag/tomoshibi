// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command tomoshibi-healthcheck is the HEALTHCHECK probe of the container
// image (deploy/docker/Dockerfile). The distroless runtime image has neither
// a shell nor curl, so this small program asks the server's /healthz endpoint
// and exits 0 when it answers 200 with the body "ok", and 1 otherwise (Docker
// reserves exit status 2).
//
// It stands in for the "tomoshibi healthcheck" subcommand of DESIGN 4.3. Once
// the server has that subcommand, the Dockerfile should call it and this
// directory can be removed.
//
// Usage:
//
//	tomoshibi-healthcheck [URL]    (default http://127.0.0.1:8080/healthz)
//
// Owner: deployment (deploy/). Allowed imports: the standard library only;
// no package of this module.
package main
