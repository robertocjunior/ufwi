package ufw

import (
	"regexp"
	"strconv"
	"strings"
)

// Policy holds the default policies ("allow", "deny", "reject", "disabled").
type Policy struct {
	Incoming string
	Outgoing string
	Routed   string
}

// Status is the firewall state.
type Status struct {
	Active  bool
	Logging string // e.g. "on (low)", "off"
	Default Policy
	Rules   []Rule
}

// Rule is one line of the rule list. Text fields come from ufw's output and
// are untrusted: sanitize them before display.
type Rule struct {
	Num       int    // position for delete/insert (active firewall); 0 when inactive
	To        string // destination ("22/tcp", "Anywhere", "OpenSSH", …)
	Action    string // "ALLOW", "DENY", "REJECT", "LIMIT"
	Direction string // "IN", "OUT", "FWD" ("" when ufw does not say)
	From      string // source ("Anywhere", "203.0.113.0/24", …)
	Comment   string
	Log       string   // "log", "log-all" or ""
	V6        bool     // IPv6 rule
	Spec      []string // inactive firewall: the rule as ufw arguments (from `ufw show added`)
}

// Text returns the rule as a single line, for messages.
func (r Rule) Text() string {
	parts := []string{r.Action}
	if r.Direction != "" {
		parts[0] += " " + r.Direction
	}
	parts = append(parts, r.To)
	if r.From != "" {
		parts = append(parts, "← "+r.From)
	}
	return strings.Join(parts, " ")
}

// DeleteSpec returns Spec without its comment (ufw matches the rule itself).
func (r Rule) DeleteSpec() []string {
	out := make([]string, 0, len(r.Spec))
	for i := 0; i < len(r.Spec); i++ {
		if r.Spec[i] == "comment" {
			i++ // skip the value too
			continue
		}
		out = append(out, r.Spec[i])
	}
	return out
}

// ParseVerbose reads `ufw status verbose`.
func ParseVerbose(out string) Status {
	var st Status
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(l, "Status:"):
			st.Active = strings.TrimSpace(strings.TrimPrefix(l, "Status:")) == "active"
		case strings.HasPrefix(l, "Logging:"):
			st.Logging = strings.TrimSpace(strings.TrimPrefix(l, "Logging:"))
		case strings.HasPrefix(l, "Default:"):
			// "Default: deny (incoming), allow (outgoing), disabled (routed)"
			for _, part := range strings.Split(strings.TrimPrefix(l, "Default:"), ",") {
				f := strings.Fields(part)
				if len(f) != 2 {
					continue
				}
				switch strings.Trim(f[1], "()") {
				case "incoming":
					st.Default.Incoming = f[0]
				case "outgoing":
					st.Default.Outgoing = f[0]
				case "routed":
					st.Default.Routed = f[0]
				}
			}
		}
	}
	return st
}

// numberedRe matches "[ 1] <to> <ACTION>[ IN|OUT|FWD] <from…>".
var numberedRe = regexp.MustCompile(`^\[\s*(\d+)\]\s+(.+?)\s+(ALLOW|DENY|REJECT|LIMIT)(?:\s(IN|OUT|FWD))?(?:\s+(.*))?$`)

// attribRe matches the attributes ufw appends to the source column:
// " (log)", " (log-all)", " (out)", " (log, out)", " (log-all, out)".
var attribRe = regexp.MustCompile(`\s*\(((log|log-all)(, out)?|out)\)$`)

// ParseNumbered reads `ufw status numbered`.
func ParseNumbered(out string) []Rule {
	var rules []Rule
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimRight(l, " \r")
		mt := numberedRe.FindStringSubmatch(l)
		if mt == nil {
			continue
		}
		n, err := strconv.Atoi(mt[1])
		if err != nil || n <= 0 {
			continue
		}
		r := Rule{Num: n, To: strings.TrimSpace(mt[2]), Action: mt[3], Direction: mt[4]}
		from := mt[5]
		if i := strings.Index(from, " # "); i >= 0 {
			r.Comment = strings.TrimSpace(from[i+3:])
			from = from[:i]
		} else if strings.HasPrefix(from, "# ") {
			r.Comment, from = strings.TrimSpace(from[2:]), ""
		}
		from = strings.TrimSpace(from)
		if mt := attribRe.FindStringSubmatch(from); mt != nil {
			r.Log = mt[2]
			from = strings.TrimSpace(from[:len(from)-len(mt[0])])
		}
		r.From = from
		r.V6 = strings.Contains(r.To, "(v6)") || strings.Contains(r.From, "(v6)")
		rules = append(rules, r)
	}
	return rules
}

// ParseAdded reads `ufw show added` ("ufw allow 22/tcp" lines).
func ParseAdded(out string) []Rule {
	var rules []Rule
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "ufw ") {
			continue
		}
		toks := splitArgs(strings.TrimPrefix(l, "ufw "))
		if len(toks) == 0 {
			continue
		}
		rules = append(rules, ruleFromSpec(toks))
	}
	return rules
}

// ruleFromSpec fills the display fields of a rule from its ufw arguments.
func ruleFromSpec(toks []string) Rule {
	r := Rule{Spec: toks, From: "Anywhere"}
	i := 0
	if i < len(toks) && toks[i] == "route" {
		r.Direction = "FWD"
		i++
	}
	if i < len(toks) {
		r.Action = strings.ToUpper(toks[i])
		i++
	}
	var to, toPort, proto, iface string
	extended, side := false, ""
	for ; i < len(toks); i++ {
		t := toks[i]
		next := func() string {
			if i+1 < len(toks) {
				i++
				return toks[i]
			}
			return ""
		}
		switch t {
		case "in", "out":
			if r.Direction == "" {
				r.Direction = strings.ToUpper(t)
			}
		case "on":
			iface = next()
		case "log", "log-all":
			r.Log = t
		case "proto":
			proto = next()
		case "from":
			extended, side = true, "from"
			if v := next(); v != "any" {
				r.From = v
			}
		case "to":
			extended, side = true, "to"
			if v := next(); v != "any" {
				to = v
			}
		case "port":
			v := next()
			if side == "from" {
				r.From += " " + v // source port
			} else {
				toPort = v
			}
		case "app":
			toPort = next()
		case "comment":
			r.Comment = next()
		default:
			if !extended && toPort == "" {
				toPort = t // simple syntax: "22/tcp", "OpenSSH"
			}
		}
	}
	if proto != "" && toPort != "" && !strings.Contains(toPort, "/") {
		toPort += "/" + proto
	}
	switch {
	case to != "" && toPort != "":
		r.To = to + " " + toPort
	case to != "":
		r.To = to
	case toPort != "":
		r.To = toPort
	default:
		r.To = "Anywhere"
	}
	if iface != "" {
		r.To += " on " + iface
	}
	return r
}

// splitArgs splits a line into words, honoring single and double quotes.
func splitArgs(s string) []string {
	var out []string
	var b strings.Builder
	inWord, quote := false, rune(0)
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				out = append(out, b.String())
				b.Reset()
				inWord = false
			}
		default:
			b.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		out = append(out, b.String())
	}
	return out
}

// RuleFromSpec returns the rule described by ufw arguments, for display.
func RuleFromSpec(spec []string) Rule { return ruleFromSpec(spec) }

// SplitArgs splits a command line into words, honoring single and double
// quotes (as ufw's own output quotes comments).
func SplitArgs(s string) []string { return splitArgs(s) }
