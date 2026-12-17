package updater

import (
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
)

func elfBody(extra string) []byte { return append(append([]byte{}, elfMagic...), []byte(extra)...) }

func TestValidateAssetURL(t *testing.T) {
	s := DefaultService("v0.5.0")
	s.GOOS, s.GOARCH = "linux", "amd64"
	base := "https://github.com/robertocjunior/ufwi/releases/download/"
	good := []string{
		base + "v0.5.0/ufwi_linux_amd64.tar.gz",
		base + "v1.2.3-rc.1/checksums.txt",
	}
	for _, u := range good {
		if err := s.validateAssetURL(u); err != nil {
			t.Errorf("%s rejected: %v", u, err)
		}
	}
	bad := []string{
		"https://github.com/attacker/ufwi/releases/download/v0.5.0/ufwi_linux_amd64.tar.gz",
		base + "0.5.0/ufwi_linux_amd64.tar.gz",
		base + "v0.5.0/other.tar.gz",
		base + "v0.5.0/ufwi_linux_arm64.tar.gz",
		base + "v0.5.0/ufwi_linux_amd64.tar.gz?x=1",
		base + "v0.5.0/../../../../x/ufwi_linux_amd64.tar.gz",
		base + "v0.5.0/sub/checksums.txt",
		"http://github.com/robertocjunior/ufwi/releases/download/v0.5.0/checksums.txt",
		"https://github.com:444/robertocjunior/ufwi/releases/download/v0.5.0/checksums.txt",
		"https://raw.githubusercontent.com/robertocjunior/ufwi/main/ufwi_linux_amd64.tar.gz",
		"https://objects.githubusercontent.com/x",
		"https://user@github.com/robertocjunior/ufwi/releases/download/v0.5.0/checksums.txt",
	}
	for _, u := range bad {
		if err := s.validateAssetURL(u); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
	for _, h := range []string{"raw.githubusercontent.com", "github-releases.githubusercontent.com", "evil.example.com"} {
		if err := s.validateRedirect("https://" + h + "/x"); err == nil {
			t.Errorf("redirect to %s accepted", h)
		}
	}
	if err := s.validateRedirect("http://objects.githubusercontent.com/x"); err == nil {
		t.Error("plain-HTTP redirect accepted")
	}
}

func TestDownloadIgnoresReleaseURLsAndRejectsBadTag(t *testing.T) {
	archive := makeTarGz(t, []struct {
		name string
		body []byte
		link bool
	}{{name: "ufwi", body: elfBody("x")}})
	sum := sha256.Sum256(archive)
	var evilHit bool
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { evilHit = true }))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dl/v0.3.0/ufwi_linux_amd64.tar.gz":
			_, _ = w.Write(archive)
		case "/dl/v0.3.0/checksums.txt":
			fmt.Fprintf(w, "%s  ufwi_linux_amd64.tar.gz\n", hex.EncodeToString(sum[:]))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	target := filepath.Join(t.TempDir(), "ufwi")
	_ = os.WriteFile(target, []byte("old"), 0o755)
	svc := &GitHubService{GOOS: "linux", GOARCH: "amd64", ExecPath: func() (string, error) { return target, nil }}
	svc.useTestServer(srv.URL + "/dl")

	_, err := svc.DownloadAndInstall(context.Background(), Release{
		TagName: "v0.3.0", AssetURL: evil.URL + "/a", ChecksumURL: evil.URL + "/c",
	}, nil)
	if err != nil || evilHit {
		t.Fatalf("err=%v evilHit=%v", err, evilHit)
	}
	for _, tag := range []string{"", "v1", "../v0.3.0", "v0.3.0/../x", "v0.3.0?a=b", "latest"} {
		if _, err := svc.DownloadAndInstall(context.Background(), Release{TagName: tag}, nil); err == nil {
			t.Errorf("tag %q accepted", tag)
		}
	}
}

func TestCheckLatestValidatesTagCodenameAndRateLimit(t *testing.T) {
	var payload map[string]any
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()
	svc := &GitHubService{Repo: "robertocjunior/ufwi", APIBase: srv.URL, GOOS: "linux", GOARCH: "arm64"}
	svc.useTestServer("https://example.invalid")
	assets := []map[string]any{{"name": "ufwi_linux_arm64.tar.gz"}, {"name": "checksums.txt"}}

	payload = map[string]any{"tag_name": "v1.0.0/../x", "name": "n", "assets": assets}
	if _, err := svc.CheckLatest(context.Background()); err == nil {
		t.Error("bad tag accepted")
	}
	payload = map[string]any{"tag_name": "v1.0.0", "name": "ufwi (Evil\x1b[31m)", "assets": assets}
	rel, err := svc.CheckLatest(context.Background())
	if err != nil || rel.Codename != "" {
		t.Fatalf("rel=%+v err=%v", rel, err)
	}
	if !strings.HasPrefix(rel.AssetURL, "https://example.invalid/v1.0.0/") {
		t.Errorf("asset URL not rebuilt: %s", rel.AssetURL)
	}
	status = http.StatusTooManyRequests
	_, err = svc.CheckLatest(context.Background())
	var h retryHinter
	if !errors.As(err, &h) || h.RetryDelay() != 120*time.Second {
		t.Fatalf("expected retry hint of 120s, got %v", err)
	}
}

func TestRetryDelay(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	h := http.Header{}
	if retryDelay(h, now) != 0 {
		t.Error("empty headers")
	}
	h.Set("Retry-After", "90")
	if retryDelay(h, now) != 90*time.Second {
		t.Error("Retry-After seconds")
	}
	h = http.Header{}
	h.Set("X-RateLimit-Remaining", "0")
	h.Set("X-RateLimit-Reset", fmt.Sprint(now.Add(10*time.Minute).Unix()))
	if retryDelay(h, now) != 10*time.Minute {
		t.Error("X-RateLimit-Reset")
	}
}

func TestInstallValidatesBinaryAndKeepsMode(t *testing.T) {
	mk := func(body []byte) string {
		p := filepath.Join(t.TempDir(), "a.tar.gz")
		_ = os.WriteFile(p, makeTarGz(t, []struct {
			name string
			body []byte
			link bool
		}{{name: "ufwi", body: body}}), 0o600)
		return p
	}
	target := filepath.Join(t.TempDir(), "ufwi")
	_ = os.WriteFile(target, []byte("old"), 0o700)
	_ = os.Chmod(target, 0o700)
	for name, body := range map[string][]byte{"empty": {}, "script": []byte("#!/bin/sh\n"), "short": {0x7f, 'E'}} {
		if err := installFromTarGz(mk(body), target); err == nil {
			t.Errorf("%s binary accepted", name)
		}
	}
	if b, _ := os.ReadFile(target); string(b) != "old" {
		t.Fatal("target modified by a rejected install")
	}
	if err := installFromTarGz(mk(elfBody("ok")), target); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(target)
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("mode = %v, want 0700 preserved", fi.Mode().Perm())
	}
	ents, _ := os.ReadDir(filepath.Dir(target))
	if len(ents) != 1 {
		t.Errorf("leftover temp files: %v", ents)
	}
}

func TestSemverPrecedenceAndStrictParsing(t *testing.T) {
	newer := [][2]string{
		{"v1.0.0-alpha", "v1.0.0-alpha.1"},
		{"v1.0.0-alpha.1", "v1.0.0-alpha.beta"},
		{"v1.0.0-alpha.beta", "v1.0.0-beta"},
		{"v1.0.0-beta", "v1.0.0-beta.2"},
		{"v1.0.0-beta.2", "v1.0.0-beta.11"},
		{"v1.0.0-beta.11", "v1.0.0-rc.1"},
		{"v1.0.0-rc.1", "v1.0.0"},
		{"v1.0.0-rc.2", "v1.0.0-rc.10"},
		{"v1.0.0-1", "v1.0.0-a"},
	}
	for _, c := range newer {
		if !IsNewer(c[0], c[1]) {
			t.Errorf("%s should be older than %s", c[0], c[1])
		}
		if IsNewer(c[1], c[0]) {
			t.Errorf("%s should not be newer than %s", c[0], c[1])
		}
	}
	if IsNewer("v1.0.0", "v1.1.0-rc.1") || IsNewer("dev", "v1.1.0-rc.1") {
		t.Error("pre-release offered to a stable/dev user")
	}
	if !IsNewer("v1.0.0-rc.1", "v1.1.0-rc.1") {
		t.Error("pre-release user should see newer pre-release")
	}
	for _, s := range []string{"v+1.2.3", "v1.+2.3", "v1.2.-3", "x1.2.3", "vv1.2.3", "1.2", "1.2.3.4", "01.2.3", "1.2.3-", "1.2.3-a..b", "1.2.3-01", "1.2.3-é", "1.2.3+", "v 1.2.3x", "99999999999.0.0"} {
		if _, _, _, _, ok := ParseSemver(s); ok {
			t.Errorf("ParseSemver(%q) accepted", s)
		}
	}
	if _, _, _, _, ok := ParseSemver("v1.2.3-rc.1+build.5"); !ok {
		t.Error("valid version rejected")
	}
}

func TestCacheOversizeAndNegative(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "c.json")
	svc := &fakeService{err: errors.New("offline")}

	// Oversized cache file is ignored.
	big := `{"checked_at":"` + time.Now().UTC().Format(time.RFC3339) + `","release":{"TagName":"v9.9.9"},"pad":"` + strings.Repeat("a", maxCacheBytes) + `"}`
	_ = os.WriteFile(p, []byte(big), 0o600)
	if rel, _ := CheckCached(context.Background(), svc, p, time.Hour); rel.TagName != "" || svc.calls != 1 {
		t.Fatalf("oversized cache trusted: %+v calls=%d", rel, svc.calls)
	}
	// The failure is recorded: the next call does not query.
	if _, err := CheckCached(context.Background(), svc, p, time.Hour); !errors.Is(err, ErrCheckBackedOff) || svc.calls != 1 {
		t.Fatalf("expected backoff, err=%v calls=%d", err, svc.calls)
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("state dir mode = %v, want 0700", fi.Mode().Perm())
	}
	// After the retry time, it queries again.
	old := cachedCheck{CheckedAt: time.Now().Add(-7 * time.Hour), Failed: true, RetryAfter: time.Now().Add(-time.Hour)}
	b, _ := json.Marshal(old)
	_ = os.WriteFile(p, b, 0o600)
	_, _ = CheckCached(context.Background(), svc, p, time.Hour)
	if svc.calls != 2 {
		t.Fatalf("calls=%d, want 2", svc.calls)
	}
	// A future-dated or over-long negative entry is not trusted.
	fut := cachedCheck{CheckedAt: time.Now().Add(1000 * time.Hour), Failed: true, RetryAfter: time.Now().Add(1001 * time.Hour)}
	b, _ = json.Marshal(fut)
	_ = os.WriteFile(p, b, 0o600)
	_, _ = CheckCached(context.Background(), svc, p, time.Hour)
	if svc.calls != 3 {
		t.Fatalf("future negative entry trusted, calls=%d", svc.calls)
	}
}

type hintErr struct{ d time.Duration }

func (e hintErr) Error() string             { return "limited" }
func (e hintErr) RetryDelay() time.Duration { return e.d }

func TestNegativeCacheHonorsRetryHint(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	svc := &fakeService{err: hintErr{10 * time.Minute}}
	_, _ = CheckCached(context.Background(), svc, p, time.Hour)
	c, ok := readCache(p)
	if !ok || !c.Failed {
		t.Fatal("negative entry not written")
	}
	if d := c.RetryAfter.Sub(c.CheckedAt); d != 10*time.Minute {
		t.Errorf("retry window = %v, want 10m", d)
	}
}

func TestNetworkErrorsAreTranslatedAndShort(t *testing.T) {
	ctx := context.Background()
	raw := errors.New(`Get "https://api.github.com/x": dial tcp 140.82.1.1:443: connect: connection refused`)
	msg := transportErr(ctx, raw).Error()
	for _, leak := range []string{"dial tcp", "api.github.com", "refused"} {
		if strings.Contains(msg, leak) {
			t.Errorf("raw error leaked: %q", msg)
		}
	}
	if msg != i18nT("update.err_network") {
		t.Errorf("msg = %q", msg)
	}
	if m := statusErr(429, http.Header{}).Error(); m != i18nT("update.err_rate_limited", "code", 429) {
		t.Errorf("429: %q", m)
	}
	if m := statusErr(503, http.Header{}).Error(); m != i18nT("update.err_server", "code", 503) {
		t.Errorf("503: %q", m)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if m := transportErr(cctx, raw).Error(); m != i18nT("update.err_canceled") {
		t.Errorf("canceled: %q", m)
	}
}

func TestDevBuildState(t *testing.T) {
	for _, v := range []string{"dev", "", "abc"} {
		if !IsDevBuild(v) {
			t.Errorf("%q not a dev build", v)
		}
		m := New(v, "", &fakeService{})
		if m.state != stateDev || m.Init() != nil {
			t.Errorf("%q: state=%v", v, m.state)
		}
	}
	if IsDevBuild("v0.5.0") || IsDevBuild("0.5.0-rc.1") {
		t.Error("release flagged as dev")
	}
}

func TestValidateRedirectRejectsPort(t *testing.T) {
	s := DefaultService("v0.5.0")
	if err := s.validateRedirect("https://objects.githubusercontent.com:8443/x"); err == nil {
		t.Error("redirect with a port accepted")
	}
	if err := s.validateRedirect("https://objects.githubusercontent.com/x"); err != nil {
		t.Errorf("plain redirect rejected: %v", err)
	}
}
