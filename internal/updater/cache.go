package updater

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	// maxCacheBytes bounds how much of the cache file is read.
	maxCacheBytes = 64 << 10
	// defaultBackoff is how long a failed check suppresses new queries.
	defaultBackoff = 6 * time.Hour
	// minBackoff and maxBackoff clamp server-provided retry hints.
	minBackoff = time.Minute
	maxBackoff = 24 * time.Hour
)

// ErrCheckBackedOff is returned by CheckCached while a recent failed check
// suppresses new network queries.
var ErrCheckBackedOff = errors.New("update check skipped: recent check failed")

type cachedCheck struct {
	CheckedAt time.Time `json:"checked_at"`
	Release   Release   `json:"release"`
	// Failed marks a negative entry: the last check failed and no query is made
	// before RetryAfter.
	Failed     bool      `json:"failed,omitempty"`
	RetryAfter time.Time `json:"retry_after,omitempty"`
}

// retryHinter is implemented by errors that carry a server retry hint
// (Retry-After / X-RateLimit-Reset).
type retryHinter interface{ RetryDelay() time.Duration }

func readCache(path string) (cachedCheck, bool) {
	f, err := openCacheFile(path)
	if err != nil {
		return cachedCheck{}, false
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return cachedCheck{}, false
	}
	b, err := io.ReadAll(io.LimitReader(f, maxCacheBytes+1))
	if err != nil || len(b) > maxCacheBytes {
		return cachedCheck{}, false
	}
	var c cachedCheck
	if json.Unmarshal(b, &c) != nil {
		return cachedCheck{}, false
	}
	if c.Release.TagName != "" && !tagRe.MatchString(c.Release.TagName) {
		return cachedCheck{}, false
	}
	if !codenameRe.MatchString(c.Release.Codename) {
		c.Release.Codename = ""
	}
	return c, true
}

// CheckCached returns the latest release, reusing cachePath when it is fresher
// than ttl. A failed check is also recorded (negative cache) so an offline or
// rate-limited machine does not query on every start. Errors reading or
// writing the cache are ignored.
func CheckCached(ctx context.Context, svc Service, cachePath string, ttl time.Duration) (Release, error) {
	if cachePath != "" && ttl > 0 {
		if c, ok := readCache(cachePath); ok {
			now := time.Now()
			d := now.Sub(c.CheckedAt)
			switch {
			case c.Failed:
				// Valid only while the check is not from the future and the retry
				// time is within the maximum backoff of the check time.
				if d >= 0 && now.Before(c.RetryAfter) && c.RetryAfter.Sub(c.CheckedAt) <= maxBackoff {
					return Release{}, ErrCheckBackedOff
				}
			case c.Release.TagName != "" && d >= 0 && d < ttl:
				return c.Release, nil
			}
		}
	}
	rel, err := svc.CheckLatest(ctx)
	if err != nil {
		if cachePath != "" && ttl > 0 && !errors.Is(ctx.Err(), context.Canceled) {
			wait := defaultBackoff
			var h retryHinter
			if errors.As(err, &h) && h.RetryDelay() > 0 {
				wait = min(max(h.RetryDelay(), minBackoff), maxBackoff)
			}
			now := time.Now().UTC()
			if data, merr := json.Marshal(cachedCheck{CheckedAt: now, Failed: true, RetryAfter: now.Add(wait)}); merr == nil {
				_ = writeCacheAtomic(cachePath, append(data, '\n'))
			}
		}
		return Release{}, err
	}
	if cachePath != "" && rel.TagName != "" {
		if data, err := json.Marshal(cachedCheck{CheckedAt: time.Now().UTC(), Release: rel}); err == nil {
			_ = writeCacheAtomic(cachePath, append(data, '\n'))
		}
	}
	return rel, nil
}

func writeCacheAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() && fi.Mode().Perm()&0o077 != 0 {
		_ = os.Chmod(dir, 0o700)
	}
	tmp, err := os.CreateTemp(dir, ".ufwi-upd-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
