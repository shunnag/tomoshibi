// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command tomoshibi is the single Tomoshibi binary: a self-hosted server
// compatible with the device API of the former Ambient service.
//
//	tomoshibi [serve] [--listen ADDR]... [--data DIR] [--read-timeout-s N] [--max-connections N]
//	                                                  run the server (default)
//	tomoshibi version                                 print the version
//	tomoshibi config defaults                         print every setting with its default
//
// serve binds every --listen address (the flag may repeat); without one it
// binds :80 and falls back to :8080 with a loud warning when that fails.
// SIGINT or SIGTERM starts a graceful shutdown (10 s); a second signal ends
// the process at once.
//
// The command is thin: it parses flags and wires internal/app. Further
// subcommands of DESIGN 4.3 arrive with their milestones.
package main
