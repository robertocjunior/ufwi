package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/robertocjunior/ufwi/internal/i18n"
)

// Stage identifies the current phase of DownloadAndInstall.
type Stage string

const (
	StageDownloading Stage = "downloading"
	StageVerifying   Stage = "verifying"
	StageInstalling  Stage = "installing"
)

// Release describes a published GitHub release for the current platform.
type Release struct {
	TagName     string
	Name        string
	Codename    string
	AssetName   string
	AssetURL    string
	ChecksumURL string
	HTMLURL     string
}

// Service checks for updates and installs a selected release.
type Service interface {
	CheckLatest(ctx context.Context) (Release, error)
	DownloadAndInstall(ctx context.Context, rel Release, onStage func(Stage)) (string, error)
}

// GitHubService implements Service against GitHub Releases.
type GitHubService struct {
	Repo      string
	APIBase   string
	UserAgent string
	GOOS      string
	GOARCH    string
	ExecPath  func() (string, error)

	// Test-only seams (set from _test.go files); never exported.
	httpClient   *http.Client
	insecure     bool   // skip the HTTPS/host checks (httptest servers)
	downloadBase string // overrides https://github.com/<Repo>/releases/download
}

const (
	defaultRepo      = "robertocjunior/ufwi"
	defaultAPIBase   = "https://api.github.com"
	maxAPIBytes      = 2 << 20
	maxChecksumBytes = 1 << 20
	maxArchiveBytes  = 100 << 20
	maxRedirects     = 5

	checkTimeout    = 30 * time.Second // API request and checksums.txt, end to end
	downloadTimeout = 10 * time.Minute // archive download ceiling
	dialTimeout     = 10 * time.Second
	headerTimeout   = 30 * time.Second
)

var (
	tagRe      = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)
	codenameRe = regexp.MustCompile(`^[A-Za-z0-9 ._-]{0,40}$`)
)

// redirectHosts are the only hosts a request may be redirected to. The CDN
// hosts serve release assets and are never accepted as initial URLs.
var redirectHosts = map[string]bool{
	"api.github.com":                       true,
	"github.com":                           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
}

// DefaultService returns a GitHubService configured for the running platform.
func DefaultService(currentVersion string) *GitHubService {
	ua := "ufwi/" + strings.TrimSpace(currentVersion)
	if currentVersion == "" {
		ua = "ufwi/dev"
	}
	return &GitHubService{
		Repo:      defaultRepo,
		APIBase:   defaultAPIBase,
		UserAgent: ua,
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		ExecPath:  os.Executable,
	}
}

type transErr struct{ msg string }

func (e transErr) Error() string { return e.msg }

func (s *GitHubService) client() *http.Client {
	if s.httpClient != nil {
		return s.httpClient
	}
	return &http.Client{
		// No overall Timeout: each phase has its own (dial, TLS, response
		// headers) and callers bound the whole exchange with a context.
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: dialTimeout}).DialContext,
			TLSHandshakeTimeout:   dialTimeout,
			ResponseHeaderTimeout: headerTimeout,
			ForceAttemptHTTP2:     true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			return s.validateRedirect(req.URL.String())
		},
	}
}

func untrusted(raw string) error {
	return transErr{i18n.T("update.err_untrusted_url", "url", raw)}
}

// validateRedirect accepts only HTTPS redirects to GitHub hosts.
func (s *GitHubService) validateRedirect(raw string) error {
	if s.insecure {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !redirectHosts[strings.ToLower(u.Hostname())] {
		return untrusted(raw)
	}
	return nil
}

// validateAPIURL accepts only https://api.github.com/... for the release query.
func (s *GitHubService) validateAPIURL(raw string) error {
	if s.insecure {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || strings.ToLower(u.Hostname()) != "api.github.com" {
		return untrusted(raw)
	}
	return nil
}

func (s *GitHubService) repo() string {
	if s.Repo != "" {
		return s.Repo
	}
	return defaultRepo
}

// assetURL builds the canonical download URL of a release asset.
func (s *GitHubService) assetURL(tag, name string) string {
	base := s.downloadBase
	if base == "" {
		base = "https://github.com/" + s.repo() + "/releases/download"
	}
	return base + "/" + tag + "/" + name
}

// validateAssetURL accepts only
// https://github.com/<repo>/releases/download/<tag>/<asset> where <asset> is
// the platform archive or checksums.txt.
func (s *GitHubService) validateAssetURL(raw string) error {
	if s.insecure {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" ||
		strings.ToLower(u.Hostname()) != "github.com" || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
		return untrusted(raw)
	}
	want := "/" + s.repo() + "/releases/download/"
	if !strings.HasPrefix(u.Path, want) {
		return untrusted(raw)
	}
	parts := strings.Split(strings.TrimPrefix(u.Path, want), "/")
	if len(parts) != 2 || !tagRe.MatchString(parts[0]) {
		return untrusted(raw)
	}
	archive, aerr := s.assetName()
	if parts[1] != "checksums.txt" && (aerr != nil || parts[1] != archive) {
		return untrusted(raw)
	}
	return nil
}

// transportErr turns a low-level failure (DNS, refused connection, TLS, timeout,
// bad JSON) into a short translated message; the raw Go error, which contains
// URLs and addresses, is never shown. Errors that are already translated pass
// through unchanged.
func transportErr(ctx context.Context, err error) error {
	var te transErr
	if errors.As(err, &te) {
		return te
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return transErr{i18n.T("update.err_canceled")}
	}
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	if errors.As(err, &syn) || errors.As(err, &typ) || errors.Is(err, io.ErrUnexpectedEOF) {
		return transErr{i18n.T("update.err_bad_response")}
	}
	return transErr{i18n.T("update.err_network")}
}

// statusErr maps a non-200 response to a translated message carrying the
// server's retry hint.
func statusErr(code int, h http.Header) error {
	key := "update.err_http"
	switch {
	case code == http.StatusForbidden || code == http.StatusTooManyRequests:
		key = "update.err_rate_limited"
	case code >= 500:
		key = "update.err_server"
	}
	return httpStatusErr{
		transErr: transErr{i18n.T(key, "code", code)},
		delay:    retryDelay(h, time.Now()),
	}
}

// httpStatusErr is a non-200 response; it carries the server retry hint.
type httpStatusErr struct {
	transErr
	delay time.Duration
}

// RetryDelay returns how long the server asked clients to wait (0 if unknown).
func (e httpStatusErr) RetryDelay() time.Duration { return e.delay }

// retryDelay derives a wait from Retry-After (seconds or HTTP date) or, for a
// rate-limited response, X-RateLimit-Reset (Unix time).
func retryDelay(h http.Header, now time.Time) time.Duration {
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return time.Duration(min(n, int64(maxBackoff/time.Second))) * time.Second
		}
		if t, err := http.ParseTime(v); err == nil && t.After(now) {
			return t.Sub(now)
		}
	}
	if h.Get("X-RateLimit-Remaining") == "0" {
		if n, err := strconv.ParseInt(strings.TrimSpace(h.Get("X-RateLimit-Reset")), 10, 64); err == nil {
			if t := time.Unix(n, 0); t.After(now) {
				return t.Sub(now)
			}
		}
	}
	return 0
}

func (s *GitHubService) assetName() (string, error) {
	if s.GOOS != "linux" || (s.GOARCH != "amd64" && s.GOARCH != "arm64") {
		return "", transErr{i18n.T("update.err_unsupported_platform", "os", s.GOOS, "arch", s.GOARCH)}
	}
	return fmt.Sprintf("ufwi_linux_%s.tar.gz", s.GOARCH), nil
}

// CheckLatest queries GitHub for the latest release and locates the matching
// platform archive and checksums.txt.
func (s *GitHubService) CheckLatest(ctx context.Context) (Release, error) {
	asset, err := s.assetName()
	if err != nil {
		return Release{}, err
	}
	endpoint := strings.TrimRight(s.APIBase, "/") + "/repos/" + s.repo() + "/releases/latest"
	if err := s.validateAPIURL(endpoint); err != nil {
		return Release{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if s.UserAgent != "" {
		req.Header.Set("User-Agent", s.UserAgent)
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return Release{}, transportErr(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, statusErr(resp.StatusCode, resp.Header)
	}

	var payload struct {
		TagName string `json:"tag_name"`
		Name    string `json:"name"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAPIBytes)).Decode(&payload); err != nil {
		return Release{}, transportErr(ctx, err)
	}

	if !tagRe.MatchString(payload.TagName) {
		return Release{}, transErr{i18n.T("update.err_bad_tag", "tag", payload.TagName)}
	}
	codename := ExtractCodename(payload.Name)
	if !codenameRe.MatchString(codename) {
		codename = ""
	}
	// The API's download URLs are not trusted: only the asset names are used
	// and the URLs are rebuilt from the validated tag.
	rel := Release{
		TagName:   payload.TagName,
		Name:      payload.Name,
		Codename:  codename,
		AssetName: asset,
		HTMLURL:   payload.HTMLURL,
	}
	var haveAsset, haveSums bool
	for _, a := range payload.Assets {
		switch a.Name {
		case asset:
			haveAsset = true
		case "checksums.txt":
			haveSums = true
		}
	}
	if !haveAsset {
		return Release{}, transErr{i18n.T("update.err_missing_asset", "version", rel.TagName, "asset", asset)}
	}
	if !haveSums {
		return Release{}, transErr{i18n.T("update.err_missing_asset", "version", rel.TagName, "asset", "checksums.txt")}
	}
	rel.AssetURL = s.assetURL(rel.TagName, asset)
	rel.ChecksumURL = s.assetURL(rel.TagName, "checksums.txt")
	return rel, nil
}

// DownloadAndInstall downloads rel, verifies its SHA-256 against checksums.txt,
// and atomically replaces the current executable. The download URLs are rebuilt
// from the tag and the platform asset name; rel.AssetURL and rel.ChecksumURL
// (possibly from a cache file) are not trusted.
func (s *GitHubService) DownloadAndInstall(ctx context.Context, rel Release, onStage func(Stage)) (string, error) {
	notify := func(st Stage) {
		if onStage != nil {
			onStage(st)
		}
	}
	asset, err := s.assetName()
	if err != nil {
		return "", err
	}
	if !tagRe.MatchString(rel.TagName) {
		return "", transErr{i18n.T("update.err_bad_tag", "tag", rel.TagName)}
	}
	assetURL := s.assetURL(rel.TagName, asset)
	sumsURL := s.assetURL(rel.TagName, "checksums.txt")
	for _, u := range []string{assetURL, sumsURL} {
		if err := s.validateAssetURL(u); err != nil {
			return "", err
		}
	}

	notify(StageDownloading)
	sumCtx, cancelSums := context.WithTimeout(ctx, checkTimeout)
	checksumData, err := s.fetchBytes(sumCtx, sumsURL, maxChecksumBytes)
	cancelSums()
	if err != nil {
		return "", err
	}
	expectedHex, ok := findChecksum(string(checksumData), asset)
	if !ok {
		return "", transErr{i18n.T("update.err_missing_checksum", "asset", asset)}
	}

	dlCtx, cancelDl := context.WithTimeout(ctx, downloadTimeout)
	defer cancelDl()
	f, actualHex, err := s.fetchTempFile(dlCtx, assetURL, maxArchiveBytes)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()

	notify(StageVerifying)
	if subtle.ConstantTimeCompare([]byte(actualHex), []byte(expectedHex)) != 1 {
		return "", transErr{i18n.T("update.err_checksum_mismatch")}
	}

	notify(StageInstalling)
	execFn := s.ExecPath
	if execFn == nil {
		execFn = os.Executable
	}
	target, err := execFn()
	if err != nil {
		return "", err
	}
	// Extract from the very file that was hashed (no re-open by path).
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if err := installFromReader(f, target); err != nil {
		return "", err
	}
	return target, nil
}

func (s *GitHubService) get(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if s.UserAgent != "" {
		req.Header.Set("User-Agent", s.UserAgent)
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, transportErr(ctx, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, statusErr(resp.StatusCode, resp.Header)
	}
	return resp, nil
}

func (s *GitHubService) fetchBytes(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	if err := s.validateAssetURL(rawURL); err != nil {
		return nil, err
	}
	resp, err := s.get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, transportErr(ctx, err)
	}
	if int64(len(data)) > limit {
		return nil, transErr{i18n.T("update.err_bad_response")}
	}
	return data, nil
}

// fetchTempFile downloads rawURL into a private temp file, hashing the bytes
// while they are written. The returned file is open for reading; the caller
// closes and removes it.
func (s *GitHubService) fetchTempFile(ctx context.Context, rawURL string, limit int64) (*os.File, string, error) {
	if err := s.validateAssetURL(rawURL); err != nil {
		return nil, "", err
	}
	resp, err := s.get(ctx, rawURL)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	f, err := os.CreateTemp("", "ufwi-update-*.tar.gz")
	if err != nil {
		return nil, "", err
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()
	var h hash.Hash = sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", transportErr(ctx, err)
	}
	if n > limit {
		return nil, "", transErr{i18n.T("update.err_bad_response")}
	}
	ok = true
	return f, hex.EncodeToString(h.Sum(nil)), nil
}

func findChecksum(content, filename string) (string, bool) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == filename {
			sum := strings.ToLower(fields[0])
			if len(sum) == 64 {
				return sum, true
			}
		}
	}
	return "", false
}

// installFromTarGz extracts the ufwi binary of the archive at archivePath over
// target (see installFromReader).
func installFromTarGz(archivePath, target string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	return installFromReader(f, target)
}

var elfMagic = []byte{0x7f, 'E', 'L', 'F'}

// installFromReader extracts the "ufwi" regular file from a tar.gz stream into
// a temp file next to target, validates it (non-empty, ELF magic), keeps the
// permission bits of the existing target, and atomically renames it over
// target, fsyncing the directory afterwards.
func installFromReader(r io.Reader, target string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Clean(hdr.Name) != "ufwi" {
			continue
		}
		return writeBinary(tr, target)
	}
	return transErr{i18n.T("update.err_missing_binary")}
}

func writeBinary(src io.Reader, target string) (err error) {
	mode := os.FileMode(0o755)
	if fi, serr := os.Stat(target); serr == nil {
		mode = fi.Mode().Perm()
	}
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".ufwi-update-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		if err != nil {
			_ = os.Remove(tmpPath)
		}
	}()
	magic := make([]byte, len(elfMagic))
	if _, rerr := io.ReadFull(src, magic); rerr != nil || !bytes.Equal(magic, elfMagic) {
		return transErr{i18n.T("update.err_invalid_binary")}
	}
	if _, err = tmp.Write(magic); err != nil {
		return err
	}
	n, err := io.Copy(tmp, io.LimitReader(src, maxArchiveBytes+1))
	if err != nil {
		return err
	}
	if n+int64(len(magic)) > maxArchiveBytes {
		return errors.New("binary too large")
	}
	if err = tmp.Chmod(mode); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmpPath, target); err != nil {
		return err
	}
	// Persist the rename; failure here does not undo the install.
	if d, derr := os.Open(dir); derr == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
