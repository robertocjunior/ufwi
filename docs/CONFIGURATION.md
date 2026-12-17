# Configuration

ufwi reads `config.json` from `$XDG_CONFIG_HOME/ufwi` or `~/.config/ufwi` (for `sudo ufwi`, the
home folder of root unless sudo keeps yours). Edit it with `ufwi --config` or `F2`, or by hand:
unknown or invalid values fall back to the defaults.

```json
{
  "language": "auto",
  "accent_color": "#3582BD",
  "mouse_hover": true,
  "double_click_ms": 500,
  "ssh_guard": true,
  "docker_check": true,
  "check_updates": true
}
```

| Option | Default | Description |
|---|---|---|
| `language` | `auto` | `auto` (from `LC_ALL`/`LC_MESSAGES`/`LANG`) or a language code (`en`, `pt-BR`) |
| `accent_color` | `#3582BD` | Highlight color, `#RRGGBB` |
| `mouse_hover` | `true` | Track mouse movement to highlight menu items |
| `double_click_ms` | `500` | Maximum interval between the clicks of a double-click (200–1000) |
| `ssh_guard` | `true` | Warn before removing, adding or enabling when the SSH session would be blocked |
| `docker_check` | `true` | List Docker ports published outside UFW's control |
| `check_updates` | `true` | Check GitHub Releases on startup (see below) |

The file is written atomically with mode `0600` in a `0700` folder. Files larger than 256 KiB,
symbolic links and special files are refused.

## Disabled rules

Disabled rules are kept in `~/.local/state/ufwi/disabled.json` (for `sudo ufwi`, root's home),
written the same way as `config.json`. Each entry holds the ufw arguments, the old position and the
columns shown in the table. Deleting the file forgets the disabled rules; the firewall is not
changed.

## Update check

With `check_updates` on, ufwi sends at most one HTTPS request per 24 hours to `api.github.com`
(`GET /repos/robertocjunior/ufwi/releases/latest`, header `User-Agent: ufwi/<version>`). The result
is cached in `~/.local/state/ufwi/update_check.json`. Development builds never check.

## Local translations

Files in `~/.config/ufwi/locales/<tag>/*.json` add languages or override built-in keys. See
[locales/README.md](../locales/README.md).
