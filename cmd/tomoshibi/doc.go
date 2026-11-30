// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command tomoshibi is the single Tomoshibi binary: a self-hosted server
// compatible with the device API of the former Ambient service.
//
//	tomoshibi [serve] [--listen ADDR] [--data DIR]   run the server (default)
//	tomoshibi version                                 print the version
//	tomoshibi config defaults                         print every setting with its default
//
// The command is thin: it parses flags and wires internal/app. Further
// subcommands of DESIGN 4.3 arrive with their milestones.
package main
