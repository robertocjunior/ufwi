package cli

import (
	"errors"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		args []string
		want Options
		err  bool
	}{
		{nil, Options{}, false},
		{[]string{"-h"}, Options{Help: true}, false},
		{[]string{"--version"}, Options{Version: true}, false},
		{[]string{"-v"}, Options{Version: true}, false},
		{[]string{"--config"}, Options{Config: true}, false},
		{[]string{"--update"}, Options{Update: true}, false},
		{[]string{"--help", "--config"}, Options{Help: true, Config: true}, false},
		{[]string{"/tmp"}, Options{}, true},
		{[]string{"--bogus"}, Options{}, true},
		{[]string{"-"}, Options{}, true},
	}
	for _, c := range cases {
		got, err := Parse(c.args)
		if c.err {
			if !errors.Is(err, ErrUsage) {
				t.Errorf("%v: expected a usage error, got %v", c.args, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%v: %+v, %v", c.args, got, err)
		}
	}
}

func TestUsageErrorMessage(t *testing.T) {
	_, err := Parse([]string{"--bogus"})
	if err == nil || err.Error() != "unknown option: --bogus" {
		t.Errorf("message = %v", err)
	}
}

func TestUnexpectedArgumentMessage(t *testing.T) {
	_, err := Parse([]string{"x"})
	if err == nil || err.Error() != "unexpected argument: x" {
		t.Errorf("message = %v", err)
	}
}

func TestUsageDocumentsOptionsAndConfigPath(t *testing.T) {
	u := Usage("/home/u/.config/ufwi/config.json")
	for _, want := range []string{"--config", "--update", "--version", "--help", "/home/u/.config/ufwi/config.json"} {
		if !strings.Contains(u, want) {
			t.Errorf("usage is missing %q:\n%s", want, u)
		}
	}
}
