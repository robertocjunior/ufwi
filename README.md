# ufwi

[![CI](https://github.com/robertocjunior/ufwi/actions/workflows/ci.yml/badge.svg)](https://github.com/robertocjunior/ufwi/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/robertocjunior/ufwi?color=3582BD)](https://github.com/robertocjunior/ufwi/releases/latest)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-3582BD)](LICENSE)

A clickable terminal interface for [UFW](https://launchpad.net/ufw) (Uncomplicated Firewall),
made for servers reached over SSH. Single static binary, no runtime dependencies, full mouse
support, English and Portuguese (Brazil).

```
 ufwi  ● Active  In: deny · Out: allow · Routed: disabled · Log: on (low)
 + New rule n   Disable e   Reload r   Settings F2   Help F1   Quit q
 #    To                     Action     From                    Comment
 1    22/tcp                 ALLOW IN   Anywhere                ssh
 2    80,443/tcp             ALLOW IN   203.0.113.0/24          office
 3    22/tcp (v6)            ALLOW IN   Anywhere (v6)           ssh
 ⚠ Docker publishes 1 port outside UFW's control (p for details)
 ↑↓ Select · Enter Details · Del Remove · n New · F1 Help                     3 rules
```

## Installation

Linux x86_64 or arm64. ufw needs root, so install the binary where root finds it:

```sh
curl -fsSL https://raw.githubusercontent.com/robertocjunior/ufwi/main/install.sh | sudo UFWI_INSTALL_DIR=/usr/local/bin sh
```

The installer downloads the latest release, verifies its SHA-256 checksum and installs the binary
(default `~/.local/bin`). It never calls `sudo` itself and does not modify shell profiles.

| Variable | Default | Description |
|---|---|---|
| `UFWI_VERSION` | latest | Release tag to install, e.g. `v0.1.0` |
| `UFWI_INSTALL_DIR` | `~/.local/bin` | Installation directory |

Alternatives:

- Go 1.26+: `go install github.com/robertocjunior/ufwi@latest`
- Manual: download `ufwi_linux_<arch>.tar.gz` from [Releases](https://github.com/robertocjunior/ufwi/releases).

To update, run `sudo ufwi --update` or run the installer again. To uninstall, remove the binary and,
optionally, `~/.config/ufwi`.

## Usage

```sh
sudo ufwi        # open the firewall screen (requires root)
ufwi --config    # open the settings panel
ufwi --update    # check for and install updates
ufwi --version
```

Press **F1** inside ufwi for the complete list of shortcuts.

## Features

**Rules**
- Firewall state, default policies and logging level at a glance.
- Rule table with number, destination, action, source and comment; IPv6 copies shown dimmed.
- New rule dialog with presets (SSH, Web 80/443, my IP): action (allow, deny, reject, limit),
  direction, ports (`22`, `80,443`, `6000:6007`), protocol, source, destination and comment.
- Insert a rule at a position, remove rules (the IPv6 copy goes with it), enable, disable, reload.
- Works with the firewall inactive too (rules listed from `ufw show added`).
- **Disable and enable** rules without losing them (`Space`). ufw has no such state: ufwi keeps the
  rule in `~/.local/state/ufwi/disabled.json`, removes it, and inserts it back at the same position.
  Rules are checked with `ufw --dry-run` before removal; route rules cannot be disabled.

**Export and import**
- Check the rules to export and save them to a `.ufw` file; import picks a file and lets you check
  which of its rules to add. The file dialog works like navi's: clickable path, folders, name field.
- Rule files are plain text, one rule per line, in ufw's own syntax:

  ```
  # ufwi rules — exported 2026-12-18 09:00 from vps
  allow in proto tcp from any to any port 22 comment 'ssh'
  deny in from 203.0.113.0/24 to any
  ```

  Edit them by hand: `#` starts a comment, `sudo ufw` in front is accepted, and order matters
  (first match wins). Lines that are not a rule ufw can add (`delete`, `insert`, `reset`,
  options) are shown and skipped.

**Logs**
- Logs tab (`Tab`): blocked and allowed connections from `/var/log/ufw.log` or, without rsyslog,
  the kernel journal. Filter, live refresh, details, and allow or block straight from an entry.
- Turn logging on from the tab (`L`) when it is off.

**Safety**
- **SSH guard**: before removing a rule, adding a deny/reject rule or enabling the firewall, ufwi
  checks — in ufw's first-match order — whether your SSH session would still be allowed, and asks
  in red when it would not. The SSH port comes from the session (`SSH_CONNECTION`) or `sshd -T`.
- **Docker check**: lists container ports published on public addresses. Docker writes its own
  iptables rules for them, so they are reachable even when UFW blocks the port.
- Every action asks for confirmation; input is validated before ufw runs; ufw runs without a shell.

**Interface**
- Mouse throughout: click, double-click, right-click menu, wheel, toolbar buttons.
- App menu (`Menu ▾` next to the name, or `F10`): settings, help, check for updates, quit.
- Settings panel (`F2` or `ufwi --config`): language, accent color, SSH guard, Docker check,
  mouse hover, double-click speed, update check.
- Self-update with checksum verification (`u` or `ufwi --update`).

## Configuration

Settings are stored in `~/.config/ufwi/config.json` (for `sudo ufwi`, root's home). See
[docs/CONFIGURATION.md](docs/CONFIGURATION.md) for every option.

## Languages

The interface follows the system locale by default. Translations are plain JSON files in
[`locales/`](locales); see [locales/README.md](locales/README.md) to add a language. ufw itself
always runs with `LC_ALL=C`, so its output is parsed reliably.

## Security

See [SECURITY.md](SECURITY.md) for the threat model and how to report a vulnerability. Releases ship
with SHA-256 checksums and signed build provenance attestations (Sigstore):

```sh
gh attestation verify ufwi_linux_amd64.tar.gz -R robertocjunior/ufwi
```

## Development

```sh
git clone https://github.com/robertocjunior/ufwi && cd ufwi
go test ./...
go build -o ufwi .
```

Requires Go 1.26 or later. Tests never run the real ufw. See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md),
[docs/ROADMAP.md](docs/ROADMAP.md) and [CONTRIBUTING.md](CONTRIBUTING.md).

## License

Copyright © 2026 robertocjunior. Licensed under the
[GNU Affero General Public License v3.0](LICENSE).
