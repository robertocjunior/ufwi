package app

import (
	"context"
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/rules"
	"github.com/robertocjunior/ufwi/internal/ufw"
)

func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

type stub struct{}

func (stub) Status(context.Context) (ufw.Status, error) {
	return ufw.Status{Active: true, Default: ufw.Policy{Incoming: "deny"}}, nil
}
func (stub) Add(context.Context, ufw.NewRule) (string, error)         { return "", nil }
func (stub) Delete(context.Context, ufw.Rule) (string, error)         { return "", nil }
func (stub) Enable(context.Context) (string, error)                   { return "", nil }
func (stub) Disable(context.Context) (string, error)                  { return "", nil }
func (stub) Reload(context.Context) (string, error)                   { return "", nil }
func (stub) DockerPorts(context.Context) ([]ufw.PublishedPort, error) { return nil, nil }
func (stub) SSH(context.Context) ufw.SSHContext                       { return ufw.SSHContext{Ports: []int{22}} }
func (stub) Verify(context.Context, []string) error                   { return nil }
func (stub) AddSpec(context.Context, []string, int) (string, error)   { return "", nil }
func (stub) SetLogging(context.Context, string) (string, error)       { return "", nil }
func (stub) Logs(context.Context) ([]ufw.LogEntry, string, error)     { return nil, "", nil }

func TestHostsSettingsPanel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var m tea.Model = New(stub{}, nil, Options{Version: "dev"})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	m, _ = m.Update(rules.OpenSettingsMsg{})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Settings") {
		t.Fatalf("settings panel not shown:\n%s", v)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "ufwi") || strings.Contains(v, "Reset to defaults") {
		t.Fatalf("panel should close back to the rules:\n%s", v)
	}
}

func TestHostsUpdater(t *testing.T) {
	var m tea.Model = New(stub{}, nil, Options{Version: "dev"})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	m, _ = m.Update(rules.OpenUpdaterMsg{})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "development build") {
		t.Fatalf("updater not shown:\n%s", v)
	}
}
