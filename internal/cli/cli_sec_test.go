package cli

import (
	"strings"
	"testing"
)

func TestUsageSanitizesConfigPath(t *testing.T) {
	malicious := "/home/user/\x1b]0;pwned\x07\x1b[31m\u202econfig.json"
	out := Usage(malicious)
	for _, forbidden := range []string{"\x1b", "\x07", "\u202e"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("Usage output leaked forbidden sequence %q:\n%q", forbidden, out)
		}
	}
	if !strings.Contains(out, "config.json") {
		t.Errorf("Usage output should still contain sanitized path basename:\n%s", out)
	}
}
