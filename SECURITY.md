<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Security policy

## Reporting a vulnerability

Please report security problems privately through GitHub's "Report a vulnerability" (private
vulnerability reporting) on this repository, not in public issues. Include the affected version or
commit, the configuration, and steps to reproduce. We aim to acknowledge reports within seven days.

Japanese or English is fine. 日本語でのご報告も歓迎します。

## Supported versions

Tomoshibi is in early development (0.x). Security fixes go to the latest release and the `main` branch.

## Scope notes

- The device API `/api/v2` must stay compatible with deployed firmware: devices send keys in clear text
  over plain HTTP, and `Access-Control-Allow-Origin: *` is sent on that API by design. Run devices on a
  trusted network; serve the web UI over HTTPS where possible (SPEC section 7, S-08, S-09).
- Channel keys and user keys are stored readable because the UI must show them to their owners; treat
  the data directory and backups like a password file.
- Reports about these documented properties are welcome when they show a way to make them safer without
  breaking existing devices.
