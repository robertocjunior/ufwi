package ufw

import (
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// SSHContext is what the lockout guard knows about the SSH service.
type SSHContext struct {
	Ports    []int      // SSH server ports (at least one)
	Client   netip.Addr // address of the current SSH client (invalid = unknown)
	Detected bool       // ports came from the session or sshd, not the 22 fallback
}

// DetectSSH reads the current session from SSH_CONNECTION ("client cport
// server sport"); when it is missing (sudo resets the environment), the ports
// come from `sshd -T` (sshdT returns its output, or ""), then fall back to 22.
func DetectSSH(getenv func(string) string, sshdT func() string) SSHContext {
	var c SSHContext
	if f := strings.Fields(getenv("SSH_CONNECTION")); len(f) == 4 {
		if a, err := netip.ParseAddr(f[0]); err == nil {
			c.Client = a.Unmap()
		}
		if p, ok := portNum(f[3]); ok {
			c.Ports, c.Detected = []int{p}, true
		}
	}
	if len(c.Ports) == 0 && sshdT != nil {
		for _, l := range strings.Split(sshdT(), "\n") {
			f := strings.Fields(l)
			if len(f) == 2 && f[0] == "port" {
				if p, ok := portNum(f[1]); ok && !containsInt(c.Ports, p) {
					c.Ports = append(c.Ports, p)
					c.Detected = true
				}
			}
		}
	}
	if len(c.Ports) == 0 {
		c.Ports = []int{22}
	}
	return c
}

func containsInt(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// appPorts maps the ufw application profiles that open SSH to their port.
var appPorts = map[string]int{"openssh": 22, "ssh": 22}

var portTokRe = regexp.MustCompile(`^(\d+(?::\d+)?(?:,\d+(?::\d+)?)*)(?:/(tcp|udp))?$`)

// coversPort reports whether the destination column to matches TCP port.
func coversPort(to string, port int) bool {
	f := strings.Fields(strings.ReplaceAll(to, "(v6)", ""))
	if i := indexOf(f, "on"); i >= 0 {
		f = f[:i] // interface restriction: treated as matching
	}
	if len(f) == 0 {
		return true
	}
	if p, ok := appPorts[strings.ToLower(strings.Join(f, " "))]; ok {
		return p == port
	}
	for _, t := range f {
		mt := portTokRe.FindStringSubmatch(t)
		if mt == nil {
			continue
		}
		if mt[2] == "udp" {
			return false
		}
		for _, it := range strings.Split(mt[1], ",") {
			lo, hi, isRange := strings.Cut(it, ":")
			a, _ := strconv.Atoi(lo)
			b := a
			if isRange {
				b, _ = strconv.Atoi(hi)
			}
			if port >= a && port <= b {
				return true
			}
		}
		return false
	}
	// no port: "Anywhere" or a bare address means every port; an unknown
	// application profile is assumed not to open SSH.
	first := f[0]
	if strings.EqualFold(first, "Anywhere") {
		return true
	}
	if _, err := parseAddr(first); err == nil {
		return true
	}
	return false
}

func indexOf(xs []string, x string) int {
	for i, v := range xs {
		if v == x {
			return i
		}
	}
	return -1
}

// matchesSource reports whether the source column from includes client. With
// an unknown client only "Anywhere" matches (the guard stays conservative).
func matchesSource(from string, client netip.Addr) bool {
	f := strings.Fields(strings.ReplaceAll(from, "(v6)", ""))
	if len(f) == 0 || strings.EqualFold(f[0], "Anywhere") {
		return true
	}
	if !client.IsValid() {
		return false
	}
	p, err := parseAddr(f[0])
	if err != nil || !p.IsValid() {
		return false
	}
	return p.Contains(client)
}

// SSHReachable reports whether the current SSH client can still reach every
// SSH port under rules and the default incoming policy. ufw applies the first
// matching rule, so rules are checked in order.
func SSHReachable(rules []Rule, def Policy, c SSHContext) bool {
	v6 := c.Client.IsValid() && c.Client.Is6()
	for _, port := range c.Ports {
		if !portReachable(rules, def, c.Client, v6, port) {
			return false
		}
	}
	return true
}

func portReachable(rules []Rule, def Policy, client netip.Addr, v6 bool, port int) bool {
	for _, r := range rules {
		if r.Direction != "" && r.Direction != "IN" {
			continue
		}
		if r.Spec == nil && r.V6 != v6 {
			continue // active list: one family per line
		}
		if !coversPort(r.To, port) || !matchesSource(r.From, client) {
			continue
		}
		switch r.Action {
		case "ALLOW", "LIMIT":
			return true
		case "DENY", "REJECT":
			return false
		}
	}
	switch def.Incoming {
	case "deny", "reject":
		return false
	}
	return true
}

// Without returns rules minus the ones at the given indexes.
func Without(rules []Rule, idx ...int) []Rule {
	skip := map[int]bool{}
	for _, i := range idx {
		skip[i] = true
	}
	out := make([]Rule, 0, len(rules))
	for i, r := range rules {
		if !skip[i] {
			out = append(out, r)
		}
	}
	return out
}

// With returns rules with r inserted at 1-based position pos (0 = append).
func With(rules []Rule, r Rule, pos int) []Rule {
	out := make([]Rule, 0, len(rules)+1)
	if pos <= 0 || pos > len(rules) {
		return append(append(out, rules...), r)
	}
	out = append(out, rules[:pos-1]...)
	out = append(out, r)
	return append(out, rules[pos-1:]...)
}

// Twin returns the index of the IPv6 copy of rules[i] (same destination,
// action and source, as ufw creates for rules without an address), or -1.
func Twin(rules []Rule, i int) int {
	if i < 0 || i >= len(rules) || rules[i].Num == 0 {
		return -1
	}
	r := rules[i]
	strip := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "(v6)", "")) }
	for j, o := range rules {
		if j == i || o.V6 == r.V6 || o.Num == 0 {
			continue
		}
		if strip(o.To) == strip(r.To) && o.Action == r.Action && o.Direction == r.Direction &&
			strip(o.From) == strip(r.From) && o.Comment == r.Comment {
			return j
		}
	}
	return -1
}
