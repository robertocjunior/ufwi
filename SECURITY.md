# Security Policy

## Supported versions

Security fixes are released for the latest version only.

## Reporting a vulnerability

Report vulnerabilities privately through
[GitHub Security Advisories](https://github.com/robertocjunior/ufwi/security/advisories/new).
Do not open public issues for security problems. Reports are acknowledged within seven days.

## Threat model

ufwi runs as root and changes the firewall of servers that are usually reached over SSH. Its output
sources (ufw, docker, sshd, the Cloudflare range lists, configuration and translation files) are
treated as untrusted text. The following protections are in place:

- **No shell**: ufw, docker and sshd run with arguments passed separately, a fixed C locale, a
  timeout and a cap on the output kept in memory.
- **Validated input**: rules are validated before ufw runs — actions, directions and protocols from
  fixed lists; ports as numbers, lists or ranges within ufw's limits; addresses parsed as IP
  addresses or CIDR prefixes (no zones, no option-like text); comments limited to printable
  characters without quotes or backslashes.
- **Lockout guard**: removing a rule, adding a deny/reject rule and enabling the firewall are
  checked against the current SSH session in ufw's first-match order; risky changes ask in red with
  "Cancel" focused. Source-restricted rules count only when the client address is known and inside
  them.
- **Confirmation**: every change asks first; nothing runs on a single keypress.
- **Cloudflare ranges**: downloaded only over HTTPS with a timeout and a size cap; any line that is
  not a valid prefix (or is broader than /8) rejects the whole list, so a tampered response cannot
  open the firewall to unexpected addresses.
- **Terminal output**: text from ufw, docker, files and errors is sanitized; ANSI/OSC escape
  sequences, C0/C1 control characters and bidirectional/invisible formatting characters are removed.
- **Persistence**: settings are written atomically (`0600` file, `0700` folder); reads refuse
  symbolic links, FIFOs, devices and oversized files.
- **Docker check**: advisory only; ufwi never changes Docker or iptables rules by itself.
- **Updater**: only
  `https://github.com/robertocjunior/ufwi/releases/download/<tag>/<asset>` URLs, rebuilt from a
  validated tag, are downloaded (redirects are limited to GitHub hosts); the archive is hashed while
  it is written, the extracted binary must be a Linux executable, and the replacement is atomic.

## Release integrity

Every release includes `checksums.txt` (SHA-256) and a build provenance attestation signed through
Sigstore by the release workflow:

```sh
gh attestation verify ufwi_linux_amd64.tar.gz -R robertocjunior/ufwi
```

### What `ufwi --update` does and does not protect against

`ufwi --update` (and the in-app updater) downloads the archive and `checksums.txt` from the same
release over HTTPS and verifies the SHA-256 before installing. This protects against corruption and
against tampering in transit. It does **not** protect against a compromised release or a compromised
maintainer token, because the checksum comes from the same place as the archive. ufwi does not
implement signature verification of its own.

To verify a release independently, check its build provenance attestation (signed through Sigstore by
the release workflow):

```sh
gh attestation verify ufwi_linux_amd64.tar.gz -R robertocjunior/ufwi
```

### Update check privacy

The background update check sends one HTTPS request to `api.github.com` with the header
`User-Agent: ufwi/<version>`, at most once every 24 hours; GitHub sees your IP address. Set
`check_updates` to `false` to disable it. See [docs/CONFIGURATION.md](docs/CONFIGURATION.md#update-check).
