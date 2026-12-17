# Architecture

ufwi is a [Bubble Tea](https://github.com/charmbracelet/bubbletea) application (Elm architecture:
`Model` → `Update(msg)` → `View()`), rendered with Lip Gloss. Mouse hit-testing uses
[bubblezone](https://github.com/lrstanley/bubblezone): clickable areas are wrapped with
`zone.Mark` in `View` and resolved with `zone.Get(id).InBounds(msg)` in `Update`.

## Packages

| Package | Responsibility |
|---|---|
| `main` | Startup: settings, language, root check, program options |
| `internal/cli` | Command-line parsing |
| `internal/config` | Settings model, defaults, validation and persistence |
| `internal/settings` | Settings panel (`ufwi --config`, `F2`) |
| `internal/i18n` | Translation catalogs, language selection, `T` and `N` |
| `locales` | Embedded translation files (`locales/<lang>/*.json`) |
| `internal/app` | Root model; hosts the rules screen, settings panel and updater |
| `internal/rules` | Main screen: state, rule table, dialogs |
| `internal/ufw` | Runs ufw, docker and sshd; parses their output; SSH guard; Cloudflare ranges |
| `internal/ui` | Colors, terminal-safe text sanitization and truncation |
| `internal/updater` | Self-update from GitHub Releases |

## internal/ufw

`Client` runs every program through a `RunFunc` (injection point for tests), without a shell and
with `LC_ALL=C`. It exposes `Status`, `Add`, `Delete`, `Enable`, `Disable`, `Reload`,
`DockerPorts`, `SSH` and `CloudflareRanges`.

| File | Responsibility |
|---|---|
| `ufw.go` | Client, command execution, output limits, errors |
| `parse.go` | `ufw status verbose`, `ufw status numbered`, `ufw show added` |
| `spec.go` | `NewRule`: validation and ufw arguments |
| `ssh.go` | SSH session detection and the lockout check (`SSHReachable`, first-match order) |
| `docker.go` | `docker ps` ports published outside loopback |
| `cloudflare.go` | Download and validation of Cloudflare's address ranges |

The firewall state is read with `ufw status verbose` plus `ufw status numbered` when active. When
inactive, ufw does not list rules, so `ufw show added` is parsed instead: those rules carry their
specification (`Rule.Spec`) and are deleted by specification rather than by number.

## internal/rules

`Model` is a value type, as is idiomatic in Bubble Tea: methods return an updated copy. State held
through pointers (dialogs, menu) is copied before mutation. The screen talks to the system only
through the `Backend` interface, which `ufw.Client` implements and tests replace.

| File | Responsibility |
|---|---|
| `model.go` | Model, messages, keyboard handling, actions (delete, toggle, add, Cloudflare) |
| `view.go` | Top bar, toolbar, table, Docker bar, status line, mouse handling |
| `form.go` | New rule and Cloudflare dialogs |
| `dialogs.go` | Confirmation, details, Docker and help dialogs |
| `menu.go` | Right-click menu |
| `overlay.go`, `styles.go` | Drawing dialogs over the screen; styles shared with navi's look |

### Background work

Every ufw call runs in a `tea.Cmd`. Operations carry an ID so stale results are discarded, and a
`context.Context` so `Esc` cancels them. The Cloudflare task reports progress through a
`chan tea.Msg`; `Update` re-arms the read with `waitOp(ch)`. After each operation the state is read
again.

## Internationalization

User-visible text is never hard-coded. `i18n.T(key, "name", value)` translates a key with `{name}`
placeholders; `i18n.N(key, count)` selects a plural form. Catalogs are loaded from the embedded
`locales` directory and from `~/.config/ufwi/locales`; missing keys fall back to English. A test
ensures every shipped language has the same keys and placeholders as English.

## Testing

`go test ./...` runs unit, UI and security tests. Tests never run ufw, docker or sshd and never
touch the network: `internal/ufw` tests use a fake `RunFunc` and `Fetcher`, and `internal/rules`
tests drive the model with key and mouse messages against an in-memory `Backend`. Files named
`*_sec_test.go` cover security properties and `qa_*_test.go` cover cross-feature scenarios.
