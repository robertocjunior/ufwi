// Package updater implements interactive self-updating for ufwi.
package updater

import (
	"strconv"
	"strings"
)

// parseNumeric parses a SemVer numeric identifier: ASCII digits only, no sign,
// no leading zeros (except "0" itself) and no overflow.
func parseNumeric(s string) (int, bool) {
	if s == "" || len(s) > 9 {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// validPre reports whether pre is a well-formed SemVer pre-release: non-empty
// dot-separated identifiers made of [0-9A-Za-z-], numeric ones without leading
// zeros.
func validPre(pre string) bool {
	for _, id := range strings.Split(pre, ".") {
		if id == "" {
			return false
		}
		numeric := true
		for i := 0; i < len(id); i++ {
			c := id[i]
			switch {
			case c >= '0' && c <= '9':
			case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '-':
				numeric = false
			default:
				return false
			}
		}
		if numeric && len(id) > 1 && id[0] == '0' {
			return false
		}
	}
	return true
}

// ParseSemver parses a strict version string such as "v0.3.0" or
// "0.3.0-rc.1+build". Signs, leading zeros and other garbage are rejected.
func ParseSemver(s string) (major, minor, patch int, pre string, ok bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if s == "" {
		return 0, 0, 0, "", false
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		build := s[i+1:]
		s = s[:i]
		if build == "" {
			return 0, 0, 0, "", false
		}
		for _, id := range strings.Split(build, ".") {
			if id == "" {
				return 0, 0, 0, "", false
			}
			for j := 0; j < len(id); j++ {
				c := id[j]
				if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-') {
					return 0, 0, 0, "", false
				}
			}
		}
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
		if !validPre(pre) {
			return 0, 0, 0, "", false
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return 0, 0, 0, "", false
	}
	var ok1, ok2, ok3 bool
	major, ok1 = parseNumeric(parts[0])
	minor, ok2 = parseNumeric(parts[1])
	patch, ok3 = parseNumeric(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return 0, 0, 0, "", false
	}
	return major, minor, patch, pre, true
}

// comparePre compares two well-formed pre-release strings per SemVer 2.0
// section 11. An empty string (a stable release) is greater than any
// pre-release. It returns -1, 0 or 1.
func comparePre(a, b string) int {
	switch {
	case a == b:
		return 0
	case a == "":
		return 1
	case b == "":
		return -1
	}
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		an, aNum := parseNumericLoose(as[i])
		bn, bNum := parseNumericLoose(bs[i])
		switch {
		case aNum && bNum:
			if an != bn {
				return cmpInt(an, bn)
			}
		case aNum:
			return -1 // numeric identifiers sort before alphanumeric ones
		case bNum:
			return 1
		default:
			if c := strings.Compare(as[i], bs[i]); c != 0 {
				return c
			}
		}
	}
	return cmpInt(len(as), len(bs))
}

// parseNumericLoose is like parseNumeric but compares arbitrarily long digit
// runs by length, so huge identifiers cannot overflow.
func parseNumericLoose(s string) (int, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	if len(s) > 9 {
		return 1<<31 - 1, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// IsDevBuild reports whether ver is not a release version (empty, "dev" or
// anything that is not SemVer): such builds are never updated or checked.
func IsDevBuild(ver string) bool {
	_, _, _, _, ok := ParseSemver(ver)
	return !ok
}

// IsNewer reports whether latest is a newer release than current.
// Non-semver current versions (e.g. "dev" or empty) always treat a valid
// stable latest release as newer. A pre-release is never offered to a user
// running a stable version.
func IsNewer(current, latest string) bool {
	lmaj, lmin, lpat, lpre, lok := ParseSemver(latest)
	if !lok {
		return false
	}
	cmaj, cmin, cpat, cpre, cok := ParseSemver(current)
	if !cok {
		return lpre == ""
	}
	if lpre != "" && cpre == "" {
		return false
	}
	if lmaj != cmaj {
		return lmaj > cmaj
	}
	if lmin != cmin {
		return lmin > cmin
	}
	if lpat != cpat {
		return lpat > cpat
	}
	return comparePre(lpre, cpre) > 0
}

// ExtractCodename extracts a trailing "(Codename)" from a release title such
// as "ufwi v0.3.0 (Link)".
func ExtractCodename(releaseName string) string {
	s := strings.TrimSpace(releaseName)
	if !strings.HasSuffix(s, ")") {
		return ""
	}
	open := strings.LastIndexByte(s, '(')
	if open < 0 {
		return ""
	}
	return strings.TrimSpace(s[open+1 : len(s)-1])
}

// FormatVersion formats a version string with an optional codename.
func FormatVersion(ver, codename string) string {
	ver = strings.TrimSpace(ver)
	codename = strings.TrimSpace(codename)
	if ver == "" {
		ver = "dev"
	}
	if codename == "" {
		return ver
	}
	return ver + " (" + codename + ")"
}
