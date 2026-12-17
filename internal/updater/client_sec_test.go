package updater

import (
	"net/http"
	"net/url"
	"testing"
)

func TestValidateAPIURLAndDefaultClientRedirects(t *testing.T) {
	svc := &GitHubService{}

	if err := svc.validateAPIURL("https://api.github.com/repos/robertocjunior/ufwi/releases/latest"); err != nil {
		t.Fatalf("expected canonical GitHub API URL accepted, got %v", err)
	}
	for _, bad := range []string{
		"http://api.github.com/repos/robertocjunior/ufwi/releases/latest",
		"https://evil.example/repos/robertocjunior/ufwi/releases/latest",
		"https://user@api.github.com/repos/robertocjunior/ufwi/releases/latest",
		"https://api.github.com:8443/repos/robertocjunior/ufwi/releases/latest",
	} {
		if err := svc.validateAPIURL(bad); err == nil {
			t.Errorf("expected validateAPIURL to reject %q", bad)
		}
	}

	c := svc.client()
	if c == nil || c.CheckRedirect == nil {
		t.Fatal("expected default http.Client with CheckRedirect policy")
	}

	reqTo := func(raw string) *http.Request {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Request{URL: u}
	}

	// Trusted GitHub release CDN redirect allowed.
	if err := c.CheckRedirect(reqTo("https://objects.githubusercontent.com/some/asset"), make([]*http.Request, 1)); err != nil {
		t.Errorf("expected trusted GitHub CDN redirect allowed, got %v", err)
	}
	// Untrusted host or HTTP downgrade rejected.
	if err := c.CheckRedirect(reqTo("https://attacker.example/asset"), make([]*http.Request, 1)); err == nil {
		t.Error("expected untrusted redirect host rejected")
	}
	if err := c.CheckRedirect(reqTo("http://objects.githubusercontent.com/some/asset"), make([]*http.Request, 1)); err == nil {
		t.Error("expected HTTP downgrade redirect rejected")
	}
	// Redirect limit enforced.
	if err := c.CheckRedirect(reqTo("https://objects.githubusercontent.com/some/asset"), make([]*http.Request, maxRedirects)); err == nil {
		t.Error("expected redirect count >= maxRedirects rejected")
	}
}
