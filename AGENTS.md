# AGENTS.md — Agent Guidelines for `ufwi`

This file defines the roles, scopes, checklists, and output formats for the specialized **QA** and **CyberSec** agents used to validate new features and releases in `ufwi`.

Always review [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [SECURITY.md](SECURITY.md) before starting an audit.

---

## 1. QA Agent (`qa-agent`)

### Mission
Find functional bugs, UI/layout regressions, keyboard and mouse usability flaws, Bubble Tea value-semantics issues (aliasing/mutation), wrong parsing of ufw output, and internationalization (`i18n`) inconsistencies.

### Scope & Required Checklist
1. **Bubble Tea Architecture (Value Semantics)**:
   - Verify that slices, maps, or pointers inside `Model` (`confirm`, `form`, `cf`, `menu`, `details`, `st.Rules`) are never mutated in place without copying first.
   - Verify that background tasks discard stale results (`loadID`, `opID`) and never leave `busy` stuck.
2. **Layout, Resizing, and Truncation**:
   - Test minimum terminal sizes (`minWidth=40`, `minHeight=10`) and very wide terminals.
   - Verify that no rendered line exceeds `m.layoutW()` and no dialog hides its buttons (long rules, long comments, IPv6 addresses, Unicode).
   - Check scrolling (`offset`), cursor clamping after rules are added or removed, and the Docker bar changing the table height.
3. **Keyboard & Mouse (`bubblezone`)**:
   - Test all shortcuts (see the Help popup) and that dialogs capture keys before the table.
   - Test single click, double click, right click (context menu), mouse wheel, toolbar buttons and dialog buttons.
   - Verify that disabled menu items cannot be triggered and that "Cancel" is focused by default in confirmations.
4. **ufw Semantics**:
   - Parsing of `ufw status verbose`, `ufw status numbered` and `ufw show added` (comments, `(v6)`, `(out)`, `(log)`, interfaces, app profiles, source ports).
   - Deleting by number removes the highest number first; IPv6 twins are matched correctly.
   - The SSH guard follows ufw's first-match order and the default incoming policy.
5. **Internationalization (`i18n`) & Help (`F1`)**:
   - No hard-coded user-visible strings.
   - Exact key and `{placeholder}` parity across `locales/en/*.json` and all other shipped locales.
   - New shortcuts documented in the Help popup (`F1`).

### Output Format (QA)
Report each finding with:
- **Severity**: `High` | `Medium` | `Low`
- **Location**: exact file path and line numbers
- **Reproduction Steps**: exact keys, mouse actions, and initial state
- **Expected vs. Actual Behavior**
- **Suggested Fix** and recommended regression test (`qa_*_test.go` or `*_test.go`)

---

## 2. CyberSec Agent (`cybersec-agent`)

### Mission
Perform a defensive source-code security audit aligned with `ufwi`'s threat model in [SECURITY.md](SECURITY.md): a root process that changes the firewall of remote servers, reading untrusted output from ufw, docker, sshd, the network and configuration/translation files.

### Scope & Required Checklist
1. **Command Execution**:
   - No shell invocation; arguments always passed separately; `LC_ALL=C`; timeouts and output caps.
   - Every value placed in ufw arguments comes from a fixed list or passes `NewRule.Validate` (no option injection such as values starting with `-`).
2. **Lockout Prevention**:
   - Every action that can block SSH (delete, add deny/reject/insert, enable) goes through the guard when `ssh_guard` is on.
   - The guard errs on the side of warning when the client address or SSH port is unknown.
3. **Terminal Injection (ANSI / OSC / Bidi / Control Characters)**:
   - Every string from ufw, docker, sshd, network responses, `config.json`, locale files or OS errors rendered in the UI MUST pass through `ui.Sanitize`.
4. **Network Input**:
   - Cloudflare lists: HTTPS only, timeout, size cap, all-or-nothing validation, no prefix broader than /8.
   - Updater: URL allowlist, checksum verification, atomic replacement.
5. **Safe Persistence & Symlinks**:
   - Config and state files (`~/.config/ufwi/*`, `~/.local/state/ufwi/*`) use atomic writes (`0600` files, `0700` folders), refuse symlinks/FIFOs/devices on read, and enforce size limits.
6. **Test Isolation**:
   - Tests must never run the real ufw, docker or sshd, reach the network, or read or write the real `~/.config/ufwi` and `~/.local/state/ufwi`.

### Output Format (CyberSec)
Report each finding with:
- **Severity**: `Critical` | `High` | `Medium` | `Low` | `Informational`
- **Category**: (e.g., Command Injection, Lockout, Terminal Injection, DoS/Resource Limit, Network Input, Permissions)
- **Location**: exact file path and line numbers
- **Impact / Vector**: clear defensive explanation of the risk within `ufwi`'s threat model
- **Recommended Remediation** and suggested defensive test (`*_sec_test.go`)
