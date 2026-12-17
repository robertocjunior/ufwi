// Package i18n loads the translation catalogs and translates UI strings.
//
// Catalogs are flat JSON objects mapping a key to either a string or a plural
// object:
//
//	{
//	  "menu.open": "Open",
//	  "status.items_deleted": {"one": "{count} item deleted", "other": "{count} items deleted"}
//	}
//
// Placeholders use the {name} syntax. Lookups fall back to English and then to
// the key itself, so a missing translation never breaks the interface.
package i18n

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/robertocjunior/ufwi/locales"
)

// Fallback is the language used when a key is missing in the current one.
const Fallback = "en"

const (
	// maxLocaleFileBytes caps how large a single user locale JSON file may be.
	maxLocaleFileBytes = 256 << 10
	// maxLocaleFiles caps the total number of user locale JSON files loaded.
	maxLocaleFiles = 64
)

type entry struct {
	text   string
	plural map[string]string // "zero", "one", "other"
}

// Catalog is a set of languages, each a map of key → entry.
type Catalog struct {
	langs map[string]map[string]entry
}

var (
	mu      sync.RWMutex
	current = &Catalog{langs: map[string]map[string]entry{}}
	lang    = Fallback
)

// The built-in catalogs are loaded at startup in English, so the interface (and
// every test) works even if Init is never called.
func init() {
	if c, err := Load(locales.FS); err == nil {
		Use(c)
	}
}

// Load reads every <lang>/*.json file from each fsys, in order; later sources
// override earlier ones key by key (so user files can patch built-in ones).
func Load(sources ...fs.FS) (*Catalog, error) {
	c := &Catalog{langs: map[string]map[string]entry{}}
	for _, fsys := range sources {
		if fsys == nil {
			continue
		}
		files, err := fs.Glob(fsys, "*/*.json")
		if err != nil {
			return nil, err
		}
		sort.Strings(files)
		for _, f := range files {
			code := path.Dir(f)
			if !validCode(code) {
				continue
			}
			b, err := fs.ReadFile(fsys, f)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f, err)
			}
			if err := mergeJSON(c, code, f, b); err != nil {
				return nil, err
			}
		}
	}
	if _, ok := c.langs[Fallback]; !ok {
		return nil, fmt.Errorf("i18n: missing %q catalog", Fallback)
	}
	return c, nil
}

func mergeJSON(c *Catalog, code, label string, b []byte) error {
	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &raw); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	m := c.langs[code]
	if m == nil {
		m = map[string]entry{}
		c.langs[code] = m
	}
	for k, v := range raw {
		var s string
		if json.Unmarshal(v, &s) == nil {
			m[k] = entry{text: s}
			continue
		}
		var p map[string]string
		if err := json.Unmarshal(v, &p); err != nil || p["other"] == "" {
			return fmt.Errorf("%s: key %q must be a string or an object with \"other\"", label, k)
		}
		m[k] = entry{plural: p}
	}
	return nil
}

// loadUserDir merges regular <userDir>/<lang>/*.json files into c without
// following symlinks, without blocking on FIFOs, and within size/count caps.
func loadUserDir(c *Catalog, userDir string) error {
	fi, err := os.Lstat(userDir)
	if err != nil || !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
		return nil
	}
	langDirs, err := os.ReadDir(userDir)
	if err != nil {
		return nil
	}
	loaded := 0
	for _, de := range langDirs {
		if de.Type()&fs.ModeSymlink != 0 || !de.IsDir() {
			continue
		}
		code := de.Name()
		if !validCode(code) {
			continue
		}
		langPath := filepath.Join(userDir, code)
		files, err := os.ReadDir(langPath)
		if err != nil {
			continue
		}
		for _, fe := range files {
			if fe.Type()&fs.ModeSymlink != 0 || fe.IsDir() || !strings.HasSuffix(fe.Name(), ".json") {
				continue
			}
			if loaded >= maxLocaleFiles {
				return nil
			}
			full := filepath.Join(langPath, fe.Name())
			b, err := readRegularFile(full, maxLocaleFileBytes)
			if err != nil {
				if errors.Is(err, errNotRegular) || errors.Is(err, errFileTooLarge) || errors.Is(err, os.ErrNotExist) {
					continue
				}
				return fmt.Errorf("%s/%s: %w", code, fe.Name(), err)
			}
			loaded++
			if err := mergeJSON(c, code, code+"/"+fe.Name(), b); err != nil {
				return err
			}
		}
	}
	return nil
}

// validCode accepts language tags such as "en", "pt-BR", "zh-Hant".
func validCode(code string) bool {
	if code == "" || len(code) > 16 {
		return false
	}
	for _, r := range code {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// Use installs c as the active catalog.
func Use(c *Catalog) {
	mu.Lock()
	defer mu.Unlock()
	current = c
	if _, ok := c.langs[lang]; !ok {
		lang = Fallback
	}
}

// Init loads the built-in catalogs plus the optional user directory and
// selects language (a code, or "" / "auto" for the environment's language).
func Init(builtin fs.FS, userDir string, language string) error {
	c, err := Load(builtin)
	if err != nil {
		return err
	}
	if userDir != "" {
		if err := loadUserDir(c, userDir); err != nil {
			return err
		}
	}
	Use(c)
	if language == "" || language == "auto" {
		language = Detect(os.Getenv)
	}
	SetLanguage(language)
	return nil
}

// SetLanguage selects code (or its base language, e.g. "pt" → "pt-BR");
// unknown codes select the fallback. Returns the code in use.
func SetLanguage(code string) string {
	mu.Lock()
	defer mu.Unlock()
	lang = current.match(code)
	return lang
}

// Language returns the code in use.
func Language() string {
	mu.RLock()
	defer mu.RUnlock()
	return lang
}

// match finds the best available language for code.
func (c *Catalog) match(code string) string {
	if _, ok := c.langs[code]; ok {
		return code
	}
	base := strings.ToLower(strings.SplitN(strings.ReplaceAll(code, "_", "-"), "-", 2)[0])
	var cands []string
	for k := range c.langs {
		if strings.EqualFold(k, code) {
			return k
		}
		if strings.ToLower(strings.SplitN(k, "-", 2)[0]) == base {
			cands = append(cands, k)
		}
	}
	if len(cands) > 0 {
		sort.Strings(cands)
		return cands[0]
	}
	return Fallback
}

// Detect reads the language from LC_ALL, LC_MESSAGES or LANG (e.g.
// "pt_BR.UTF-8" → "pt-BR"). Returns "" when nothing useful is set.
func Detect(getenv func(string) string) string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := getenv(k)
		if v == "" || v == "C" || v == "POSIX" || strings.HasPrefix(v, "C.") {
			continue
		}
		v = strings.SplitN(v, ".", 2)[0]
		v = strings.SplitN(v, "@", 2)[0]
		return strings.ReplaceAll(v, "_", "-")
	}
	return ""
}

// Lang describes an available language.
type Lang struct {
	Code string
	Name string
}

// Languages lists the available languages, sorted by code.
func Languages() []Lang {
	mu.RLock()
	defer mu.RUnlock()
	var out []Lang
	for code, m := range current.langs {
		name := m["meta.name"].text
		if name == "" {
			name = code
		}
		out = append(out, Lang{Code: code, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

func lookup(key string) (entry, bool) {
	mu.RLock()
	defer mu.RUnlock()
	if e, ok := current.langs[lang][key]; ok {
		return e, true
	}
	e, ok := current.langs[Fallback][key]
	return e, ok
}

// T translates key, replacing {name} placeholders with the given name/value
// pairs: T("menu.rename_to", "name", n).
func T(key string, args ...any) string {
	e, ok := lookup(key)
	if !ok {
		return key
	}
	s := e.text
	if e.plural != nil {
		s = e.plural["other"]
	}
	return fill(s, args)
}

// N translates a plural key for count n ({count} is filled automatically).
func N(key string, n int, args ...any) string {
	e, ok := lookup(key)
	if !ok {
		return key
	}
	s := e.text
	if e.plural != nil {
		form := "other"
		switch {
		case n == 0 && e.plural["zero"] != "":
			form = "zero"
		case n == 1 && e.plural["one"] != "":
			form = "one"
		}
		s = e.plural[form]
	}
	return fill(s, append([]any{"count", n}, args...))
}

func fill(s string, args []any) string {
	if len(args) < 2 || !strings.Contains(s, "{") {
		return s
	}
	pairs := make([]string, 0, len(args))
	for i := 0; i+1 < len(args); i += 2 {
		pairs = append(pairs, "{"+fmt.Sprint(args[i])+"}", fmt.Sprint(args[i+1]))
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

// Keys returns the keys of language code (for tests and tooling).
func (c *Catalog) Keys(code string) []string {
	var out []string
	for k := range c.langs[code] {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Placeholders returns the {names} used by key in language code (all plural
// forms combined), sorted.
func (c *Catalog) Placeholders(code, key string) []string {
	e := c.langs[code][key]
	texts := []string{e.text}
	for _, v := range e.plural {
		texts = append(texts, v)
	}
	set := map[string]bool{}
	for _, t := range texts {
		for {
			i := strings.Index(t, "{")
			if i < 0 {
				break
			}
			j := strings.Index(t[i:], "}")
			if j < 0 {
				break
			}
			set[t[i+1:i+j]] = true
			t = t[i+j+1:]
		}
	}
	var out []string
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Codes returns the language codes in c.
func (c *Catalog) Codes() []string {
	var out []string
	for k := range c.langs {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
