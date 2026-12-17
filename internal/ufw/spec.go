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
