package updater

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// SEC-2: the host allow-list admits any URL under github.com (any repo). Only
// https://github.com/<Repo>/releases/download/<tag>/<asset> (and the CDN hosts
// reached by redirect) should be accepted for the initial asset/checksum URLs.
func TestSEC2_AssetURLMustBeInOwnRepo(t *testing.T) {
	s := DefaultService("v0.5.0")
	if err := s.validateAssetURL("https://github.com/attacker/ufwi/releases/download/v9.9.9/ufwi_linux_amd64.tar.gz"); err == nil {
		t.Fatal("foreign repo URL accepted")
	}
}

// SEC-3: a cache with checked_at in the future never expires (negative Since).
func TestSEC3_CacheFutureTimestamp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	_ = os.WriteFile(p, []byte(`{"checked_at":"2999-01-01T00:00:00Z","release":{"TagName":"v0.0.1"}}`), 0o600)
	called := false
	svc := stubSvc{fn: func() { called = true }}
	_, _ = CheckCached(t.Context(), svc, p, time.Hour)
	if !called {
		t.Fatal("future-dated cache was trusted")
	}
}

// SEC-4: pre-release ordering is lexical ("rc.10" < "rc.2"); tags like v1.0.0-rc.10
// must compare numerically per SemVer 2.0 section 11.
func TestSEC4_PrereleaseNumericOrder(t *testing.T) {
	if !IsNewer("v1.0.0-rc.2", "v1.0.0-rc.10") {
		t.Fatal("rc.10 should be newer than rc.2")
	}
}

type stubSvc struct{ fn func() }

func (s stubSvc) CheckLatest(context.Context) (Release, error) {
	s.fn()
	return Release{TagName: "v0.0.2"}, nil
}
func (s stubSvc) DownloadAndInstall(context.Context, Release, func(Stage)) (string, error) {
	return "", nil
}

func TestViewSanitizesVersionAndCodename(t *testing.T) {
	badTag := "v9.9.9\x1b]0;pwned\x07\u202e"
	badCode := "Evil\x1b]52;c;YWJj\x07\u202e"
	badCur := "v0.1.0\x1b]0;cur\x07\u202e"

	cases := []struct {
		name  string
		state uiState
		stage Stage
	}{
		{"installing-downloading", stateInstalling, StageDownloading},
		{"installing-installing", stateInstalling, StageInstalling},
		{"done", stateDone, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{
				state:         tc.state,
				stage:         tc.stage,
				width:         80,
				height:        24,
				currentVer:    badCur,
				currentCode:   badCode,
				release:       Release{TagName: badTag, Codename: badCode},
				installedPath: "/tmp/ufwi",
			}
			out := m.render()
			for _, forbidden := range []string{"\x1b]", "\x07", "\u202e"} {
				if strings.Contains(out, forbidden) {
					t.Errorf("%s: rendered output leaked forbidden sequence %q:\n%q", tc.name, forbidden, out)
				}
			}
		})
	}
}
