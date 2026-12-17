package i18n

import (
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/robertocjunior/ufwi/locales"
)

func testFS() fstest.MapFS {
	return fstest.MapFS{
		"en/a.json":    {Data: []byte(`{"meta.name":"English","hi":"Hello {name}","files":{"one":"{count} file","other":"{count} files"}}`)},
		"pt-BR/a.json": {Data: []byte(`{"meta.name":"Português","hi":"Olá {name}","files":{"one":"{count} arquivo","other":"{count} arquivos"}}`)},
	}
}

func TestTranslateAndFallback(t *testing.T) {
	c, err := Load(testFS(), fstest.MapFS{"pt-BR/b.json": {Data: []byte(`{"only.pt":"só pt"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	Use(c)
	SetLanguage("pt_BR")
	if got := T("hi", "name", "Ana"); got != "Olá Ana" {
		t.Errorf("T = %q", got)
	}
	if got := N("files", 1); got != "1 arquivo" {
		t.Errorf("N(1) = %q", got)
	}
	if got := N("files", 3); got != "3 arquivos" {
		t.Errorf("N(3) = %q", got)
	}
	SetLanguage("en")
	if got := T("only.pt"); got != "only.pt" {
		t.Errorf("missing key should fall back to the key, got %q", got)
	}
	if got := T("missing.key"); got != "missing.key" {
		t.Errorf("missing key: %q", got)
	}
	if got := SetLanguage("pt"); got != "pt-BR" {
		t.Errorf("base language match: %q", got)
	}
	if got := SetLanguage("xx-YY"); got != "en" {
		t.Errorf("unknown language: %q", got)
	}
}

func TestDetect(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		m    map[string]string
		want string
	}{
		{map[string]string{"LANG": "pt_BR.UTF-8"}, "pt-BR"},
		{map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "pt_BR.UTF-8"}, "en-US"},
		{map[string]string{"LANG": "C.UTF-8"}, ""},
		{map[string]string{}, ""},
	}
	for _, c := range cases {
		if got := Detect(env(c.m)); got != c.want {
			t.Errorf("%v → %q, want %q", c.m, got, c.want)
		}
	}
}

func TestBadCatalogs(t *testing.T) {
	if _, err := Load(fstest.MapFS{"pt-BR/a.json": {Data: []byte(`{}`)}}); err == nil {
		t.Error("catalog without English should fail")
	}
	if _, err := Load(fstest.MapFS{"en/a.json": {Data: []byte(`{"x": 1}`)}}); err == nil {
		t.Error("non-string value should fail")
	}
	if _, err := Load(fstest.MapFS{"en/a.json": {Data: []byte(`{bad`)}}); err == nil {
		t.Error("invalid JSON should fail")
	}
}

// Every shipped language must have exactly the English keys, with the same
// placeholders, so a translation can never break a message.
func TestShippedLocalesAreComplete(t *testing.T) {
	c, err := Load(locales.FS)
	if err != nil {
		t.Fatal(err)
	}
	en := c.Keys("en")
	for _, code := range c.Codes() {
		keys := c.Keys(code)
		if !reflect.DeepEqual(keys, en) {
			t.Errorf("%s: keys differ from en\n missing: %v\n extra: %v", code, diff(en, keys), diff(keys, en))
			continue
		}
		for _, k := range en {
			if p, q := c.Placeholders("en", k), c.Placeholders(code, k); !reflect.DeepEqual(p, q) {
				t.Errorf("%s: %q placeholders %v, en has %v", code, k, q, p)
			}
		}
	}
}

func diff(a, b []string) []string {
	in := map[string]bool{}
	for _, x := range b {
		in[x] = true
	}
	var out []string
	for _, x := range a {
		if !in[x] {
			out = append(out, x)
		}
	}
	return out
}
