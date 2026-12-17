package updater

import "github.com/robertocjunior/ufwi/internal/i18n"

// useTestServer points the service at a plain-HTTP test server: the HTTPS and
// host checks are skipped and release assets are fetched from base/<tag>/<asset>.
func (s *GitHubService) useTestServer(base string) {
	s.insecure = true
	s.downloadBase = base
}

func i18nT(key string, kv ...any) string { return i18n.T(key, kv...) }
