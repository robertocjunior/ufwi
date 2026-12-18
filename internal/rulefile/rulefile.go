// Package rulefile reads and writes ufwi rule files.
//
// A rule file is plain text with one rule per line, written in ufw's own
// syntax (what follows "sudo ufw"), so it can be read, edited and reviewed by
// people, diffed in git, and even run by hand:
//
//	# ufwi rules
//	allow in proto tcp from any to any port 22 comment 'ssh'
//	deny in from 203.0.113.0/24 to any
//
// Lines starting with # and blank lines are ignored. Order matters: ufw uses
// the first rule that matches.
package rulefile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/robertocjunior/ufwi/internal/ufw"
)

// Ext is the extension of rule files.
const Ext = ".ufw"

const (
	maxFileSize = 1 << 20
	maxRules    = 1000
)

// Line is one rule read from a file.
type Line struct {
	Num  int      // line number in the file
	Text string   // the line as written
	Spec []string // ufw arguments; nil when Err is set
	Rule ufw.Rule // display fields
	Err  error
}

var (
	// ErrTooLarge means the file is over 1 MiB or has more than 1000 rules.
	ErrTooLarge = errors.New("rulefile.err_too_large")
	// ErrNotRegular means the path is a folder or a special file.
	ErrNotRegular = errors.New("rulefile.err_not_regular")
	// ErrNotText means the file is not text (binary data).
	ErrNotText = errors.New("rulefile.err_not_text")
	// ErrBadLine means a line is not a rule ufwi can add.
	ErrBadLine = errors.New("rulefile.err_bad_line")
)

// Format writes specs as a rule file. header lines become comments.
func Format(specs [][]string, header []string) string {
	var b strings.Builder
	for _, h := range header {
		b.WriteString("# " + strings.ReplaceAll(h, "\n", " ") + "\n")
	}
	if len(header) > 0 {
		b.WriteString("\n")
	}
	for _, s := range specs {
		b.WriteString(FormatSpec(s) + "\n")
	}
	return b.String()
}

// Header is the comment written at the top of exported files.
func Header(host string, now time.Time) []string {
	h := []string{"ufwi rules — exported " + now.Format("2006-01-02 15:04")}
	if host != "" {
		h[0] += " from " + host
	}
	return append(h,
		"One rule per line, in ufw's syntax (what follows \"sudo ufw\").",
		"Lines starting with # are ignored. Order matters: the first matching rule wins.",
	)
}

// FormatSpec joins ufw arguments, quoting the comment and words with spaces.
func FormatSpec(spec []string) string {
	out := make([]string, len(spec))
	for i, t := range spec {
		if t == "" || strings.ContainsAny(t, " \t#") || (i > 0 && spec[i-1] == "comment") {
			t = "'" + t + "'"
		}
		out[i] = t
	}
	return strings.Join(out, " ")
}

// Parse reads the rules of a file. Every line that is not blank or a comment
// becomes a Line; lines that cannot be added carry Err.
func Parse(text string) ([]Line, error) {
	var out []Line
	for i, raw := range strings.Split(text, "\n") {
		l := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if len(out) >= maxRules {
			return nil, ErrTooLarge
		}
		out = append(out, ParseLine(i+1, l))
	}
	return out, nil
}

// ParseLine reads one rule. A leading "sudo ufw" or "ufw" is accepted, so
// commands copied from a terminal work too.
func ParseLine(num int, l string) Line {
	ln := Line{Num: num, Text: l}
	toks := ufw.SplitArgs(l)
	if len(toks) > 0 && toks[0] == "sudo" {
		toks = toks[1:]
	}
	if len(toks) > 0 && toks[0] == "ufw" {
		toks = toks[1:]
	}
	if err := ufw.ValidSpec(toks); err != nil || strings.Count(l, "'")%2 != 0 || strings.Count(l, "\"")%2 != 0 {
		ln.Err = ErrBadLine
		return ln
	}
	ln.Spec = toks
	ln.Rule = ufw.RuleFromSpec(toks)
	return ln
}

// Read reads a rule file of at most 1 MiB.
func Read(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", ErrNotRegular
	}
	if fi.Size() > maxFileSize {
		return "", ErrTooLarge
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxFileSize {
		return "", ErrTooLarge
	}
	return string(b), nil
}

// Write writes data to path through a temporary file in the same folder, so
// a failure never leaves a half-written file and a symbolic link at path is
// replaced instead of followed. The file gets mode 0644; when ufwi runs under
// sudo, it is given to the user who called sudo (SUDO_UID, SUDO_GID), who can
// then edit it.
func Write(path, data string, getenv func(string) string) error {
	if fi, err := os.Lstat(path); err == nil && fi.IsDir() {
		return ErrNotRegular
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".ufwi-export-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(name)
		}
	}()
	if _, err := tmp.WriteString(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if uid, gid, has := sudoOwner(getenv); has {
		_ = tmp.Chown(uid, gid) // best effort: root keeps the file otherwise
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	return nil
}

func sudoOwner(getenv func(string) string) (int, int, bool) {
	if getenv == nil || os.Geteuid() != 0 {
		return 0, 0, false
	}
	uid, err1 := strconv.Atoi(getenv("SUDO_UID"))
	gid, err2 := strconv.Atoi(getenv("SUDO_GID"))
	if err1 != nil || err2 != nil || uid <= 0 || gid < 0 {
		return 0, 0, false
	}
	return uid, gid, true
}

// WithExt adds the .ufw extension when name has none.
func WithExt(name string) string {
	if filepath.Ext(name) == "" {
		return name + Ext
	}
	return name
}

// DefaultName is the suggested name of an export.
func DefaultName(now time.Time) string {
	return fmt.Sprintf("ufw-rules-%s%s", now.Format("2006-01-02"), Ext)
}
