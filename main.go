package main

import (
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/app"
	"github.com/robertocjunior/ufwi/internal/cli"
	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/rules"
	"github.com/robertocjunior/ufwi/internal/settings"
	"github.com/robertocjunior/ufwi/internal/ufw"
	"github.com/robertocjunior/ufwi/internal/ui"
	"github.com/robertocjunior/ufwi/internal/updater"
	"github.com/robertocjunior/ufwi/locales"
)

// version and codename are set by the release build (-ldflags).
var (
	version  = "dev"
	codename = ""
)

func main() { os.Exit(run()) }

func run() int {
	// Settings first: they choose the language of every message below.
	cfgPath := config.Path()
	cfg, loadErr := config.Load(cfgPath)
	config.Set(cfg)
	cfg = config.Get()

	var warnings []string
	localesDir := ""
	if d := config.Dir(); d != "" {
		localesDir = filepath.Join(d, "locales")
	}
	if err := i18n.Init(locales.FS, localesDir, cfg.Language); err != nil {
		// a broken user catalog must not hide the built-in languages
		_ = i18n.Init(locales.FS, "", cfg.Language)
		warnings = append(warnings, i18n.T("config.locales_failed", "path", localesDir, "error", err))
	}
	if loadErr != nil {
		warnings = append(warnings, i18n.T("config.load_failed", "path", cfgPath, "error", loadErr))
	}
	// Warnings go to stderr after the full-screen interface exits (the
	// alternate screen would hide them).
	defer func() {
		for _, w := range warnings {
			fmt.Fprintln(os.Stderr, "ufwi:", ui.Sanitize(w))
		}
	}()

	ui.ApplyAccent(cfg.AccentColor)

	opts, err := cli.Parse(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "ufwi:", ui.Sanitize(err.Error()))
		fmt.Fprint(os.Stderr, "\n", cli.Usage(cfgPath))
		return 2
	}
	if opts.Help {
		fmt.Print(cli.Usage(cfgPath))
		return 0
	}
	if opts.Version {
		if codename != "" {
			fmt.Printf("ufwi %s (%s)\n", version, codename)
		} else {
			fmt.Println("ufwi", version)
		}
		return 0
	}

	zone.NewGlobal()
	defer zone.Close()

	if opts.Config {
		p := tea.NewProgram(settings.New(cfgPath, cfg, loadErr), tea.WithAltScreen(), tea.WithMouseCellMotion())
		if _, err := p.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "ufwi:", ui.Sanitize(i18n.T("cli.error", "error", err)))
			return 1
		}
		return 0
	}
	if opts.Update {
		p := tea.NewProgram(updater.New(version, codename, updater.DefaultService(version)), tea.WithAltScreen(), tea.WithMouseCellMotion())
		if _, err := p.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "ufwi:", ui.Sanitize(i18n.T("cli.error", "error", err)))
			return 1
		}
		return 0
	}

	// ufw needs root; the settings panel and the updater do not.
	if geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "ufwi:", i18n.T("cli.need_root"))
		return 1
	}
	client := ufw.NewClient()
	if client.UFW == "" {
		fmt.Fprintln(os.Stderr, "ufwi:", i18n.T("cli.ufw_missing"))
		return 1
	}

	mouse := tea.WithMouseCellMotion()
	if cfg.MouseHover {
		mouse = tea.WithMouseAllMotion()
	}
	_, err = tea.NewProgram(app.New(client, rules.FileStore{Path: config.DisabledPath()}, app.Options{
		Version:      version,
		Codename:     codename,
		ConfigPath:   cfgPath,
		CheckUpdates: cfg.CheckUpdates && version != "dev",
		CachePath:    config.UpdateCheckPath(),
	}), tea.WithAltScreen(), mouse).Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ufwi:", ui.Sanitize(i18n.T("cli.error", "error", err)))
		return 1
	}
	return 0
}

// geteuid is the effective user id (replaced in tests).
var geteuid = os.Geteuid
