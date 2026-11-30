// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const defaultURL = "http://127.0.0.1:8080/healthz"

func main() {
	os.Exit(run(os.Args[1:], newClient(), os.Stderr))
}

// newClient returns a client that never uses a proxy from the environment,
// never follows redirects and gives up well within the HEALTHCHECK timeout.
func newClient() *http.Client {
	return &http.Client{
		Timeout:   4 * time.Second,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func run(args []string, c *http.Client, stderr io.Writer) int {
	if len(args) > 1 {
		fmt.Fprintln(stderr, "usage: tomoshibi-healthcheck [URL]")
		return 1
	}
	url := defaultURL
	if len(args) == 1 {
		url = args[0]
	}
	resp, err := c.Get(url)
	if err != nil {
		fmt.Fprintln(stderr, "healthcheck:", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil {
		fmt.Fprintln(stderr, "healthcheck:", err)
		return 1
	}
	text := strings.TrimSpace(string(body))
	if resp.StatusCode != http.StatusOK || text != "ok" {
		fmt.Fprintf(stderr, "healthcheck: %s answered %d %q\n", url, resp.StatusCode, text)
		return 1
	}
	return 0
}
