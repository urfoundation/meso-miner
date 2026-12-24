package urnettools

import (
	"strings"
	"testing"
	"time"
)

func TestIsDowngrade(t *testing.T) {
	cases := []struct {
		installed, target string
		want              bool
	}{
		{"v3.23.0-fix.36.0", "v3.23.0-fix.35.1", true},
		{"3.23.0-fix.36.0", "v3.23.0-fix.35.1", true},
		{"v3.23.0-fix.36.0", "v3.23.0-fix.36.0", false},
		{"v3.23.0-fix.35.1", "v3.23.0-fix.36.0", false},
		{"v3.23.0-fix.36.0-rc10", "v3.23.0-fix.36.0-rc9", true},
		{"v3.23.0-fix.36.0-rc9", "v3.23.0-fix.36.0-rc10", false},
		// a release candidate moves on to its final release
		{"v3.23.0-fix.36.0-rc1", "v3.23.0-fix.36.0", false},
		{"v3.23.0-fix.36.0-rc1", "v3.23.0-fix.35.1", true},
		// a calendar version is another numbering, so it cannot be ordered
		{"v2026.11.20-1103478850", "v3.23.0-fix.36.0", false},
		{"v2026.11.20-2", "v2026.11.14-1", true},
		{"dev", "v3.23.0-fix.36.0", false},
		{"", "v3.23.0-fix.36.0", false},
	}
	for _, c := range cases {
		if got := isDowngrade(c.installed, c.target); got != c.want {
			t.Errorf("isDowngrade(%q, %q) = %v, want %v", c.installed, c.target, got, c.want)
		}
	}
}

func offerRelease(t *testing.T, tag string) {
	t.Helper()
	asset, err := runningToolAssetName()
	if err != nil {
		t.Fatal(err)
	}
	info, at := cachedLatest, cachedLatestTime
	t.Cleanup(func() { cachedLatest, cachedLatestTime = info, at })
	cachedLatest = &releaseInfo{
		Tag:            tag,
		ProviderDigest: strings.Repeat("a", 64),
		Assets:         []releaseAsset{{Name: asset, Digest: "sha256:" + strings.Repeat("b", 64)}},
	}
	cachedLatestTime = time.Now()
}

func TestSelfUpdateDoesNotGoBackByItself(t *testing.T) {
	offerRelease(t, "v3.23.0-fix.35.1")
	old := ToolVersion
	ToolVersion = "v3.23.0-fix.36.0"
	t.Cleanup(func() { ToolVersion = old })

	out := captureStdout(t, func() {
		if err := cmdSelfUpdate(nil, false, true); err != nil {
			t.Error(err)
		}
	})
	if strings.Contains(out, "would update") || !strings.Contains(out, "--tag v3.23.0-fix.35.1") {
		t.Fatalf("automatic self-update to an older release:\n%s", out)
	}
	// an explicit --tag still goes back
	out = captureStdout(t, func() {
		if err := cmdSelfUpdate([]string{"--tag", "v3.23.0-fix.35.1", "--digest", strings.Repeat("a", 64)}, false, true); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "would update") {
		t.Fatalf("an explicit --tag did not go back:\n%s", out)
	}
}

func TestUpdateDoesNotGoBackByItself(t *testing.T) {
	offerRelease(t, "v3.23.0-fix.35.1")
	stubDiscovery(t, []Provider{{Unit: "urnetwork.service", User: "user", Binary: t.TempDir() + "/provider", Version: "v3.23.0-fix.36.0"}}, nil)

	out := captureStdout(t, func() {
		if err := cmdUpdate([]string{"--all"}, false, true); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "newer than") || !strings.Contains(out, "--tag v3.23.0-fix.35.1") {
		t.Fatalf("automatic update to an older release was not reported:\n%s", out)
	}
}

func TestUpdateExplicitTagAndURLGoBack(t *testing.T) {
	offerRelease(t, "v3.23.0-fix.35.1")
	stubDiscovery(t, []Provider{{Unit: "urnetwork.service", User: "user", Binary: t.TempDir() + "/provider", Version: "v3.23.0-fix.36.0"}}, nil)

	for name, args := range map[string][]string{
		"explicit tag": {"--all", "--tag", "v3.23.0-fix.35.1", "--digest", strings.Repeat("a", 64)},
		"explicit url": {"--all", "--url", "https://example.invalid/provider.tar.gz", "--digest", strings.Repeat("a", 64)},
	} {
		out := captureStdout(t, func() {
			if err := cmdUpdate(args, false, true); err != nil {
				t.Error(err)
			}
		})
		if strings.Contains(out, "newer than") {
			t.Fatalf("%s was refused as a downgrade:\n%s", name, out)
		}
	}
}

func TestUpdateKeepsOlderTool(t *testing.T) {
	offerRelease(t, "v3.23.0-fix.35.1")
	old := ToolVersion
	ToolVersion = "v3.23.0-fix.36.0"
	t.Cleanup(func() { ToolVersion = old })
	stubDiscovery(t, []Provider{{Unit: "urnetwork.service", User: "user", Binary: t.TempDir() + "/provider", Version: "v3.23.0-fix.35.0"}}, nil)

	out := captureStdout(t, func() {
		if err := cmdUpdate([]string{"--all"}, false, true); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "tool self-update skipped") || !strings.Contains(out, "newer than the latest release") {
		t.Fatalf("an older tool was not reported as kept:\n%s", out)
	}
}
