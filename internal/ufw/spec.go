package ufw

import (
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NewRule describes a rule to add. Empty fields take the defaults: direction
// "in", protocol "any", source and destination "any".
type NewRule struct {
	Action    string // "allow" | "deny" | "reject" | "limit"
	Direction string // "in" | "out"
	Port      string // "" (all), "22", "80,443", "6000:6007"
	Proto     string // "any" | "tcp" | "udp"
	From      string // "any", an address or a CIDR prefix
	To        string // "any", an address or a CIDR prefix
	Comment   string
	Position  int // 0 = append; N > 0 = `ufw insert N`
}

// Validation errors. Their text is an i18n key (ufw.err_*); the UI translates it.
var (
	ErrAction      = errors.New("ufw.err_action")
	ErrDirection   = errors.New("ufw.err_direction")
	ErrProto       = errors.New("ufw.err_proto")
	ErrPort        = errors.New("ufw.err_port")
	ErrPortProto   = errors.New("ufw.err_port_proto")
	ErrAddress     = errors.New("ufw.err_address")
	ErrFamily      = errors.New("ufw.err_family")
	ErrComment     = errors.New("ufw.err_comment")
	ErrPosition    = errors.New("ufw.err_position")
	ErrLimitInOnly = errors.New("ufw.err_limit_in")
)

// MaxCommentLen bounds rule comments.
const MaxCommentLen = 64

// maxPorts is ufw's limit of ports in one rule (a range counts as two).
const maxPorts = 15

func (r NewRule) normalized() NewRule {
	r.Action = strings.ToLower(strings.TrimSpace(r.Action))
	r.Direction = strings.ToLower(strings.TrimSpace(r.Direction))
	if r.Direction == "" {
		r.Direction = "in"
	}
	r.Proto = strings.ToLower(strings.TrimSpace(r.Proto))
	if r.Proto == "" {
		r.Proto = "any"
	}
	r.Port = strings.ReplaceAll(strings.TrimSpace(r.Port), " ", "")
	r.From = strings.TrimSpace(r.From)
	if r.From == "" || strings.EqualFold(r.From, "anywhere") {
		r.From = "any"
	}
	r.To = strings.TrimSpace(r.To)
	if r.To == "" || strings.EqualFold(r.To, "anywhere") {
		r.To = "any"
	}
	r.Comment = strings.TrimSpace(r.Comment)
	return r
}

// Validate checks every field.
func (r NewRule) Validate() error {
	r = r.normalized()
	switch r.Action {
	case "allow", "deny", "reject", "limit":
	default:
		return ErrAction
	}
	switch r.Direction {
	case "in", "out":
	default:
		return ErrDirection
	}
	if r.Action == "limit" && r.Direction != "in" {
		return ErrLimitInOnly
	}
	switch r.Proto {
	case "any", "tcp", "udp":
	default:
		return ErrProto
	}
	if r.Port != "" {
		multi, err := checkPorts(r.Port)
		if err != nil {
			return err
		}
		if multi && r.Proto == "any" {
			return ErrPortProto
		}
	}
	from, err := parseAddr(r.From)
	if err != nil {
		return err
	}
	to, err := parseAddr(r.To)
	if err != nil {
		return err
	}
	if from.IsValid() && to.IsValid() && from.Addr().Is4() != to.Addr().Is4() {
		return ErrFamily
	}
	if err := checkComment(r.Comment); err != nil {
		return err
	}
	if r.Position < 0 {
		return ErrPosition
	}
	return nil
}

// Args returns the ufw arguments for the rule (valid rules only).
func (r NewRule) Args() []string {
	r = r.normalized()
	var a []string
	if r.Position > 0 {
		a = append(a, "insert", strconv.Itoa(r.Position))
	}
	a = append(a, r.Action, r.Direction)
	if r.Proto != "any" {
		a = append(a, "proto", r.Proto)
	}
	a = append(a, "from", r.From, "to", r.To)
	if r.Port != "" {
		a = append(a, "port", r.Port)
	}
	if r.Comment != "" {
		a = append(a, "comment", r.Comment)
	}
	return a
}

// AsRule returns the rule as it would appear in the list (for the SSH guard).
func (r NewRule) AsRule() Rule {
	r = r.normalized()
	out := Rule{Action: strings.ToUpper(r.Action), Direction: strings.ToUpper(r.Direction), Comment: r.Comment}
	dst := ""
	if r.To != "any" {
		dst = r.To
	}
	if r.Port != "" {
		p := r.Port
		if r.Proto != "any" {
			p += "/" + r.Proto
		}
		dst = strings.TrimSpace(dst + " " + p)
	}
	if dst == "" {
		dst = "Anywhere"
	}
	out.To = dst
	out.From = "Anywhere"
	if r.From != "any" {
		out.From = r.From
	}
	if a, err := parseAddr(r.From); err == nil && a.IsValid() && a.Addr().Is6() {
		out.V6 = true
	}
	if a, err := parseAddr(r.To); err == nil && a.IsValid() && a.Addr().Is6() {
		out.V6 = true
	}
	return out
}

// checkPorts validates "22", "80,443", "6000:6007". multi is true for lists
// and ranges (ufw then requires tcp or udp).
func checkPorts(s string) (multi bool, err error) {
	items := strings.Split(s, ",")
	count := 0
	for _, it := range items {
		lo, hi, isRange := strings.Cut(it, ":")
		a, ok := portNum(lo)
		if !ok {
			return false, ErrPort
		}
		count++
		if isRange {
			b, ok := portNum(hi)
			if !ok || b <= a {
				return false, ErrPort
			}
			count++
		}
	}
	if count > maxPorts {
		return false, ErrPort
	}
	return len(items) > 1 || strings.Contains(s, ":"), nil
}

func portNum(s string) (int, bool) {
	if s == "" || len(s) > 5 {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 1 && n <= 65535
}

// parseAddr accepts "any", an address or a prefix. "any" returns an invalid
// (zero) prefix.
func parseAddr(s string) (netip.Prefix, error) {
	if s == "any" {
		return netip.Prefix{}, nil
	}
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, ErrAddress
		}
		return p.Masked(), nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return netip.Prefix{}, ErrAddress
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

// checkComment accepts printable text without quotes (ufw shows comments in
// single quotes) up to MaxCommentLen characters.
func checkComment(s string) error {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > MaxCommentLen {
		return ErrComment
	}
	for _, r := range s {
		if r == '\'' || r == '"' || r == '\\' || !unicode.IsPrint(r) {
			return ErrComment
		}
	}
	return nil
}

// ErrRoute means route (forward) rules, which ufwi cannot rebuild.
var ErrRoute = errors.New("ufw.err_route")

// ErrRebuild means a listed rule could not be turned back into ufw arguments.
var ErrRebuild = errors.New("ufw.err_rebuild")

// SpecFromRule rebuilds the ufw arguments of a listed rule (without
// position), so the rule can be removed and added back later. Rules read
// from `ufw show added` already carry them.
func SpecFromRule(r Rule) ([]string, error) {
	if len(r.Spec) > 0 {
		if r.Spec[0] == "route" {
			return nil, ErrRoute
		}
		return append([]string(nil), r.Spec...), nil
	}
	if r.Direction == "FWD" {
		return nil, ErrRoute
	}
	dst, inIface, err := parseEndpoint(r.To)
	if err != nil {
		return nil, err
	}
	src, outIface, err := parseEndpoint(r.From)
	if err != nil {
		return nil, err
	}
	proto := dst.proto
	if proto == "" {
		proto = src.proto
	}
	if (dst.proto != "" && src.proto != "" && dst.proto != src.proto) || inIface != "" && outIface != "" {
		return nil, ErrRebuild
	}
	a := []string{strings.ToLower(r.Action)}
	switch {
	case inIface != "":
		a = append(a, "in", "on", inIface)
	case outIface != "":
		a = append(a, "out", "on", outIface)
	case r.Direction == "OUT":
		a = append(a, "out")
	default:
		a = append(a, "in")
	}
	if r.Log != "" {
		a = append(a, r.Log)
	}
	if proto != "" && dst.app == "" && src.app == "" {
		a = append(a, "proto", proto)
	}
	a = append(a, "from", src.addr)
	a = src.appendPort(a)
	a = append(a, "to", dst.addr)
	a = dst.appendPort(a)
	if r.Comment != "" {
		a = append(a, "comment", r.Comment)
	}
	if err := ValidSpec(a); err != nil {
		return nil, err
	}
	return a, nil
}

// endpoint is one side (source or destination) of a listed rule.
type endpoint struct {
	addr  string // "any" or an address/prefix
	port  string
	proto string
	app   string
}

func (e endpoint) appendPort(a []string) []string {
	switch {
	case e.app != "":
		return append(a, "app", e.app)
	case e.port != "":
		return append(a, "port", e.port)
	}
	return a
}

// parseEndpoint reads a column of `ufw status numbered`: "Anywhere",
// "Anywhere/tcp", "22/tcp", "203.0.113.0/24 22/tcp", "OpenSSH", "Nginx Full",
// each optionally followed by " (v6)" and " on IFACE".
func parseEndpoint(s string) (endpoint, string, error) {
	e := endpoint{addr: "any"}
	iface := ""
	f := strings.Fields(s)
	if i := indexOf(f, "on"); i >= 0 {
		if i+2 != len(f) {
			return e, "", ErrRebuild
		}
		iface = f[i+1]
		f = f[:i]
	}
	var rest []string
	for _, t := range f {
		if t != "(v6)" {
			rest = append(rest, t)
		}
	}
	if len(rest) == 0 {
		return e, "", ErrRebuild
	}
	first := rest[0]
	switch {
	case first == "Anywhere" || strings.HasPrefix(first, "Anywhere/"):
		if _, p, ok := strings.Cut(first, "/"); ok {
			e.proto = p
		}
		rest = rest[1:]
	default:
		if p, err := parseAddr(first); err == nil && p.IsValid() {
			e.addr = first
			rest = rest[1:]
		}
	}
	if len(rest) > 0 {
		if mt := portTokRe.FindStringSubmatch(rest[0]); mt != nil && len(rest) == 1 {
			e.port, e.proto = mt[1], mt[2]
		} else {
			e.app = strings.Join(rest, " ")
		}
	}
	if iface != "" && !validIface(iface) {
		return e, "", ErrRebuild
	}
	return e, iface, nil
}

func validIface(s string) bool {
	if s == "" || len(s) > 15 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' || r == '@' || r == '+') {
			return false
		}
	}
	return true
}

// ValidSpec checks rule arguments read back from disk before ufw runs them:
// a known action first, no option-like words, bounded and printable.
func ValidSpec(a []string) error {
	if len(a) == 0 || len(a) > 40 {
		return ErrRebuild
	}
	start := 0
	if a[0] == "route" {
		start = 1
	}
	if start >= len(a) {
		return ErrRebuild
	}
	switch a[start] {
	case "allow", "deny", "reject", "limit":
	default:
		return ErrRebuild
	}
	for i, t := range a {
		if t == "" || len(t) > 128 || strings.HasPrefix(t, "-") {
			return ErrRebuild
		}
		if i > 0 && a[i-1] == "comment" {
			if checkComment(t) != nil {
				return ErrRebuild
			}
			continue
		}
		for _, r := range t {
			if !unicode.IsPrint(r) || r == '\'' || r == '"' || r == '\\' || r == '`' || r == '$' {
				return ErrRebuild
			}
		}
	}
	return nil
}
