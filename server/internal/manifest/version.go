package manifest

import (
	"strings"
)

// CompareVersions compares two semantic versions of the form
// MAJOR.MINOR.PATCH[-PRERELEASE]. It returns -1 if a < b, 0 if equal and 1 if
// a > b. Prerelease versions sort before their release (6.5.8-beta.1 < 6.5.8)
// and identifiers are compared numerically where both are numeric.
// Strings that do not parse fall back to lexicographic comparison so callers
// always get a total order.
func CompareVersions(a, b string) int {
	pa, oka := parseVersion(a)
	pb, okb := parseVersion(b)
	if !oka || !okb {
		return strings.Compare(a, b)
	}
	if c := compareNumeric(pa.core[0], pb.core[0]); c != 0 {
		return c
	}
	if c := compareNumeric(pa.core[1], pb.core[1]); c != 0 {
		return c
	}
	if c := compareNumeric(pa.core[2], pb.core[2]); c != 0 {
		return c
	}
	switch {
	case pa.pre == "" && pb.pre == "":
		return 0
	case pa.pre == "":
		return 1
	case pb.pre == "":
		return -1
	}
	return comparePrerelease(pa.pre, pb.pre)
}

type parsedVersion struct {
	core [3]string
	pre  string
}

func parseVersion(s string) (parsedVersion, bool) {
	if !versionRegex.MatchString(s) {
		return parsedVersion{}, false
	}
	var p parsedVersion
	pre := ""
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return parsedVersion{}, false
	}
	copy(p.core[:], parts)
	p.pre = pre
	return p, true
}

// compareNumeric compares non-negative decimal integers given as strings
// without overflowing.
func compareNumeric(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

func comparePrerelease(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, y := as[i], bs[i]
		xn, yn := isNumeric(x), isNumeric(y)
		switch {
		case xn && yn:
			if c := compareNumeric(x, y); c != 0 {
				return c
			}
		case xn && !yn:
			return -1
		case !xn && yn:
			return 1
		default:
			if c := strings.Compare(x, y); c != 0 {
				return c
			}
		}
	}
	switch {
	case len(as) < len(bs):
		return -1
	case len(as) > len(bs):
		return 1
	default:
		return 0
	}
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
