package urnettools

import "testing"

func TestCompareStatusVersionTags(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"v3.23.0-fix.36.0-rc9", "v3.23.0-fix.36.0-rc10", -1},
		{"v3.23.0-fix.36.0-rc10", "v3.23.0-fix.36.0-rc9", 1},
		{"v2026.11.9-10-meso", "v2026.11.10-2-meso", -1},
		{"v2026.11.10-10-meso", "v2026.11.10-2-meso", 1},
		{" V2026.11.10 ", "v2026.11.10", 0},
		{"1.2-rc", "1.2-1", -1},
		{"1.2", "1.2.1", -1},
	} {
		if got := compareVersionTags(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersionTags(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSameReleaseVersionAcceptsStampSpellings(t *testing.T) {
	for _, tc := range []struct {
		stamp, tag string
		same       bool
	}{
		{"v3.23.0-fix.35.6", "v3.23.0-fix.35.6", true},
		{"3.23.0-fix.35.6", "v3.23.0-fix.35.6", true},
		{" v3.23.0-fix.35.6\n", "v3.23.0-fix.35.6", true},
		{"V3.23.0-fix.35.6", "v3.23.0-fix.35.6", true},
		{"v3.23.0-fix.35.5", "v3.23.0-fix.35.6", false},
		{"v3.23.0-fix.35.6+dirty", "v3.23.0-fix.35.6", false},
		{"", "v3.23.0-fix.35.6", false},
		{"", "", false},
	} {
		if got := sameReleaseVersion(tc.stamp, tc.tag); got != tc.same {
			t.Errorf("sameReleaseVersion(%q, %q) = %v, want %v", tc.stamp, tc.tag, got, tc.same)
		}
	}
}
