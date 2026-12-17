package rules

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ufw"
)

// Store keeps the disabled rules (replaced in tests).
type Store interface {
	Load() ([]config.DisabledRule, error)
	Save([]config.DisabledRule) error
}

// FileStore is the Store backed by config.DisabledPath.
type FileStore struct{ Path string }

// Load implements Store.
func (s FileStore) Load() ([]config.DisabledRule, error) { return config.LoadDisabled(s.Path) }

// Save implements Store.
func (s FileStore) Save(rs []config.DisabledRule) error { return config.SaveDisabled(s.Path, rs) }

// ErrV6Only means an IPv6 rule without addresses whose IPv4 copy is gone:
// adding it back would also create the IPv4 rule.
var ErrV6Only = errors.New("rules.err_v6_only")

// nRows is the number of table rows: active rules, then disabled ones.
func (m Model) nRows() int { return len(m.rules()) + len(m.disabled) }

// disabledAt returns the disabled rule shown at row i, if any.
func (m Model) disabledAt(i int) (config.DisabledRule, int, bool) {
	k := i - len(m.rules())
	if k < 0 || k >= len(m.disabled) {
		return config.DisabledRule{}, 0, false
	}
	return m.disabled[k], k, true
}

// asRule shows a disabled rule with the table's fields.
func asRule(d config.DisabledRule) ufw.Rule {
	return ufw.Rule{To: d.To, Action: d.Action, Direction: d.Direction, From: d.From, Comment: d.Comment}
}

// toggleRow disables the rule at row i, or enables it when it is disabled.
func (m Model) toggleRow(i int) (Model, tea.Cmd) {
	if _, k, ok := m.disabledAt(i); ok {
		return m.enableDisabled(k)
	}
	return m.askDisable(i)
}

// askDisable confirms disabling rule i: its arguments are rebuilt, checked
// with --dry-run, saved, and then the rule (and its IPv6 copy) is removed.
func (m Model) askDisable(i int) (Model, tea.Cmd) {
	rules := m.rules()
	if i < 0 || i >= len(rules) {
		return m, nil
	}
	twin := ufw.Twin(rules, i)
	base := rules[i]
	if base.V6 && twin >= 0 {
		base = rules[twin] // the IPv4 line rebuilds the rule for both families
	}
	if base.V6 && twin < 0 && base.Num > 0 && strings.Contains(base.To+base.From, "Anywhere") {
		return m.setMsg(i18n.T(ErrV6Only.Error()), true), nil
	}
	spec, err := ufw.SpecFromRule(base)
	if err != nil {
		return m.setMsg(errText(err), true), nil
	}
	targets := []int{i}
	if twin >= 0 {
		targets = append(targets, twin)
	}
	body := []string{i18n.T("disable.question"), "", "  " + ruleLine(base), "", i18n.T("disable.explain")}
	if twin >= 0 {
		body = append(body, "", i18n.T("rules.delete_twin", "num", rules[twin].Num))
	}
	danger := false
	if m.guardOn() && m.st.Active && ufw.SSHReachable(rules, m.st.Default, m.ssh) &&
		!ufw.SSHReachable(ufw.Without(rules, targets...), m.st.Default, m.ssh) {
		danger = true
		body = append(body, "", i18n.T("rules.ssh_lockout", "ports", m.sshPorts()))
	}
	sel := make([]ufw.Rule, len(targets))
	for k, t := range targets {
		sel[k] = rules[t]
	}
	sort.Slice(sel, func(a, b int) bool { return sel[a].Num > sel[b].Num })
	entry := config.DisabledRule{
		Spec: spec, Position: base.Num,
		To: base.To, Action: base.Action, Direction: base.Direction, From: base.From, Comment: base.Comment,
		At: now().UTC().Truncate(time.Second),
	}
	b, store := m.backend, m.store
	m.confirm = &confirmState{
		title:    i18n.T("disable.title"),
		body:     body,
		danger:   danger,
		yesLabel: i18n.T("disable.action"),
		onYes: func(m Model) (Model, tea.Cmd) {
			return m.runOp(i18n.T("disable.running"), func(ctx context.Context) (string, error) {
				return disableRule(ctx, b, store, entry, sel)
			})
		},
	}
	return m, nil
}

// disableRule saves entry first (a failure never loses the rule), then
// removes the rules; if the removal fails the entry is dropped again.
func disableRule(ctx context.Context, b Backend, store Store, entry config.DisabledRule, sel []ufw.Rule) (string, error) {
	if err := b.Verify(ctx, entry.Spec); err != nil {
		return "", err
	}
	list, err := store.Load()
	if err != nil {
		return "", err
	}
	if err := store.Save(append(list, entry)); err != nil {
		return "", err
	}
	for _, r := range sel {
		if _, err := b.Delete(ctx, r); err != nil {
			if cur, lerr := store.Load(); lerr == nil {
				_ = store.Save(withoutEntry(cur, entry))
			}
			return "", err
		}
	}
	return i18n.T("disable.done"), nil
}

// enableDisabled adds disabled rule k back (asking first when it would block
// the SSH session) and forgets it.
func (m Model) enableDisabled(k int) (Model, tea.Cmd) {
	if k < 0 || k >= len(m.disabled) {
		return m, nil
	}
	d := m.disabled[k]
	if err := ufw.ValidSpec(d.Spec); err != nil {
		return m.setMsg(errText(err), true), nil
	}
	pos := 0
	if m.st.Active && d.Position > 0 && d.Position <= len(m.rules())+1 {
		pos = d.Position
	}
	b, store := m.backend, m.store
	run := func(m Model) (Model, tea.Cmd) {
		return m.runOp(i18n.T("enable_rule.running"), func(ctx context.Context) (string, error) {
			out, err := b.AddSpec(ctx, d.Spec, pos)
			if err != nil {
				return "", err
			}
			list, err := store.Load()
			if err != nil {
				return out, err
			}
			return out, store.Save(withoutEntry(list, d))
		})
	}
	rules := m.rules()
	if m.guardOn() && m.st.Active && ufw.SSHReachable(rules, m.st.Default, m.ssh) &&
		!ufw.SSHReachable(ufw.With(rules, asRule(d), pos), m.st.Default, m.ssh) {
		m.confirm = &confirmState{
			title:    i18n.T("enable_rule.title"),
			body:     []string{ruleLine(asRule(d)), "", i18n.T("rules.ssh_lockout_add", "ports", m.sshPorts())},
			danger:   true,
			yesLabel: i18n.T("enable_rule.action"),
			onYes:    run,
		}
		return m, nil
	}
	return run(m)
}

// askForget confirms deleting disabled rule k for good.
func (m Model) askForget(k int) (Model, tea.Cmd) {
	if k < 0 || k >= len(m.disabled) {
		return m, nil
	}
	d := m.disabled[k]
	store := m.store
	m.confirm = &confirmState{
		title:    i18n.T("forget.title"),
		body:     []string{i18n.T("forget.question"), "", "  " + ruleLine(asRule(d))},
		yesLabel: i18n.T("rules.delete"),
		onYes: func(m Model) (Model, tea.Cmd) {
			return m.runOp(i18n.T("rules.deleting"), func(context.Context) (string, error) {
				list, err := store.Load()
				if err != nil {
					return "", err
				}
				return "", store.Save(withoutEntry(list, d))
			})
		},
	}
	return m, nil
}

// withoutEntry returns list without the entries equal to d.
func withoutEntry(list []config.DisabledRule, d config.DisabledRule) []config.DisabledRule {
	out := make([]config.DisabledRule, 0, len(list))
	for _, e := range list {
		if e.At.Equal(d.At) && reflect.DeepEqual(e.Spec, d.Spec) {
			continue
		}
		out = append(out, e)
	}
	return out
}
