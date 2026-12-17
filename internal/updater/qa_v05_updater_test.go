package updater

// QA v0.5: end-to-end updater flows against local httptest servers (never the
// real network): no connection, up to date, newer release, failures while
// downloading and installing.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

type qaRelease struct {
	tag     string
	archive []byte
	sums    string // overrides the checksums.txt body
	handler http.HandlerFunc
}

// qaServer serves the GitHub API and the release assets.
func qaServer(t *testing.T, r qaRelease) *httptest.Server {
	t.Helper()
	sum := sha256.Sum256(r.archive)
	if r.sums == "" {
		r.sums = fmt.Sprintf("%s  ufwi_linux_amd64.tar.gz\n", hex.EncodeToString(sum[:]))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.URL.Path == "/repos/robertocjunior/ufwi/releases/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": r.tag, "name": "ufwi " + r.tag + " (Link)", "html_url": "http://x/",
				"assets": []map[string]any{{"name": "ufwi_linux_amd64.tar.gz"}, {"name": "checksums.txt"}},
			})
		case strings.HasSuffix(req.URL.Path, "/checksums.txt"):
			_, _ = w.Write([]byte(r.sums))
		case strings.HasSuffix(req.URL.Path, "/ufwi_linux_amd64.tar.gz"):
			if r.handler != nil {
				r.handler(w, req)
				return
			}
			_, _ = w.Write(r.archive)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func qaService(srv *httptest.Server, target string) *GitHubService {
	s := &GitHubService{GOOS: "linux", GOARCH: "amd64", APIBase: srv.URL, ExecPath: func() (string, error) { return target, nil }}
	s.useTestServer(srv.URL + "/dl")
	return s
}

func qaArchive(t *testing.T, body string) []byte {
	return makeTarGz(t, []struct {
		name string
		body []byte
		link bool
	}{{name: "ufwi", body: elfBody(body)}})
}

// qaDrive runs the model's commands until it needs no more.
func qaDrive(m tea.Model, cmd tea.Cmd) tea.Model {
	for i := 0; cmd != nil && i < 200; i++ {
		m, cmd = runCmd(m, cmd)
	}
	return m
}

func qaScreen(m tea.Model) string { return ansi.Strip(m.View()) }

func qaKey(m tea.Model, k string) (tea.Model, tea.Cmd) {
	return m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
}

func qaNoLeftovers(t *testing.T, dir, tmp string) {
	t.Helper()
	for _, d := range []string{dir, tmp} {
		ents, _ := os.ReadDir(d)
		for _, e := range ents {
			if strings.Contains(e.Name(), "ufwi") && e.Name() != "ufwi" {
				t.Errorf("leftover file %s in %s", e.Name(), d)
			}
		}
	}
}

// Up to date: the popup says so and offers nothing to install.
func TestQAV05UpToDate(t *testing.T) {
	srv := qaServer(t, qaRelease{tag: "v0.5.0", archive: qaArchive(t, "same")})
	svc := qaService(srv, filepath.Join(t.TempDir(), "ufwi"))
	m := tea.Model(New("v0.5.0", "Link", svc))
	m = qaDrive(m, m.Init())
	scr := qaScreen(m)
	if !strings.Contains(scr, "already up to date") || strings.Contains(scr, "Do you want to download") {
		t.Errorf("up-to-date screen wrong:\n%s", scr)
	}
	// a newer build than the latest release is also "up to date"
	m = tea.Model(New("v0.6.0", "", svc))
	m = qaDrive(m, m.Init())
	if !strings.Contains(qaScreen(m), "already up to date") {
		t.Errorf("newer-than-latest build not reported as up to date:\n%s", qaScreen(m))
	}
}

// Newer release through the real service: Y installs, the binary is replaced
// with the new content and the executable bit is kept.
func TestQAV05NewerReleaseInstallsViaModel(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "ufwi")
	_ = os.WriteFile(target, []byte("old"), 0o755)
	srv := qaServer(t, qaRelease{tag: "v0.6.0", archive: qaArchive(t, "brand-new")})
	m := tea.Model(New("v0.5.0", "Link", qaService(srv, target)))
	m = qaDrive(m, m.Init())
	if scr := qaScreen(m); !strings.Contains(scr, "new version") || !strings.Contains(scr, "v0.6.0") {
		t.Fatalf("update not offered:\n%s", scr)
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatal("binary touched before confirming")
	}
	var cmd tea.Cmd
	m, cmd = qaKey(m, "y")
	m = qaDrive(m, cmd)
	scr := qaScreen(m)
	if !strings.Contains(scr, "Updated to v0.6.0") {
		t.Fatalf("no success message:\n%s", scr)
	}
	b, _ := os.ReadFile(target)
	if !strings.HasSuffix(string(b), "brand-new") {
		t.Errorf("binary not replaced: %q", b)
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("lost the executable bit: %v", fi.Mode())
	}
}

// Failure in the middle of the download (connection dropped): error shown, old
// binary byte-identical, no temp files left behind.
func TestQAV05DropMidDownloadKeepsOldBinary(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	dir := t.TempDir()
	target := filepath.Join(dir, "ufwi")
	_ = os.WriteFile(target, []byte("old-binary"), 0o755)
	archive := qaArchive(t, strings.Repeat("A", 200000))
	srv := qaServer(t, qaRelease{tag: "v0.6.0", archive: archive, handler: func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(archive)))
		_, _ = w.Write(archive[:len(archive)/2])
		w.(http.Flusher).Flush()
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close() // drop the connection half way through
	}})
	m := tea.Model(New("v0.5.0", "", qaService(srv, target)))
	m = qaDrive(m, m.Init())
	var cmd tea.Cmd
	m, cmd = qaKey(m, "y")
	m = qaDrive(m, cmd)
	if scr := qaScreen(m); !strings.Contains(scr, "Update failed") {
		t.Errorf("failure not reported:\n%s", scr)
	}
	if b, _ := os.ReadFile(target); string(b) != "old-binary" {
		t.Errorf("old binary modified: %q", b)
	}
	qaNoLeftovers(t, dir, tmp)
}

// Truncated archive whose checksum matches the truncated bytes is still not
// installable (corrupt gzip/tar): old binary stays.
func TestQAV05CorruptArchiveKeepsOldBinary(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	dir := t.TempDir()
	target := filepath.Join(dir, "ufwi")
	_ = os.WriteFile(target, []byte("old-binary"), 0o755)
	full := qaArchive(t, strings.Repeat("B", 100000))
	bad := full[:len(full)/2]
	srv := qaServer(t, qaRelease{tag: "v0.6.0", archive: bad})
	_, err := qaService(srv, target).DownloadAndInstall(context.Background(), Release{TagName: "v0.6.0"}, nil)
	if err == nil {
		t.Fatal("corrupt archive installed")
	}
	if b, _ := os.ReadFile(target); string(b) != "old-binary" {
		t.Errorf("old binary modified: %q", b)
	}
	qaNoLeftovers(t, dir, tmp)
}

// Esc while downloading cancels the transfer and leaves the old binary.
func TestQAV05CancelDuringDownload(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "ufwi")
	_ = os.WriteFile(target, []byte("old-binary"), 0o755)
	started := make(chan struct{})
	release := make(chan struct{})
	archive := qaArchive(t, "x")
	srv := qaServer(t, qaRelease{tag: "v0.6.0", archive: archive, handler: func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}})
	defer close(release)
	svc := qaService(srv, target)
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _, err := svc.DownloadAndInstall(ctx, Release{TagName: "v0.6.0"}, nil); done <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("download never started")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Error("canceled download reported success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the download")
	}
	if b, _ := os.ReadFile(target); string(b) != "old-binary" {
		t.Errorf("old binary modified: %q", b)
	}
}

// Install into a read-only directory (e.g. /usr/local/bin without sudo) fails
// cleanly and keeps the old binary.
func TestQAV05ReadOnlyInstallDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "ufwi")
	_ = os.WriteFile(target, []byte("old-binary"), 0o755)
	_ = os.Chmod(dir, 0o555)
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	srv := qaServer(t, qaRelease{tag: "v0.6.0", archive: qaArchive(t, "new")})
	_, err := qaService(srv, target).DownloadAndInstall(context.Background(), Release{TagName: "v0.6.0"}, nil)
	if err == nil {
		t.Fatal("install into a read-only dir succeeded")
	}
	if b, _ := os.ReadFile(target); string(b) != "old-binary" {
		t.Errorf("old binary modified: %q", b)
	}
}

// No network: the popup must show a clear, translated message. Today it prints
// the raw Go error (URL, "dial tcp", "connection refused") in English.
func TestQAV05NoNetworkMessageIsClear(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close() // nothing listens here: connection refused
	svc := &GitHubService{GOOS: "linux", GOARCH: "amd64", APIBase: "http://" + addr}
	svc.useTestServer("http://" + addr)
	m := tea.Model(New("v0.5.0", "", svc))
	m = qaDrive(m, m.Init())
	scr := qaScreen(m)
	if !strings.Contains(scr, "Update failed") || !strings.Contains(scr, "Retry") {
		t.Fatalf("error state missing:\n%s", scr)
	}
	for _, raw := range []string{"dial tcp", "connection refused", addr} {
		if strings.Contains(scr, raw) {
			t.Errorf("raw network error leaked to the UI (%q):\n%s", raw, scr)
		}
	}
}

// Even without the clear-message fix, a failed check must offer Retry and
// leave the app usable (Esc closes).
func TestQAV05NoNetworkOffersRetryAndCloses(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	_ = l.Close()
	svc := &GitHubService{GOOS: "linux", GOARCH: "amd64", APIBase: "http://" + addr}
	svc.useTestServer("http://" + addr)
	m := tea.Model(New("v0.5.0", "", svc))
	m = qaDrive(m, m.Init())
	scr := qaScreen(m)
	if !strings.Contains(scr, "Update failed") || !strings.Contains(scr, "Retry") {
		t.Fatalf("error state missing:\n%s", scr)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !m.(Model).Done() {
		t.Error("Esc did not close the error popup")
	}
}

func TestQAV05UpdaterLayoutBoundsNarrowAndShort(t *testing.T) {
	sizes := [][2]int{{20, 6}, {20, 10}, {30, 8}}
	states := []struct {
		name  string
		setup func(m Model) Model
	}{
		{"checking", func(m Model) Model { m.state = stateChecking; return m }},
		{"up_to_date", func(m Model) Model {
			m.state = stateUpToDate
			m.release = Release{TagName: "v0.5.0", Codename: "Link"}
			return m
		}},
		{"dev", func(m Model) Model { m.state = stateDev; return m }},
		{"available", func(m Model) Model {
			m.state = stateAvailable
			m.release = Release{TagName: "v0.6.0", Codename: "Link"}
			return m
		}},
		{"installing", func(m Model) Model {
			m.state = stateInstalling
			m.stage = StageDownloading
			m.release = Release{TagName: "v0.6.0", Codename: "Link"}
			return m
		}},
		{"done", func(m Model) Model {
			m.state = stateDone
			m.release = Release{TagName: "v0.6.0", Codename: "Link"}
			m.installedPath = "/usr/local/bin/ufwi"
			return m
		}},
		{"error_check", func(m Model) Model {
			m.state = stateError
			m.errDuringCheck = true
			m.err = fmt.Errorf("could not reach server because of a very long error description")
			return m
		}},
		{"error_install", func(m Model) Model {
			m.state = stateError
			m.errDuringCheck = false
			m.err = fmt.Errorf("permission denied writing to /usr/local/bin/ufwi")
			return m
		}},
	}

	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		for _, st := range states {
			m := st.setup(New("v0.5.0", "Link", &fakeService{}))
			tm, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			out := tm.View()
			lines := strings.Split(out, "\n")
			if len(lines) > h {
				t.Errorf("%dx%d %s: height=%d > %d\n%s", w, h, st.name, len(lines), h, ansi.Strip(out))
			}
			for i, line := range lines {
				if lw := ansi.StringWidth(line); lw > w {
					t.Errorf("%dx%d %s line %d: width=%d > %d (%q)", w, h, st.name, i, lw, w, ansi.Strip(line))
				}
			}
		}
	}
}
