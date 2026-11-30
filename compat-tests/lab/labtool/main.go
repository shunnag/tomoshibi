// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Command labtool is the Go side of the client lab (compat-tests/lab,
// DESIGN 19.1 layer 3):
//
//	labtool seed -data DIR [-host H -ip A]   create the lab fixtures in a data directory; print them as an env file
//	labtool wait -url URL [-timeout D]       wait until URL answers 200 (run on the lab network)
//	labtool checkbin -arch ARCH FILE         check that FILE is a Linux ELF executable for ARCH (amd64, arm64)
//	labtool report [-allow-501] [-expect LIST] FILE...   print the PASS/FAIL table of the client result logs
//
// seed and wait run inside containers on the lab network; checkbin and
// report run on the host (compat-tests/lab/run.sh).
package main

import (
	"context"
	"debug/elf"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: labtool seed|wait|checkbin|report ...")
		return 2
	}
	switch args[0] {
	case "seed":
		return cmdSeed(args[1:], stdout, stderr)
	case "wait":
		return cmdWait(args[1:], stderr)
	case "checkbin":
		return cmdCheckBin(args[1:], stderr)
	case "report":
		return cmdReport(args[1:], stdout, stderr)
	}
	fmt.Fprintf(stderr, "labtool: unknown command %q\n", args[0])
	return 2
}

func cmdWait(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("wait", flag.ContinueOnError)
	fs.SetOutput(stderr)
	url := fs.String("url", "", "URL that must answer 200")
	timeout := fs.Duration("timeout", 30*time.Second, "give up after this long")
	if err := fs.Parse(args); err != nil || *url == "" {
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Second}
	var last string
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, *url, nil)
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return 0
			}
			last = resp.Status
		} else {
			last = err.Error()
		}
		select {
		case <-ctx.Done():
			fmt.Fprintf(stderr, "labtool wait: %s did not answer 200 within %s (last: %s)\n", *url, *timeout, last)
			return 1
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func cmdCheckBin(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("checkbin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	arch := fs.String("arch", "", "expected architecture: amd64 or arm64")
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 {
		return 2
	}
	if err := checkBinary(fs.Arg(0), *arch); err != nil {
		fmt.Fprintf(stderr, "labtool checkbin: %v\n", err)
		return 1
	}
	return 0
}

// checkBinary reports whether path is a Linux-loadable ELF executable for
// the Docker architecture arch.
func checkBinary(path, arch string) error {
	want := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[arch]
	if want == 0 {
		return fmt.Errorf("unsupported architecture %q (want amd64 or arm64)", arch)
	}
	f, err := elf.Open(path)
	if err != nil {
		return fmt.Errorf("%s is not an ELF binary (SERVER_BIN must be built with GOOS=linux GOARCH=%s): %v", path, arch, err)
	}
	defer func() { _ = f.Close() }()
	if f.Machine != want {
		return fmt.Errorf("%s is built for %s, the Docker daemon runs %s (GOARCH=%s)", path, f.Machine, want, arch)
	}
	if f.Type != elf.ET_EXEC && f.Type != elf.ET_DYN {
		return fmt.Errorf("%s is not an executable (%s)", path, f.Type)
	}
	return nil
}
