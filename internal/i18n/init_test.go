package i18n

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/robertocjunior/ufwi/locales"
)

func TestInitWithUserOverridesAndAutoDetect(t *testing.T) {
	t.Cleanup(func() {
		_ = Init(locales.FS, "", "en")
	})

	userDir := t.TempDir()
	ptDir := filepath.Join(userDir, "pt-BR")
	if err := os.MkdirAll(ptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ptDir, "override.json"), []byte(`{"col.to":"Minhas Pastas"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "pt_BR.UTF-8")

	if err := Init(locales.FS, userDir, "auto"); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if got := Language(); got != "pt-BR" {
		t.Fatalf("Language() = %q, want pt-BR", got)
	}
	if got := T("col.to"); got != "Minhas Pastas" {
		t.Fatalf("user override did not apply: got %q", got)
	}

	langs := Languages()
	if len(langs) < 2 {
		t.Fatalf("expected at least 2 languages, got %+v", langs)
	}
	foundEN, foundPT := false, false
	for _, l := range langs {
		if l.Code == "en" {
			foundEN = true
		}
		if l.Code == "pt-BR" {
			foundPT = true
		}
	}
	if !foundEN || !foundPT {
		t.Fatalf("expected en and pt-BR in Languages(), got %+v", langs)
	}

	// Non-existent user directory falls back cleanly to built-in locales.
	if err := Init(locales.FS, filepath.Join(t.TempDir(), "missing"), "en"); err != nil {
		t.Fatalf("Init with missing userDir: %v", err)
	}
	if got := Language(); got != "en" {
		t.Fatalf("Language() = %q, want en", got)
	}
	if got := T("col.to"); got != "To" {
		t.Fatalf("expected built-in English col.to, got %q", got)
	}
}

func TestInitBrokenUserCatalogReturnsError(t *testing.T) {
	t.Cleanup(func() {
		_ = Init(locales.FS, "", "en")
	})

	userDir := t.TempDir()
	enDir := filepath.Join(userDir, "en")
	if err := os.MkdirAll(enDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(enDir, "broken.json"), []byte(`{not valid json`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Init(locales.FS, userDir, "en"); err == nil {
		t.Fatal("expected error for broken user catalog")
	}
}
