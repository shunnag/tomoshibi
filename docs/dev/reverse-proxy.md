<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Running Tomoshibi behind a reverse proxy

Tomoshibi serves the device API (`/api/v2`) and the web UI itself; a reverse proxy is optional. Tomoshibi
can also serve HTTPS itself (`--tls-mode`, [settings.md](settings.md#https-tls)). Use a proxy when the
instance must answer HTTPS for clients that cannot be redirected any other way (group C and D senders of
[the protocol description](../spec/wire-protocol.md), section 7.2) and the built-in TLS listener does not
fit, or when several sites share one host. This page lists what the proxy must do, how Tomoshibi treats proxied connections, and the
settings involved.

## Recommended topology

```text
devices (plain HTTP) ──────────────► :80   Tomoshibi's own listener (direct)
browsers, HTTPS clients ──► proxy :443 ──► 127.0.0.1:8080  Tomoshibi (proxied, trusted)
```

- **Keep plain-HTTP devices on Tomoshibi's own listener.** The built-in listener repairs request heads
  that common proxies reject or answer wrongly: HTTP/1.1 without `Host` (T2), a raw space in the request
  target (T12a, direct listener only) and the HTTP/1.0 status line (T3). Behind a proxy these repairs do
  not happen (the proxy has already parsed and rewritten the request), so the proxy's own behaviour
  decides whether such a device works.
- **Put the proxy in front for HTTPS** (TLS termination). HTTPS clients send well-formed HTTP/1.1.

## What the proxy must do

| Requirement | Why | Rule |
|---|---|---|
| Talk **HTTP/1.1 to Tomoshibi** (upstream) | chunked request bodies and `Connection: close` replies are forwarded as sent | T15 |
| **Never redirect `/api/v2`** on port 80: no http-to-https redirect, no trailing-slash or slash-merging redirect for any path under `/api/v2` (also `//api/v2/...`) | devices do not follow redirects | T1 |
| **No compression** of `/api/v2` replies (`Content-Encoding`), whatever `Accept-Encoding` says; keep `Content-Length`, no chunked replies | hand-written device parsers | T4 |
| Pass `Connection: close` and `Access-Control-Allow-Origin: *` through; add no `Location`, `Set-Cookie`, HSTS or `Access-Control-Allow-Credentials` on `/api/v2` | T5, T9 and the clear-text device network | T5, T9, 7.3 |
| Request head and body timeouts of **at least 30 s** (60 s recommended); never drop slow bodies | slow and modem devices pause inside the body | T15 |
| A request body limit **above** `ingest.max_body_bytes` (2 MiB by default) | Tomoshibi then answers 413 itself, with the framing devices expect | I3 |
| Set **`X-Forwarded-For`**, appending the address the proxy saw | per-source limits and logs use the client address (below) | - |

## How Tomoshibi treats proxied connections

Name the proxy with `--trusted-proxy` (repeatable; an address or a CIDR prefix), for example
`--trusted-proxy 127.0.0.1` for a proxy on the same host or `--trusted-proxy 172.16.0.0/12` for a
container network. The configuration key is `http.trusted_proxies` (a list of strings); until the
bootstrap file `<data>/tomoshibi.toml` is read (planned), set it with the flag.

For connections whose peer is a trusted proxy:

- The first request head is **not treated as direct**: no raw-space repair (T12a is for the built-in
  listener only). The other repairs still apply to the first head of each connection; requests that a
  proxy forwards are normally well-formed already.
- The connection does **not count against the per-source limit** (`http.max_connections_per_ip`): all
  clients of the proxy share its address. It still counts against `http.max_connections`.
- The **client address** of each request, used by the failed-key throttle (`ingest.failed_key_throttle`)
  and in log lines, is the **right-most entry of `X-Forwarded-For` that is not itself a trusted proxy**.
  Entries further left are ignored, because the client can write them. Without the header the proxy's
  own address is used.

A peer that is not trusted is always the client: its `X-Forwarded-For` is ignored.

<!-- fix-auth: web throttles and public_url behind a proxy -->
The same client address keys the web throttles (logins, setup codes, sign-up and reset mail, kiosk
link exchanges) and is shown in the session list, so the clients of one proxy do not share a bucket.
Set `server.public_url` to the URL people open through the proxy: while it is unset the Origin check
trusts the Host header, the admin system page shows a warning, and the first-run setup is accepted only
at an IP address literal, `localhost` or the host of `server.public_url`.
<!-- end fix-auth -->

<!-- last-auth: client prefixes -->
The web throttles count an IPv6 client by its /64 (an IPv4 client by its full address), because one
subscriber can take a new address of its /64 for every request. Failed logins are also counted per
account: past about 100 failures that are not yet forgotten (a count is forgotten an hour after its
last failure), clients that have not started a session of the account before wait, while the networks
of the account's earlier logins and live sessions are never delayed. A proxy that forwards no
`X-Forwarded-For` makes all its clients one network for these limits.
<!-- end last-auth -->

Only the first request of a connection is repaired. `/api/v2` replies always close the connection, so a
proxy that keeps upstream connections open (keep-alive pools) reuses them only for web UI requests,
which need no repair.

## Examples

These snippets show the settings above. They are not yet covered by the automated proxy test matrix
(docs/ROADMAP.md, "Reverse-proxy test matrix"). Before relying on a plain-HTTP proxy port, replay the
transport vectors through it: `go run ./compat-tests/runner -addr <host:port> -transport-only`.

nginx (HTTPS in front, devices stay on Tomoshibi's port 80):

```nginx
server {
    listen 443 ssl;
    server_name tomoshibi.example.invalid;
    # ssl_certificate ... ;

    client_max_body_size 4m;          # above ingest.max_body_bytes
    client_header_timeout 60s;
    client_body_timeout 60s;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;       # HTTP/1.1 upstream
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 60s;
        gzip off;                     # never compress /api/v2
    }
}
```

Tomoshibi: `tomoshibi serve --listen :80 --listen 127.0.0.1:8080 --trusted-proxy 127.0.0.1`.

If the proxy also listens on port 80 and redirects to HTTPS, exempt `/api/v2` from the redirect and
forward it unchanged:

```nginx
server {
    listen 80;
    location ^~ /api/v2 { proxy_pass http://127.0.0.1:8080; proxy_http_version 1.1;
                          proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for; }
    location / { return 301 https://$host$request_uri; }
}
```

Caddy (sets `X-Forwarded-For` itself; talks HTTP/1.1 to the upstream by default):

```text
tomoshibi.example.invalid {
    reverse_proxy 127.0.0.1:8080
    # no "encode" directive for /api/v2
}
```

## Related settings

| Setting | Flag | Default | Meaning |
|---|---|---|---|
| `http.trusted_proxies` | `--trusted-proxy` | none | trusted reverse proxies (addresses or CIDR prefixes) |
| `http.max_connections` | `--max-connections` | 2048 | open connections at a time |
| `http.max_connections_per_ip` | `--max-connections-per-ip` | 64 | open connections per client address; trusted proxies exempt |
| `http.idle_timeout_s` | `--idle-timeout-s` | 30 | keep-alive idle timeout (web UI) |
| `http.read_timeout_s` | `--read-timeout-s` | 60 | request head and body (minimum 30) |
| `http.write_timeout_s` | `--write-timeout-s` | 60 | each reply (minimum 10) |

All settings: [settings.md](settings.md).
