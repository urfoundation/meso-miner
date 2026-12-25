package urnettools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A provider started by hand has no rc.d service. Its uninstall removes only
// the update schedule and must not touch the installed service.
func TestOpenBSDBareCleanupRemovesOnlyCron(t *testing.T) {
	oldRun := bsdServiceRunFn
	t.Cleanup(func() { bsdServiceRunFn = oldRun })
	bsdServiceRunFn = func(name string, args ...string) ([]byte, error) {
		t.Errorf("ran %s %v for a provider without a service", name, args)
		return nil, nil
	}
	for _, fail := range []bool{false, true} {
		name := "success"
		if fail {
			name = "cron failure"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			// echo, not printf: the OpenBSD sh has no printf builtin and PATH below holds only this directory.
			script := "#!/bin/sh\nif [ \"$1\" = -l ]; then\n  echo '0 1 * * * update # urnet-tools auto-update urnetwork'\n  echo '# mine'\n  echo\n  echo '0 2 * * * other'\nelse\n  /bin/cat \"$1\" > \"$CRON_OUTPUT\"\nfi\n"
			if fail {
				script = "#!/bin/sh\nexit 1\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "crontab"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			output := filepath.Join(dir, "output")
			t.Setenv("PATH", dir)
			t.Setenv("CRON_OUTPUT", output)
			err := cleanupOpenBSDLifecycle(Provider{Binary: "/usr/local/bin/urnetwork"})
			if fail {
				if err == nil || !strings.Contains(err.Error(), "remove auto-update cron entry") {
					t.Fatalf("expected cron cleanup error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(got), "0 2 * * * other\n") || strings.Contains(string(got), "auto-update") {
				t.Fatalf("unexpected crontab: %q", got)
			}
		})
	}
}
