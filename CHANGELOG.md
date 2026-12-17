# Changelog

All notable changes to this project are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/).

## [0.1.1] - 2026-12-17

### Removed

- Cloudflare action (toolbar button, `c` shortcut and range download).

## [0.1.0] - 2026-12-17

### Added

- Firewall screen: state, default policies, logging level and the rule table.
- New rule dialog with presets, validation, and insertion at a position.
- Remove rules (with their IPv6 copy), enable, disable and reload, always with confirmation.
- SSH guard that warns before changes that would block the current SSH session.
- Docker check for container ports published outside UFW's control.
- Cloudflare action that allows Cloudflare's address ranges on chosen ports.
- Mouse support, right-click menu, help popup, settings panel and self-update.
- English and Portuguese (Brazil) translations.

[0.1.1]: https://github.com/robertocjunior/ufwi/releases/tag/v0.1.1
[0.1.0]: https://github.com/robertocjunior/ufwi/releases/tag/v0.1.0
