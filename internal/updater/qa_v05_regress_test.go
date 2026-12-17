package updater

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/locales"
)

// Dev build: the popup explains that updates are disabled, performs no request
// and offers nothing to install.
func TestQAV05DevBuildDisablesUpdates(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer srv.Close()
	svc := qaService(srv, t.TempDir()+"/ufwi")
	for _, v := range []string{"dev", ""} {
		m := tea.Model(New(v, "", svc))
		if cmd := m.Init(); cmd != nil {
			m = qaDrive(m, cmd)
		}
		scr := qaScreen(m)
		if !strings.Contains(scr, "development build") || strings.Contains(scr, "Do you want") {
			t.Errorf("%q: wrong screen:\n%s", v, scr)
		}
		m, _ = qaKey(m, "y") // must not start an install
		if strings.Contains(qaScreen(m), "Downloading") {
			t.Errorf("%q: Y started an install on a dev build", v)
		}
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if !m.(Model).Done() {
			t.Errorf("%q: Enter did not close", v)
		}
	}
	if hits != 0 {
		t.Errorf("dev build made %d requests", hits)
	}
}

// Server-side failures give translated messages without raw URLs, in both languages.
func TestQAV05HTTPFailuresAreTranslated(t *testing.T) {
	t.Cleanup(func() { _ = i18n.Init(locales.FS, "", "en") })
	for _, lang := range []string{"en", "pt-BR"} {
		_ = i18n.Init(locales.FS, "", lang)
		for _, code := range []int{403, 429, 500, 503} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }))
			svc := qaService(srv, t.TempDir()+"/ufwi")
			m := tea.Model(New("v0.5.0", "", svc))
			m = qaDrive(m, m.Init())
			scr := qaScreen(m)
			srv.Close()
			if strings.Contains(scr, "http://") || strings.Contains(scr, "127.0.0.1") {
				t.Errorf("%s HTTP %d leaks the URL:\n%s", lang, code, scr)
			}
			if lang == "pt-BR" && (strings.Contains(scr, "GitHub is") || strings.Contains(scr, "Could not")) {
				t.Errorf("pt-BR HTTP %d shows English text:\n%s", code, scr)
			}
			if !strings.Contains(scr, "HTTP "+itoa(code)) && !strings.Contains(scr, "GitHub") {
				t.Errorf("%s HTTP %d: message does not mention the cause:\n%s", lang, code, scr)
			}
		}
	}
}

func itoa(n int) string {
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}
