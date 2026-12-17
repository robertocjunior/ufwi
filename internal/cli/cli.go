// Package cli parses ufwi's command line.
package cli

import (
	"errors"
	"strings"

	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ui"
)

// Options are the command-line options.
type Options struct {
	Help    bool
	Version bool
	Config  bool // open the settings panel instead of the explorer
	Update  bool // check for and install updates interactively
}

// Usage returns the --help text; configPath is the settings file location.
func Usage(configPath string) string {
	if configPath == "" {
		configPath = i18n.T("cli.no_config_path")
	} else {
		configPath = ui.Sanitize(configPath)
	}
	return i18n.T("cli.usage", "path", configPath) + "\n"
}

// ErrUsage marks invalid arguments (the error message explains why).
var ErrUsage = errors.New("invalid usage")

// usageError carries a translated message and matches ErrUsage.
type usageError struct{ msg string }

func (e usageError) Error() string        { return e.msg }
func (e usageError) Is(target error) bool { return target == ErrUsage }

// Parse interprets the arguments (without the program name).
func Parse(args []string) (Options, error) {
	var o Options
	for _, a := range args {
		switch a {
		case "-h", "--help":
			o.Help = true
		case "-v", "--version":
			o.Version = true
		case "--config":
			o.Config = true
		case "--update":
			o.Update = true
		default:
			if strings.HasPrefix(a, "-") {
				return o, usageError{i18n.T("cli.unknown_option", "option", a)}
			}
			return o, usageError{i18n.T("cli.unexpected_argument", "argument", a)}
		}
	}
	return o, nil
}
