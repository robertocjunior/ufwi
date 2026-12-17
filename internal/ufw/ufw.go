// Package ufw runs the ufw command and parses its output.
//
// Every command runs without a shell, with arguments passed separately, and
// with LC_ALL=C so the output is never translated (the parsers expect the
// English text). Errors carry the first line of ufw's message.
package ufw

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// RunFunc runs a program and returns its standard output and error. It is the
// injection point that tests replace.
type RunFunc func(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error)

// maxOutput caps how much output of a command is kept (anti-DoS).
const maxOutput = 4 << 20

// cmdTimeout bounds every ufw invocation.
const cmdTimeout = 60 * time.Second

// ExecRun is the real RunFunc: it runs name with a C locale.
func ExecRun(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C", "LANGUAGE=")
	var out, errb limitedBuffer
	out.max, errb.max = maxOutput, maxOutput
	cmd.Stdout, cmd.Stderr = &out, &errb
	cmd.Stdin = nil
	err := cmd.Run()
	return out.Bytes(), errb.Bytes(), err
}

// limitedBuffer keeps at most max bytes and silently drops the rest.
type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.Len(); room > 0 {
		if len(p) > room {
			b.Buffer.Write(p[:room])
		} else {
			b.Buffer.Write(p)
		}
	}
	return len(p), nil
}

// Client runs ufw (and docker, sshd) through Run.
type Client struct {
	Run    RunFunc
	UFW    string // ufw binary path
	Docker string // docker binary path ("" = not installed)
	SSHD   string // sshd binary path ("" = not installed)
	Getenv func(string) string
}

// lookPath finds name in PATH or, failing that, in the usual sbin folders
// (su without a login shell keeps a PATH without /usr/sbin).
func lookPath(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/bin", "/bin", "/usr/local/sbin", "/usr/local/bin"} {
		p := dir + "/" + name
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// NewClient returns a Client for the real system.
func NewClient() *Client {
	return &Client{
		Run:    ExecRun,
		UFW:    lookPath("ufw"),
		Docker: lookPath("docker"),
		SSHD:   lookPath("sshd"),
		Getenv: os.Getenv,
	}
}

// ErrNotInstalled means the ufw binary was not found.
var ErrNotInstalled = errors.New("ufw: command not found")

// Error is a failed ufw command; Msg is ufw's own message (untrusted text).
type Error struct {
	Args []string
	Msg  string
	Err  error
}

func (e *Error) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// ufw runs ufw with args and returns its standard output.
func (c *Client) ufw(ctx context.Context, args ...string) (string, error) {
	if c.UFW == "" {
		return "", ErrNotInstalled
	}
	ctx, cancel := context.WithTimeout(ctx, cmdTimeout)
	defer cancel()
	out, errb, err := c.Run(ctx, c.UFW, args...)
	if err != nil {
		msg := firstLine(string(errb))
		if msg == "" {
			msg = firstLine(string(out))
		}
		return string(out), &Error{Args: args, Msg: strings.TrimPrefix(msg, "ERROR: "), Err: err}
	}
	return string(out), nil
}

// firstLine returns the first non-empty line of s, trimmed.
func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// Status reads the firewall state: `ufw status verbose` for the state and
// policies, then `ufw status numbered` (active) or `ufw show added`
// (inactive, when ufw does not list the rules) for the rules.
func (c *Client) Status(ctx context.Context) (Status, error) {
	out, err := c.ufw(ctx, "status", "verbose")
	if err != nil {
		return Status{}, err
	}
	st := ParseVerbose(out)
	if st.Active {
		out, err = c.ufw(ctx, "status", "numbered")
		if err != nil {
			return st, err
		}
		st.Rules = ParseNumbered(out)
	} else {
		out, err = c.ufw(ctx, "show", "added")
		if err != nil {
			return st, err
		}
		st.Rules = ParseAdded(out)
	}
	return st, nil
}

// Add adds (or inserts, when r.Position > 0) the rule r.
func (c *Client) Add(ctx context.Context, r NewRule) (string, error) {
	if err := r.Validate(); err != nil {
		return "", err
	}
	out, err := c.ufw(ctx, r.Args()...)
	return firstLine(out), err
}

// Delete removes rule r: by number when the firewall is active, by its rule
// specification otherwise.
func (c *Client) Delete(ctx context.Context, r Rule) (string, error) {
	var args []string
	switch {
	case r.Num > 0:
		args = []string{"--force", "delete", strconv.Itoa(r.Num)}
	case len(r.Spec) > 0:
		args = append([]string{"--force", "delete"}, r.DeleteSpec()...)
	default:
		return "", errors.New("ufw: rule without number or specification")
	}
	out, err := c.ufw(ctx, args...)
	return firstLine(out), err
}

// ErrNotSame means the rebuilt arguments of a rule do not match the rule ufw
// has (checked with --dry-run before removing it).
var ErrNotSame = errors.New("ufw.err_not_same")

// Verify checks with `ufw --dry-run` that spec describes a rule ufw already
// has: ufw answers "Skipping adding existing rule" and changes nothing else.
func (c *Client) Verify(ctx context.Context, spec []string) error {
	if err := ValidSpec(spec); err != nil {
		return err
	}
	out, err := c.ufw(ctx, append([]string{"--dry-run"}, spec...)...)
	if err != nil {
		return err
	}
	if !strings.Contains(out, "Skipping adding existing rule") ||
		strings.Contains(out, "Rule added") || strings.Contains(out, "Rule updated") || strings.Contains(out, "Rule inserted") {
		return ErrNotSame
	}
	return nil
}

// AddSpec adds a rule from its arguments, inserted at position when > 0. If
// the position is no longer valid, the rule is appended instead.
func (c *Client) AddSpec(ctx context.Context, spec []string, position int) (string, error) {
	if err := ValidSpec(spec); err != nil {
		return "", err
	}
	if position > 0 {
		args := append([]string{"insert", strconv.Itoa(position)}, spec...)
		out, err := c.ufw(ctx, args...)
		var ue *Error
		if err == nil || !errors.As(err, &ue) || !strings.Contains(ue.Msg, "position") {
			return firstLine(out), err
		}
	}
	out, err := c.ufw(ctx, spec...)
	return firstLine(out), err
}

// SetLogging sets ufw's logging level ("off", "low", "medium", "high", "full").
func (c *Client) SetLogging(ctx context.Context, level string) (string, error) {
	switch level {
	case "off", "low", "medium", "high", "full":
	default:
		return "", errors.New("ufw: invalid logging level")
	}
	out, err := c.ufw(ctx, "logging", level)
	return firstLine(out), err
}

// Enable turns the firewall on (without ufw's interactive question).
func (c *Client) Enable(ctx context.Context) (string, error) {
	out, err := c.ufw(ctx, "--force", "enable")
	return firstLine(out), err
}

// Disable turns the firewall off.
func (c *Client) Disable(ctx context.Context) (string, error) {
	out, err := c.ufw(ctx, "disable")
	return firstLine(out), err
}

// Reload reloads the rules.
func (c *Client) Reload(ctx context.Context) (string, error) {
	out, err := c.ufw(ctx, "reload")
	return firstLine(out), err
}

// DockerPorts lists the container ports published on addresses other than
// loopback. It returns nil without error when docker is not installed or not
// running (the check is advisory).
func (c *Client) DockerPorts(ctx context.Context) ([]PublishedPort, error) {
	if c.Docker == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, _, err := c.Run(ctx, c.Docker, "ps", "--format", "{{.Names}}\t{{.Ports}}")
	if err != nil {
		return nil, nil
	}
	return ParseDockerPS(string(out)), nil
}

// SSH detects the SSH session (see DetectSSH).
func (c *Client) SSH(ctx context.Context) SSHContext {
	getenv := c.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	sshdT := func() string {
		if c.SSHD == "" {
			return ""
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out, _, err := c.Run(ctx, c.SSHD, "-T")
		if err != nil {
			return ""
		}
		return string(out)
	}
	return DetectSSH(getenv, sshdT)
}
