package urnettools

import (
	"strconv"
	"strings"
)

func compareVersionTags(v1, v2 string) int {
	v1 = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v1), "v"), "V")
	v2 = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v2), "v"), "V")
	parts1 := strings.FieldsFunc(v1, func(r rune) bool { return r == '.' || r == '-' || r == '_' })
	parts2 := strings.FieldsFunc(v2, func(r rune) bool { return r == '.' || r == '-' || r == '_' })
	for i := 0; i < len(parts1) && i < len(parts2); i++ {
		p1, p2 := parts1[i], parts2[i]
		n1, e1 := strconv.Atoi(p1)
		n2, e2 := strconv.Atoi(p2)
		switch {
		case e1 == nil && e2 == nil:
			if n1 < n2 {
				return -1
			}
			if n1 > n2 {
				return 1
			}
		case e1 == nil:
			return 1
		case e2 == nil:
			return -1
		default:
			if a, ok := rcNumber(p1); ok {
				if b, ok := rcNumber(p2); ok {
					if len(a) != len(b) {
						if len(a) > len(b) {
							return 1
						}
						return -1
					}
					if a > b {
						return 1
					}
					if a < b {
						return -1
					}
					continue
				}
			}
			if p1 < p2 {
				return -1
			}
			if p1 > p2 {
				return 1
			}
		}
	}
	if len(parts1) < len(parts2) {
		return -1
	}
	if len(parts1) > len(parts2) {
		return 1
	}
	return 0
}

// rcNumber returns the numeric part of a numbered release candidate.
func rcNumber(part string) (string, bool) {
	part = strings.ToLower(part)
	if !strings.HasPrefix(part, "rc") || len(part) == 2 {
		return "", false
	}
	n := part[2:]
	for _, c := range n {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	n = strings.TrimLeft(n, "0")
	return n, true
}

// sameReleaseVersion reports whether a binary's version stamp and a release
// tag name one release. The stamp is the tag the release was built from, but a
// stamp read from a binary's build info or an operator's --tag can differ from
// the tag in the leading "v" or in surrounding space, and a stamp that is
// empty never matches. Treating the spellings as different would reinstall a
// current binary, or fail the check that proves a new one is running.
func sameReleaseVersion(stamp, tag string) bool {
	stamp, tag = normalizeReleaseVersion(stamp), normalizeReleaseVersion(tag)
	return stamp != "" && stamp == tag
}

func normalizeReleaseVersion(version string) string {
	version = strings.TrimSpace(version)
	version = strings.TrimPrefix(version, "v")
	return strings.TrimPrefix(version, "V")
}
