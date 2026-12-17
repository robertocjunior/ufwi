// Package app is the root model: it runs the rules screen, hosts the settings
// panel and the updater, and applies the bubblezone zone.Scan to the view.
package app

import (
	"context"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/rules"
	"github.com/robertocjunior/ufwi/internal/settings"
	"github.com/robertocjunior/ufwi/internal/ui"
	"github.com/robertocjunior/ufwi/internal/updater"
)

// Options configures optional host features (in-app settings, update checks).
type Options struct {
	Version      string
	Codename     string
	ConfigPath   string
	CheckUpdates bool
	UpdateSvc    updater.Service
	CachePath    string
}

type bgUpdateMsg struct {
	rel updater.Release
	err error
}

// Model wraps the rules screen and hosts in-app Settings and Updater modals.
type Model struct {
	screen      rules.Model
	settings    *settings.Model
	updater     *updater.Model
	opts        Options
	width       int
	height      int
	availUpdate *updater.Release
}

// New creates the root model over backend; store keeps the disabled rules.
func New(backend rules.Backend, store rules.Store, opts Options) Model {
	return Model{
		screen: rules.New(backend, store),
		opts:   opts,
	}
}

func (m Model) updateSvc() updater.Service {
	if m.opts.UpdateSvc != nil {
		return m.opts.UpdateSvc
	}
	return updater.DefaultService(m.opts.Version)
}

// mouseModeCmd applies the mouse_hover setting live: all-motion tracking only
// when it is on, cell-motion tracking otherwise.
func mouseModeCmd(hover bool) tea.Cmd {
	if hover {
		return tea.EnableMouseAllMotion
	}
	return tea.EnableMouseCellMotion
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.screen.Init()}
	if m.opts.CheckUpdates && !updater.IsDevBuild(m.opts.Version) {
		svc := m.updateSvc()
		cachePath := m.opts.CachePath
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			rel, err := updater.CheckCached(ctx, svc, cachePath, 24*time.Hour)
			return bgUpdateMsg{rel: rel, err: err}
		})
	}
	return tea.Batch(cmds...)
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if sz, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = sz.Width, sz.Height
		m.screen, _ = m.screen.Update(sz)
	}

	if bg, ok := msg.(bgUpdateMsg); ok {
		if bg.err == nil && updater.IsNewer(m.opts.Version, bg.rel.TagName) {
			rel := bg.rel
			m.availUpdate = &rel
			m.screen = m.screen.SetUpdateAvailable(rel.TagName)
		}
		return m, nil
	}

	if m.settings != nil {
		switch msg.(type) {
		case tea.WindowSizeMsg, tea.KeyMsg, tea.MouseMsg:
			var sm tea.Model
			var cmd tea.Cmd
			sm, cmd = m.settings.Update(msg)
			next := sm.(settings.Model)
			if next.Done() {
				var cmds []tea.Cmd
				mouseChanged := false
				if next.WasSaved() {
					saved := next.Saved()
					mouseChanged = saved.MouseHover != config.Get().MouseHover
					config.Set(saved)
					ui.ApplyAccent(saved.AccentColor)
					var applyCmd tea.Cmd
					m.screen, applyCmd = m.screen.ApplyConfig(saved)
					if applyCmd != nil {
						cmds = append(cmds, applyCmd)
					}
				}
				// Always sync i18n from active config on close (handles discard
				// after language preview or partial save + discard).
				code := config.Get().Language
				if code == "auto" {
					code = i18n.Detect(os.Getenv)
				}
				i18n.SetLanguage(code)
				m.settings = nil
				if mouseChanged {
					cmds = append(cmds, mouseModeCmd(config.Get().MouseHover))
				}
				return m, tea.Batch(cmds...)
			}
			m.settings = &next
			return m, cmd
		default:
			var cmd tea.Cmd
			m.screen, cmd = m.screen.Update(msg)
			return m, cmd
		}
	}

	if m.updater != nil {
		isUpdaterMsg := updater.Handles(msg)
		if !isUpdaterMsg {
			switch msg.(type) {
			case tea.WindowSizeMsg, tea.KeyMsg, tea.MouseMsg:
				isUpdaterMsg = true
			}
		}
		if isUpdaterMsg {
			var um tea.Model
			var cmd tea.Cmd
			um, cmd = m.updater.Update(msg)
			next := um.(updater.Model)
			if next.Done() {
				if next.Installed() {
					m.availUpdate = nil
					m.screen = m.screen.SetUpdateAvailable("")
				}
				m.updater = nil
				return m, nil
			}
			m.updater = &next
			return m, cmd
		}
		var cmd tea.Cmd
		m.screen, cmd = m.screen.Update(msg)
		return m, cmd
	}

	switch msg := msg.(type) {
	case rules.OpenSettingsMsg:
		cfgPath := m.opts.ConfigPath
		if cfgPath == "" {
			cfgPath = config.Path()
		}
		sm := settings.New(cfgPath, config.Get(), nil)
		if m.width > 0 && m.height > 0 {
			var tm tea.Model
			tm, _ = sm.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
			sm = tm.(settings.Model)
		}
		m.settings = &sm
		return m, sm.Init()

	case rules.OpenUpdaterMsg:
		svc := m.updateSvc()
		var um updater.Model
		if msg.UseCached && m.availUpdate != nil {
			um = updater.NewWithRelease(m.opts.Version, m.opts.Codename, svc, *m.availUpdate)
		} else {
			um = updater.New(m.opts.Version, m.opts.Codename, svc)
		}
		if m.width > 0 && m.height > 0 {
			var tm tea.Model
			tm, _ = um.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
			um = tm.(updater.Model)
		}
		m.updater = &um
		return m, um.Init()
	}

	var cmd tea.Cmd
	m.screen, cmd = m.screen.Update(msg)
	return m, cmd
}

// View implements tea.Model.
func (m Model) View() string {
	if m.settings != nil {
		return m.settings.View()
	}
	if m.updater != nil {
		return m.updater.View()
	}
	return zone.Scan(m.screen.View())
}
