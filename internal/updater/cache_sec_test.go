//go:build unix

package updater

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// readCache must not follow a symlink nor block on a FIFO planted in place of
// the cache file.
func TestReadCacheRefusesSymlinkAndFIFO(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	b, _ := json.Marshal(cachedCheck{CheckedAt: time.Now(), Release: Release{TagName: "v9.9.9"}})
	if err := os.WriteFile(real, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := readCache(real); !ok {
		t.Fatal("regular cache file should be read")
	}

	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, ok := readCache(link); ok {
		t.Error("readCache followed a symlink")
	}

	fifo := filepath.Join(dir, "fifo.json")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	done := make(chan bool, 1)
	go func() { _, ok := readCache(fifo); done <- ok }()
	select {
	case ok := <-done:
		if ok {
			t.Error("readCache accepted a FIFO")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("readCache blocked on a FIFO")
	}
}

func TestReadCacheRejectsMaliciousTagAndClearsBadCodename(t *testing.T) {
	dir := t.TempDir()

	badTag := filepath.Join(dir, "bad_tag.json")
	b, _ := json.Marshal(cachedCheck{
		CheckedAt: time.Now().UTC(),
		Release:   Release{TagName: "v1.0.0\x1b]0;pwned\x07", Codename: "Link"},
	})
	if err := os.WriteFile(badTag, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := readCache(badTag); ok {
		t.Error("readCache accepted malicious TagName")
	}

	badCode := filepath.Join(dir, "bad_code.json")
	b2, _ := json.Marshal(cachedCheck{
		CheckedAt: time.Now().UTC(),
		Release:   Release{TagName: "v1.2.3", Codename: "Link\x1b]0;pwned\x07\u202e"},
	})
	if err := os.WriteFile(badCode, b2, 0o600); err != nil {
		t.Fatal(err)
	}
	c, ok := readCache(badCode)
	if !ok {
		t.Fatal("valid TagName with invalid Codename should still load with cleared Codename")
	}
	if c.Release.Codename != "" {
		t.Errorf("Codename was not cleared: %q", c.Release.Codename)
	}
}
