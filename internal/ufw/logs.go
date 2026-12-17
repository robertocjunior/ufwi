package ufw

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"time"
)

// LogEntry is one firewall log line. Text fields come from the kernel log and
// are untrusted: sanitize them before display.
type LogEntry struct {
	Time   string // as written by the log ("2026-12-17T10:00:00-03:00", "Dec 17 10:00:00")
	Action string // "BLOCK", "ALLOW", "AUDIT", "LIMIT BLOCK", "AUDIT INVALID", …
	In     string // input interface
	Out    string // output interface
	Src    string
	Dst    string
	Proto  string
	SPort  string
	DPort  string
	Raw    string // the whole line
}

// LogFile is where rsyslog writes ufw's messages.
var LogFile = "/var/log/ufw.log"

// Log sources reported with the entries.
const (
	SourceFile    = "file"
	SourceJournal = "journal"
)

const (
	maxLogTail  = 1 << 20 // bytes read from the end of the log file
	maxLogLines = 1000
)

// ErrNoLog means neither the log file nor journalctl is available.
var ErrNoLog = errors.New("ufw.err_no_log")

// Logs returns the newest firewall log entries, newest first, and where they
// came from. It reads LogFile when it exists (rsyslog) and the kernel journal
// otherwise (systems without rsyslog, such as Debian 12+).
func (c *Client) Logs(ctx context.Context) ([]LogEntry, string, error) {
	if b, err := readTail(LogFile, maxLogTail); err == nil {
		return ParseLog(string(b), maxLogLines), SourceFile, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, SourceFile, err
	}
	jc := lookPath("journalctl")
	if jc == "" {
		return nil, "", ErrNoLog
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, _, err := c.Run(ctx, jc, "-k", "--no-pager", "-o", "short-iso", "-n", "20000", "--grep", "UFW ")
	if err != nil && len(out) == 0 {
		// journalctl built without pattern support: filter here
		out, _, err = c.Run(ctx, jc, "-k", "--no-pager", "-o", "short-iso", "-n", "20000")
		if err != nil && len(out) == 0 {
			return nil, SourceJournal, err
		}
	}
	return ParseLog(string(out), maxLogLines), SourceJournal, nil
}

// readTail reads at most n bytes from the end of the regular file path,
// without following symbolic links or blocking on special files.
func readTail(path string, n int64) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("ufw: log is not a regular file")
	}
	off := int64(0)
	if fi.Size() > n {
		off = fi.Size() - n
	}
	b, err := io.ReadAll(io.LimitReader(io.NewSectionReader(f, off, n), n))
	if err != nil {
		return nil, err
	}
	if off > 0 {
		if i := strings.IndexByte(string(b), '\n'); i >= 0 {
			b = b[i+1:] // drop the partial first line
		}
	}
	return b, nil
}

// ParseLog keeps the "[UFW …]" lines of s, newest first, at most limit.
func ParseLog(s string, limit int) []LogEntry {
	lines := strings.Split(s, "\n")
	var out []LogEntry
	for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
		if e, ok := ParseLogLine(lines[i]); ok {
			out = append(out, e)
		}
	}
	return out
}

// ParseLogLine reads one kernel log line written by ufw:
//
//	2026-12-17T10:00:00-0300 host kernel: [UFW BLOCK] IN=eth0 OUT= SRC=… DST=… PROTO=TCP SPT=… DPT=22 …
//	Dec 17 10:00:00 host kernel: [ 12.345] [UFW BLOCK] IN=eth0 …
func ParseLogLine(l string) (LogEntry, bool) {
	l = strings.TrimRight(l, "\r")
	i := strings.Index(l, "[UFW ")
	if i < 0 {
		return LogEntry{}, false
	}
	j := strings.IndexByte(l[i:], ']')
	if j < 0 {
		return LogEntry{}, false
	}
	e := LogEntry{Action: strings.TrimSpace(l[i+5 : i+j]), Raw: l}
	head := strings.Fields(l[:i])
	switch {
	case len(head) >= 3 && len(head[0]) == 3 && len(head) >= 4: // "Dec 17 10:00:00 host …"
		e.Time = head[0] + " " + head[1] + " " + head[2]
	case len(head) >= 1:
		e.Time = head[0]
	}
	for _, kv := range strings.Fields(l[i+j+1:]) {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch k {
		case "IN":
			e.In = v
		case "OUT":
			e.Out = v
		case "SRC":
			e.Src = v
		case "DST":
			e.Dst = v
		case "PROTO":
			e.Proto = v
		case "SPT":
			e.SPort = v
		case "DPT":
			e.DPort = v
		}
	}
	return e, true
}
