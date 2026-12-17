//go:build unix

package i18n

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/robertocjunior/ufwi/locales"
)

func TestInitUserDirSkipsSymlinkFIFOAndOversized(t *testing.T) {
	t.Cleanup(func() {
		_ = Init(locales.FS, "", "en")
	})

	outside := t.TempDir()
	secretJSON := filepath.Join(outside, "secret.json")
	if err := os.WriteFile(secretJSON, []byte(`{"col.to":"SYMLINK_LEAK"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	userDir := t.TempDir()
	enDir := filepath.Join(userDir, "en")
	if err := os.MkdirAll(enDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// 1. Symlinked JSON file must be skipped.
	if err := os.Symlink(secretJSON, filepath.Join(enDir, "sym.json")); err != nil {
		t.Fatal(err)
	}

	// 2. Oversized JSON file must be skipped.
	oversized := `{"col.to":"OVERSIZED"` + strings.Repeat(" ", maxLocaleFileBytes+64) + `}`
	if err := os.WriteFile(filepath.Join(enDir, "big.json"), []byte(oversized), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. FIFO named *.json must be skipped without blocking.
	fifo := filepath.Join(enDir, "pipe.json")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}

	// 4. Symlinked language directory must be skipped.
	outsideLang := filepath.Join(outside, "fr")
	if err := os.MkdirAll(outsideLang, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsideLang, "a.json"), []byte(`{"col.to":"SYMDIR"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideLang, filepath.Join(userDir, "fr")); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- Init(locales.FS, userDir, "en")
	}()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Init returned unexpected error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Init blocked on FIFO in userDir")
	}

	if got := T("col.to"); got != "To" {
		t.Errorf("col.to = %q, want built-in %q (symlink/oversized must not apply)", got, "To")
	}
	for _, l := range Languages() {
		if l.Code == "fr" {
			t.Error("symlinked language directory 'fr' should not have been loaded")
		}
	}
}

func TestInitUserDirCapsMaxFiles(t *testing.T) {
	t.Cleanup(func() {
		_ = Init(locales.FS, "", "en")
	})

	userDir := t.TempDir()
	enDir := filepath.Join(userDir, "en")
	if err := os.MkdirAll(enDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxLocaleFiles+5; i++ {
		name := fmt.Sprintf("%03d.json", i)
		body := fmt.Sprintf(`{"custom.key_%03d":"val_%03d"}`, i, i)
		if err := os.WriteFile(filepath.Join(enDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := Init(locales.FS, userDir, "en"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if got := T("custom.key_000"); got != "val_000" {
		t.Errorf("first file should load, got %q", got)
	}
	lastKey := fmt.Sprintf("custom.key_%03d", maxLocaleFiles+4)
	if got := T(lastKey); got != lastKey {
		t.Errorf("file beyond maxLocaleFiles should not load, got %q", got)
	}
}
