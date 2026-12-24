package urnettools

import (
	"strconv"
	"strings"
)

// isDowngrade reports whether moving from installed to target goes back to an
// older release. It is false when the two cannot be ordered: an unknown or "dev"
// stamp, or a calendar version against a fix-line version. A release candidate
// is older than its final release.
func isDowngrade(installed, target string) bool {
	installedBase, installedPre, installedOK := releaseOrder(installed)
	targetBase, targetPre, targetOK := releaseOrder(target)
	if !installedOK || !targetOK || isCalendarVersion(installedBase) != isCalendarVersion(targetBase) {
		return false
	}
	switch compareVersionTags(targetBase, installedBase) {
	case -1:
		return true
	case 1:
		return false
	}
	if installedPre == "" || targetPre == "" {
		// equal, or a candidate moving to the final release
		return targetPre != "" && installedPre == ""
	}
	return compareVersionTags(targetPre, installedPre) < 0
}

// releaseOrder splits a version into its release part and its pre-release part.
// ok is false for a stamp that does not start with a number.
func releaseOrder(version string) (base, pre string, ok bool) {
	base = strings.TrimPrefix(strings.TrimSpace(version), "v")
	base = strings.TrimPrefix(base, "V")
	if base == "" || base[0] < '0' || base[0] > '9' {
		return "", "", false
	}
	if at := preReleaseTagRE.FindStringIndex(base); at != nil {
		base, pre = base[:at[0]], strings.Trim(base[at[0]:], "-._")
	}
	return base, pre, true
}

func isCalendarVersion(base string) bool {
	parts := strings.FieldsFunc(base, func(r rune) bool {
		return r == '.' || r == '-' || r == '_'
	})
	if len(parts) == 0 {
		return false
	}
	year, _ := strconv.Atoi(parts[0])
	return year >= 2000
}
