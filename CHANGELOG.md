# Changelog

All notable changes to this project are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/).

## [0.4.0] - 2026-12-18

### Added

- Export and import rules (app menu, `Ctrl+E`, `Ctrl+O`): a checklist of rules, then a file
  dialog in navi's style (address bar, folders, name field). Rule files (`.ufw`) are plain text,
  one rule per line in ufw's syntax, so they are easy to read and edit. Imported lines are
  validated, and rules are added at the end of the list.

## [0.3.2] - 2026-12-18

### Fixed

- Rule details showed the action's color codes as text (`[1;38;5;36mALLOW[0m`).

## [0.3.1] - 2026-12-18

### Changed

- Saving the settings closes the panel.

## [0.3.0] - 2026-12-17

### Added

- App menu (`Menu ▾` next to the name, or `F10`) with Settings, Help, Check for updates and Quit.

### Changed

- Settings, Help and Quit left the toolbar for the app menu (their keys still work).

## [0.2.0] - 2026-12-17

### Added

- Disable and enable rules (`Space`, menu, details). ufw has no disabled state, so ufwi rebuilds
  the rule, checks it with `ufw --dry-run`, keeps it in `~/.local/state/ufwi/disabled.json` and
  removes it; enabling inserts it back at its old position. Disabled rules are listed struck
  through at the end of the table.
- Logs tab (`Tab`, `1`/`2` or click): firewall log entries from `/var/log/ufw.log` or the kernel
  journal, newest first, with filter (all, blocked, allowed), live refresh, details, and new rule
  from an entry (allow the port, or block the source). `L` turns logging on when it is off.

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

[0.4.0]: https://github.com/robertocjunior/ufwi/releases/tag/v0.4.0
[0.3.2]: https://github.com/robertocjunior/ufwi/releases/tag/v0.3.2
[0.3.1]: https://github.com/robertocjunior/ufwi/releases/tag/v0.3.1
[0.3.0]: https://github.com/robertocjunior/ufwi/releases/tag/v0.3.0
[0.2.0]: https://github.com/robertocjunior/ufwi/releases/tag/v0.2.0
[0.1.1]: https://github.com/robertocjunior/ufwi/releases/tag/v0.1.1
[0.1.0]: https://github.com/robertocjunior/ufwi/releases/tag/v0.1.0
