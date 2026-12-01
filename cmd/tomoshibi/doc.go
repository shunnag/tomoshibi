// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command tomoshibi is the single Tomoshibi binary: a self-hosted server
// compatible with the device API of the former Ambient service.
//
//	tomoshibi [serve] [--config FILE] [--listen ADDR]... [--data DIR] [--read-timeout-s N] ...
//	                                                  run the server (default)
//	tomoshibi version                                 print the version
//	tomoshibi config defaults                         print every setting with its default
//	tomoshibi config show [--config FILE] [flags]     print the effective settings and their sources
//	tomoshibi user create|password ...                offline commands, see below
//	tomoshibi channel create|import|list ...
//	tomoshibi device-key add ...
//	tomoshibi export csv ...
//
// Settings come from flags, environment variables TOMOSHIBI_<KEY>, the
// file tomoshibi.toml (--config, or else <data>/tomoshibi.toml) and the
// defaults, in this order (internal/config, docs/dev/settings.md).
//
// serve binds every address of http.listen (--listen may repeat); without
// one it binds :80 and falls back to :8080 with a loud warning when that
// fails.
// SIGINT or SIGTERM starts a graceful shutdown (10 s); a second signal ends
// the process at once.
//
// The offline commands (SPEC amendment A6, DESIGN 4.3) open the data
// directory through the store. The running server holds the directory lock,
// so they work only while it is stopped and say so in Japanese and English
// when it is not; on a running instance the web setup and the admin import
// pages are the documented path. user create makes an account (argon2id
// password from standard input, optional imported user key); user password
// sets a new password and ends the user's sessions and reset links (the
// administrator's way back in); channel create makes a channel with a
// native id or imports one with its id and keys; channel import does the
// same for a CSV or JSON manifest, all or nothing; channel list prints
// channels with their keys; device-key add appends a device key; export
// csv streams the CSV of SPEC 4.8.
//
// The command is thin: it parses flags and wires internal/app and the
// store. The key rules, the password hashing and the CSV writer move to
// internal/core, internal/auth and internal/importer when M2 implements
// those packages. Further subcommands of DESIGN 4.3 arrive with their
// milestones.
package main
