// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const defaultURL = "http://127.0.0.1:8080/healthz"

// listenEnv is the server's plain-HTTP listen address list (http.listen),
// which the image sets to :8080 and a deployment may change; without a URL
// argument the probe asks the port of its first address. Flags given to
// the server (--listen) are not visible here: pass the URL then.
const listenEnv = "TOMOSHIBI_HTTP_LISTEN"

// listenURL returns the /healthz URL for the first address of a listen
// list ("[host]:port", comma-separated; the port a number or a service
// name): on 127.0.0.1 when the host is empty or unspecified (the server
// then listens on every interface), on the named host otherwise.
func listenURL(list string) (string, error) {
	first := strings.TrimSpace(strings.Split(list, ",")[0])
	host, port, err := net.SplitHostPort(first)
	if err != nil {
		return "", fmt.Errorf("%s=%q: want host:port, e.g. :8080", listenEnv, list)
	}
	n, err := net.LookupPort("tcp", port)
	if err != nil || n < 1 {
		return "", fmt.Errorf("%s=%q: no usable port", listenEnv, list)
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(n)) + "/healthz", nil
}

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
	} else if list := strings.TrimSpace(os.Getenv(listenEnv)); list != "" {
		u, err := listenURL(list)
		if err != nil {
			fmt.Fprintln(stderr, "healthcheck:", err)
			return 1
		}
		url = u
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
