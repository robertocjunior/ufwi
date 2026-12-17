package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/locales"
)

func TestMain(m *testing.M) {
	_ = i18n.Init(locales.FS, "", "en")
	zone.NewGlobal()
	os.Exit(m.Run())
}

func TestVersionHelpers(t *testing.T) {
	maj, min, pat, pre, ok := ParseSemver("v0.3.0-rc.1+abc")
	if !ok || maj != 0 || min != 3 || pat != 0 || pre != "rc.1" {
		t.Fatalf("ParseSemver unexpected: %d.%d.%d-%s ok=%v", maj, min, pat, pre, ok)
	}
	if _, _, _, _, ok := ParseSemver("dev"); ok {
		t.Fatal("dev should not parse as semver")
	}

	cases := []struct {
		cur, lat string
		want     bool
	}{
		{"v0.2.0", "v0.3.0", true},
		{"v0.3.0", "v0.3.0", false},
		{"v0.3.0", "v0.2.9", false},
		{"v0.3.0-rc.1", "v0.3.0", true},
		{"v0.3.0", "v0.3.0-rc.1", false},
		{"dev", "v0.3.0", true},
		{"", "v0.3.0", true},
		{"v0.3.0", "invalid", false},
	}
	for _, c := range cases {
		if got := IsNewer(c.cur, c.lat); got != c.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", c.cur, c.lat, got, c.want)
		}
	}

	if got := ExtractCodename("ufwi v0.3.0 (Link)"); got != "Link" {
		t.Errorf("ExtractCodename = %q, want Link", got)
	}
	if got := ExtractCodename("ufwi v0.3.0"); got != "" {
		t.Errorf("ExtractCodename without parens = %q", got)
	}
	if got := FormatVersion("v0.3.0", "Link"); got != "v0.3.0 (Link)" {
		t.Errorf("FormatVersion = %q", got)
	}
}

func makeTarGz(t *testing.T, entries []struct {
	name string
	body []byte
	link bool
}) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{
			Name: e.name,
			Mode: 0o755,
			Size: int64(len(e.body)),
		}
		if e.link {
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = "/etc/passwd"
			hdr.Size = 0
		} else {
			hdr.Typeflag = tar.TypeReg
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if !e.link {
			if _, err := tw.Write(e.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGitHubServiceEndToEnd(t *testing.T) {
	newBin := append(append([]byte{}, elfMagic...), []byte("fake-elf-body")...)
	tarball := makeTarGz(t, []struct {
		name string
		body []byte
		link bool
	}{
		{name: "README.md", body: []byte("readme")},
		{name: "ufwi", body: newBin},
	})
	sum := sha256.Sum256(tarball)
	checksumTxt := fmt.Sprintf("%s  ufwi_linux_amd64.tar.gz\n", hex.EncodeToString(sum[:]))

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/robertocjunior/ufwi/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v0.3.0",
				"name":     "ufwi v0.3.0 (Link)",
				"html_url": srv.URL + "/releases/v0.3.0",
				"assets": []map[string]any{
					{"name": "ufwi_linux_amd64.tar.gz", "browser_download_url": "https://evil.example.com/ignored"},
					{"name": "checksums.txt", "browser_download_url": "https://evil.example.com/ignored"},
				},
			})
		case "/dl/v0.3.0/ufwi_linux_amd64.tar.gz":
			_, _ = w.Write(tarball)
		case "/dl/v0.3.0/checksums.txt":
			_, _ = w.Write([]byte(checksumTxt))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "ufwi")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}

	svc := &GitHubService{
		Repo:     "robertocjunior/ufwi",
		APIBase:  srv.URL,
		GOOS:     "linux",
		GOARCH:   "amd64",
		ExecPath: func() (string, error) { return target, nil },
	}
	svc.useTestServer(srv.URL + "/dl")

	rel, err := svc.CheckLatest(context.Background())
	if err != nil {
		t.Fatalf("CheckLatest: %v", err)
	}
	if rel.TagName != "v0.3.0" || rel.Codename != "Link" {
		t.Fatalf("unexpected release: %+v", rel)
	}

	var stages []Stage
	gotPath, err := svc.DownloadAndInstall(context.Background(), rel, func(st Stage) {
		stages = append(stages, st)
	})
	if err != nil {
		t.Fatalf("DownloadAndInstall: %v", err)
	}
	if gotPath != target {
		t.Fatalf("installed path = %q, want %q", gotPath, target)
	}
	if len(stages) != 3 || stages[0] != StageDownloading || stages[1] != StageVerifying || stages[2] != StageInstalling {
		t.Fatalf("stages = %v", stages)
	}
	gotData, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotData, newBin) {
		t.Fatalf("binary content mismatch: %q", gotData)
	}
	fi, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("expected executable permissions, got %v", fi.Mode().Perm())
	}
}

func TestGitHubServiceSecurity(t *testing.T) {
	tarball := makeTarGz(t, []struct {
		name string
		body []byte
		link bool
	}{{name: "ufwi", body: elfBody("new")}}) // valid ELF: only the checksum may fail

	// 1. Bad checksum preserves existing binary
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dl/v0.3.0/ufwi_linux_amd64.tar.gz":
			_, _ = w.Write(tarball)
		case "/dl/v0.3.0/checksums.txt":
			_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  ufwi_linux_amd64.tar.gz\n"))
		}
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "ufwi")
	_ = os.WriteFile(target, []byte("keep-original"), 0o755)
	svc := &GitHubService{
		GOOS:     "linux",
		GOARCH:   "amd64",
		ExecPath: func() (string, error) { return target, nil },
	}
	svc.useTestServer(srv.URL + "/dl")
	_, err := svc.DownloadAndInstall(context.Background(), Release{
		TagName:   "v0.3.0",
		AssetName: "ufwi_linux_amd64.tar.gz",
	}, nil)
	if err == nil || err.Error() != i18n.T("update.err_checksum_mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "keep-original" {
		t.Fatalf("binary modified on checksum failure: %q", data)
	}

	// 2. Untrusted URLs rejected by the strict validators
	strict := DefaultService("v0.2.0")
	strict.GOOS, strict.GOARCH = "linux", "amd64"
	if err := strict.validateAssetURL("http://github.com/robertocjunior/ufwi/releases/download/v0.3.0/checksums.txt"); err == nil {
		t.Error("expected http URL to be rejected")
	}
	if err := strict.validateAssetURL("https://evil.example.com/ufwi.tar.gz"); err == nil {
		t.Error("expected untrusted host to be rejected")
	}
	if err := strict.validateAssetURL("https://objects.githubusercontent.com/some/asset"); err == nil {
		t.Error("CDN hosts must not be accepted as initial URLs")
	}
	if err := strict.validateRedirect("https://objects.githubusercontent.com/some/asset"); err != nil {
		t.Errorf("expected CDN redirect to pass, got %v", err)
	}

	// 3. Symlink-only or missing ufwi binary in tar.gz rejected
	symlinkTar := makeTarGz(t, []struct {
		name string
		body []byte
		link bool
	}{{name: "ufwi", link: true}})
	tmpTar := filepath.Join(t.TempDir(), "bad.tar.gz")
	_ = os.WriteFile(tmpTar, symlinkTar, 0o644)
	if err := installFromTarGz(tmpTar, target); err == nil {
		t.Error("expected symlink tar entry to be rejected")
	}
}

type fakeService struct {
	rel     Release
	err     error
	instErr error
	path    string
	calls   int
}

func (f *fakeService) CheckLatest(context.Context) (Release, error) {
	f.calls++
	return f.rel, f.err
}

func (f *fakeService) DownloadAndInstall(_ context.Context, _ Release, onStage func(Stage)) (string, error) {
	if onStage != nil {
		onStage(StageDownloading)
		onStage(StageVerifying)
		onStage(StageInstalling)
	}
	return f.path, f.instErr
}

func clickZone(t *testing.T, m tea.Model, id string) (tea.Model, tea.Cmd) {
	t.Helper()
	m.View()
	time.Sleep(40 * time.Millisecond)
	z := zone.Get(id)
	if z.IsZero() {
		t.Fatalf("zone %q not found", id)
	}
	return m.Update(tea.MouseMsg{X: z.StartX + 1, Y: z.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
}

func runCmd(m tea.Model, cmd tea.Cmd) (tea.Model, tea.Cmd) {
	if cmd == nil {
		return m, nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var next tea.Cmd
		for _, c := range batch {
			if c == nil {
				continue
			}
			var c2 tea.Cmd
			m, c2 = runCmd(m, c)
			if c2 != nil {
				next = c2
			}
		}
		return m, next
	}
	if _, ok := msg.(spinTickMsg); ok {
		return m, nil
	}
	return m.Update(msg)
}

func TestUpdaterTUIFlows(t *testing.T) {
	// 1. Up to date -> Close button quits
	svc := &fakeService{rel: Release{TagName: "v0.2.0", Name: "ufwi v0.2.0"}}
	m0 := New("v0.2.0", "", svc)
	var m tea.Model = m0
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = runCmd(m, m0.checkCmd())
	if m.(Model).state != stateUpToDate {
		t.Fatalf("state = %v, want stateUpToDate", m.(Model).state)
	}
	_, cmd := clickZone(t, m, m.(Model).closeID())
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("Close click did not quit")
	}

	// 2. Update available -> No button quits
	svcAvail := &fakeService{
		rel:  Release{TagName: "v0.3.0", Name: "ufwi v0.3.0 (Link)", Codename: "Link"},
		path: "/home/user/.local/bin/ufwi",
	}
	m1 := New("v0.2.0", "", svcAvail)
	m = m1
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = runCmd(m, m1.checkCmd())
	if m.(Model).state != stateAvailable {
		t.Fatalf("state = %v, want stateAvailable", m.(Model).state)
	}
	_, cmd = clickZone(t, m, m.(Model).noID())
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("No click did not quit")
	}

	// 3. Update available -> Yes button installs -> Done -> Close quits
	m = m1
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = runCmd(m, m1.checkCmd())
	m, cmd = clickZone(t, m, m.(Model).yesID())
	for i := 0; i < 6 && cmd != nil; i++ {
		m, cmd = runCmd(m, cmd)
	}
	if m.(Model).state != stateDone || m.(Model).installedPath != "/home/user/.local/bin/ufwi" {
		t.Fatalf("expected stateDone, got state=%v path=%q", m.(Model).state, m.(Model).installedPath)
	}
	if !strings.Contains(ansi.Strip(m.View()), "v0.3.0 (Link)") {
		t.Fatalf("done view missing version:\n%s", ansi.Strip(m.View()))
	}
	_, cmd = clickZone(t, m, m.(Model).closeID())
	if cmd == nil || cmd() != tea.Quit() {
		t.Fatal("Done Close click did not quit")
	}

	// 4. Keyboard "s" starts install immediately
	m = m1
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = runCmd(m, m1.checkCmd())
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	if m.(Model).state != stateInstalling || cmd == nil {
		t.Fatalf("expected stateInstalling on 's', got %v", m.(Model).state)
	}
	_, _ = m.(Model).quit()

	// 5. Error during check -> Retry click re-checks
	svcErr := &fakeService{err: errors.New("network down")}
	m2 := New("v0.2.0", "", svcErr)
	m = m2
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = runCmd(m, m2.checkCmd())
	if m.(Model).state != stateError {
		t.Fatalf("expected stateError, got %v", m.(Model).state)
	}
	svcErr.err = nil
	svcErr.rel = Release{TagName: "v0.2.0"}
	m, cmd = clickZone(t, m, m.(Model).retryID())
	m, _ = runCmd(m, cmd)
	if m.(Model).state != stateUpToDate {
		t.Fatalf("expected stateUpToDate after retry, got %v", m.(Model).state)
	}
}

func TestCheckCachedAndNewWithRelease(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "state", "update_check.json")
	svc := &fakeService{rel: Release{TagName: "v0.5.0", Name: "ufwi v0.5.0 (Link)", Codename: "Link"}}

	// 1. Cache miss queries service and writes cache
	rel, err := CheckCached(context.Background(), svc, cachePath, 24*time.Hour)
	if err != nil || rel.TagName != "v0.5.0" || svc.calls != 1 {
		t.Fatalf("miss: rel=%+v err=%v calls=%d", rel, err, svc.calls)
	}

	// 2. Cache hit avoids calling service
	rel2, err := CheckCached(context.Background(), svc, cachePath, 24*time.Hour)
	if err != nil || rel2.TagName != "v0.5.0" || svc.calls != 1 {
		t.Fatalf("hit: rel=%+v err=%v calls=%d", rel2, err, svc.calls)
	}

	// 3. Expired cache refreshes
	old := cachedCheck{CheckedAt: time.Now().Add(-48 * time.Hour), Release: rel}
	b, _ := json.Marshal(old)
	_ = os.WriteFile(cachePath, b, 0o600)
	rel3, err := CheckCached(context.Background(), svc, cachePath, 24*time.Hour)
	if err != nil || rel3.TagName != "v0.5.0" || svc.calls != 2 {
		t.Fatalf("expired: rel=%+v err=%v calls=%d", rel3, err, svc.calls)
	}

	// 4. NewWithRelease skips checking and reports Done() / Installed()
	svc.path = "/tmp/ufwi"
	m0 := NewWithRelease("v0.4.0", "Link", svc, rel)
	if m0.state != stateAvailable || m0.Init() != nil {
		t.Fatalf("NewWithRelease state=%v", m0.state)
	}
	var m tea.Model = m0
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, cmd := clickZone(t, m, m.(Model).yesID())
	for i := 0; i < 6 && cmd != nil; i++ {
		m, cmd = runCmd(m, cmd)
	}
	if !m.(Model).Installed() {
		t.Fatalf("expected Installed()=true, state=%v", m.(Model).state)
	}
	m, _ = clickZone(t, m, m.(Model).closeID())
	if !m.(Model).Done() {
		t.Fatal("expected Done()=true after Close")
	}
}

func TestUpdaterRetryRearmsSpinnerAndIgnoresStaleCheck(t *testing.T) {
	svc := &fakeService{err: errors.New("offline")}
	m0 := New("v0.2.0", "", svc)
	var m tea.Model = m0
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = runCmd(m, m0.checkCmd())
	if m.(Model).state != stateError || !m.(Model).errDuringCheck {
		t.Fatalf("expected stateError during check, got state=%v errDuringCheck=%v", m.(Model).state, m.(Model).errDuringCheck)
	}
	// Error during check must show the Retry hint.
	if scr := ansi.Strip(m.View()); !strings.Contains(scr, "R Retry") {
		t.Fatalf("error view missing Retry hint:\n%s", scr)
	}

	oldSeq := m.(Model).checkSeq
	svc.err = nil
	svc.rel = Release{TagName: "v0.3.0"}

	// Press 'r' to retry: must increment checkSeq and return a batch including spinTickCmd.
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	if m.(Model).state != stateChecking {
		t.Fatalf("expected stateChecking after retry, got %v", m.(Model).state)
	}
	if m.(Model).checkSeq != oldSeq+1 {
		t.Fatalf("checkSeq = %d, want %d", m.(Model).checkSeq, oldSeq+1)
	}
	if cmd == nil {
		t.Fatal("restartCheck returned nil cmd")
	}
	batch, ok := cmd().(tea.BatchMsg)
	if !ok || len(batch) < 2 {
		t.Fatalf("expected tea.BatchMsg with checkCmd + spinTickCmd, got %T (len=%d)", cmd(), len(batch))
	}

	// Verify spinner advances on spinTickMsg.
	m, tickCmd := m.Update(spinTickMsg{})
	if m.(Model).spinIdx != 1 || tickCmd == nil {
		t.Fatalf("spinner did not advance: spinIdx=%d tickCmd=%v", m.(Model).spinIdx, tickCmd)
	}

	// Stale checkDoneMsg from oldSeq must be ignored.
	m, _ = m.Update(checkDoneMsg{seq: oldSeq, err: errors.New("stale error")})
	if m.(Model).state != stateChecking {
		t.Fatalf("stale checkDoneMsg changed state to %v", m.(Model).state)
	}

	// Matching checkDoneMsg transitions to stateAvailable.
	m, _ = m.Update(checkDoneMsg{seq: m.(Model).checkSeq, rel: Release{TagName: "v0.3.0"}})
	if m.(Model).state != stateAvailable {
		t.Fatalf("current checkDoneMsg did not transition to stateAvailable, got %v", m.(Model).state)
	}
}
