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
//	tomoshibi-healthcheck [URL]
//
// Without URL it asks the port of the first address in TOMOSHIBI_HTTP_LISTEN
// (the image sets :8080; on 127.0.0.1 unless the address names a host), and
// http://127.0.0.1:8080/healthz when the variable is unset. A listen address
// given to the server as a flag is not visible to the probe: pass the URL in
// the HEALTHCHECK of the Compose file then.
//
// Owner: deployment (deploy/). Allowed imports: the standard library only;
// no package of this module.
package main
