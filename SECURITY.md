<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Security policy / セキュリティポリシー

## Reporting a vulnerability

Please report security problems privately through GitHub's private vulnerability reporting:

1. Open this repository on GitHub and select the **Security** tab.
2. Select **Report a vulnerability**, fill in the form and submit it.

Do not report vulnerabilities in public issues, discussions or pull requests. There is no e-mail address for
security reports; the report form is the only channel. Include, as far as you can:

- the affected version (`tomoshibi version`) or commit, and how Tomoshibi is installed (release archive, container
  image, built from source) on which operating system;
- the relevant configuration (listeners and TLS mode, reverse proxy, settings you changed);
- steps to reproduce, and what an attacker gains.

We aim to acknowledge a report within seven days and will keep you informed in the report until it is resolved.
Japanese or English is fine.

脆弱性は、GitHub の非公開の報告（リポジトリの **Security** タブ →「**Report a vulnerability**」）で知らせてください。
公開の Issue やプルリクエストには書かないでください。報告用のメールアドレスはありません。日本語でも英語でも構いません。

## Supported versions

Tomoshibi is in early development (0.x). Security fixes go to the `main` branch and into the next release; older
releases do not get backports.

| Version | Supported |
|---|---|
| latest 0.x release (currently 0.1.x) | yes |
| `main` branch | yes |
| older releases, other branches, modified builds | no |

## Scope

In scope: the code and the release artifacts of this repository.

- the server and command-line tool (`cmd/`, `internal/`), the embedded web UI (`web/`), the native API `/api/t1` and
  the device API `/api/v2`;
- the release archives, the container image and the files in `deploy/` (Dockerfile, Compose files, systemd unit);
- the documented set-ups in `docs/`.

Examples: getting past the login or the session checks, a member or viewer reaching what only an administrator or the
owner may see or change, reading another user's channels, boards or keys, cross-site scripting or request forgery in
the web UI, a notification target that reaches an address the settings forbid, path traversal or overwrites through
backup, restore or import, secrets (keys, `secrets.key`, password hashes) in logs or API answers, and a request that
exhausts the server despite the documented limits.

Out of scope:

- the properties below that devices of the original ecosystem depend on, unless the report shows a way to make them
  safer without breaking existing devices;
- the discontinued original service, third-party services (Slack, LINE, mail servers, map tiles), reverse proxies,
  operating systems and the client libraries of the original ecosystem;
- set-ups that ignore the documented guidance (for example a data directory or backups readable by other users);
- findings of automated scanners without a demonstrated impact, social engineering, physical access.

## Known properties of the device API (by design)

- The device API `/api/v2` must stay compatible with deployed firmware: devices send keys in clear text over plain
  HTTP, and `Access-Control-Allow-Origin: *` is sent on that API by design. Run devices on a trusted network; serve
  the web UI over HTTPS where possible ([docs/spec/SPEC.md](docs/spec/SPEC.md) section 7, S-08, S-09).
- Channel keys and user keys are stored readable because the UI must show them to their owners; treat the data
  directory and backups like a password file.
