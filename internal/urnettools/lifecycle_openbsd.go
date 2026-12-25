package urnettools

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// OpenBSD lifecycle: an rc.d(8) script in /etc/rc.d driven by rcctl(8), plus
// the cron-driven auto-update shared with FreeBSD (lifecycle_bsd_cron_unix.go).
//
// rcctl is the OpenBSD analogue of systemctl. `rcctl enable <svc>` adds a
// non-base service to pkg_scripts in /etc/rc.conf.local, which is what
// setAutoStart toggles. FreeBSD's sysrc and `service` commands do not exist.

// bsdServiceRunFn runs a service-control command. Package var so tests can
// intercept the invocation without a live rc.d.
var bsdServiceRunFn = func(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

// openbsdRcctl runs `rcctl <args...>`, escalating through doas or sudo when the
// caller is not root, and returns the command output.
func openbsdRcctl(args ...string) ([]byte, error) {
	_, hasDoas := exec.LookPath("doas")
	_, hasSudo := exec.LookPath("sudo")
	_, configErr := os.Stat("/etc/doas.conf")
	name, argv, err := openbsdRcctlArgv(os.Geteuid(), openbsdDoasUsable(hasDoas, configErr), hasSudo == nil, args...)
	if err != nil {
		return nil, err
	}
	return bsdServiceRunFn(name, argv...)
}

// openbsdRequireRcScript returns an error unless an rc.d script exists for the
// service. rcctl enable would otherwise add a service that does not exist to
// pkg_scripts, and every boot would then report it as failed.
func openbsdRequireRcScript(p Provider, service string) error {
	path := openbsdRcScriptPath(service)
	if err := openbsdCheckScript(path, p.Binary); err != nil {
		return fmt.Errorf("rc.d script %s for provider %s: %w", path, providerLabel(p), err)
	}
	return nil
}

// openbsdServicePID uses the rc.d runfile and the same process match as rc.subr.
// Zero is a stopped service, -1 one whose state is not known.
var openbsdServicePID = func() int {
	data, err := os.ReadFile("/var/run/rc.d/urnetwork")
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		return -1
	}
	return openbsdManagedPID(string(data), func(table, pattern string) ([]byte, error) {
		return openbsdLookupResult(execWithTimeout(5*time.Second, "pgrep", "-T", table, "-xf", pattern))
	})
}

// openbsdRequireManaged accepts only the provider rc.d manages. A running row
// must be the uniquely matched process. A stopped row (from discoverStopped)
// is accepted only while rc.d matches no process at all.
func openbsdRequireManaged(p Provider) error {
	if p.Supervisor == "openbsd-rcd" && !p.Running && p.PID == 0 && openbsdServicePID() == 0 {
		return nil
	}
	if p.Supervisor != "openbsd-rcd" || p.PID <= 0 || openbsdServicePID() != p.PID {
		return fmt.Errorf("%s is not the uniquely matched rc.d-managed provider; refusing service action", providerLabel(p))
	}
	return nil
}

// bsdServiceControl runs `rcctl <action> <name>` for the provider's rc.d
// service. The name is shared with FreeBSD so the generic call sites in
// update, start, stop, restart and uninstall need no OpenBSD branch of their own.
func bsdServiceControl(p Provider, action string) error {
	if p.Binary == "" {
		return fmt.Errorf("%s has no provider binary; refusing service action", providerLabel(p))
	}
	if err := openbsdRequireManaged(p); err != nil {
		return err
	}
	service := bsdRcServiceName(p.Binary)
	if err := openbsdRequireRcScript(p, service); err != nil {
		return err
	}
	out, err := openbsdRcctl(action, service)
	if err != nil {
		return fmt.Errorf("rcctl %s %s: %w (%s)", action, service, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// setAutoStart enables or disables boot-time start with rcctl.
func setAutoStart(p Provider, on bool) error {
	service := bsdRcServiceName(p.Binary)
	if err := openbsdRequireRcScript(p, service); err != nil {
		return err
	}
	action := "disable"
	if on {
		action = "enable"
	}
	if out, err := openbsdRcctl(action, service); err != nil {
		return fmt.Errorf("auto-start %s: rcctl %s %s: %w (%s)",
			providerLabel(p), action, service, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// cleanupLifecycle is retained for the shared platform interface.
func cleanupLifecycle(p Provider) { _ = cleanupOpenBSDLifecycle(p) }

// The process was already stopped and checked by stopProviderUnixBeforeUninstall.
// A provider that was started by hand has no service to disable, so only its
// update schedule goes. An installed service is not its own and stays.
func cleanupOpenBSDLifecycle(p Provider) error {
	if p.Supervisor != "openbsd-rcd" {
		if err := removeBSDUpdateCron(p); err != nil {
			return fmt.Errorf("remove auto-update cron entry: %w", err)
		}
		return nil
	}
	if openbsdServicePID() != 0 {
		return fmt.Errorf("service identity is not a stopped managed provider; refusing cleanup")
	}
	service := bsdRcServiceName(p.Binary)
	if err := openbsdRequireRcScript(p, service); err != nil {
		if handled, cleanupErr := openbsdCleanupMissingScript(err, func() error { return removeBSDUpdateCron(p) }); handled || cleanupErr != nil {
			return cleanupErr
		}
	}
	if out, err := openbsdRcctl("disable", service); err != nil {
		return fmt.Errorf("rcctl disable %s: %w (%s)", service, err, strings.TrimSpace(string(out)))
	}
	if err := removeBSDUpdateCron(p); err != nil {
		return fmt.Errorf("remove auto-update cron entry: %w", err)
	}
	return nil
}

// renderOpenBSDStatus runs `rcctl check <name>`, the OpenBSD equivalent of
// `systemctl status <unit>`. It is installed into the shared seam so `status`
// prefers the real service view and falls back to the panel only when this
// returns an error. check needs no privilege.
func renderOpenBSDStatus(p Provider) error {
	service := bsdRcServiceName(p.Binary)
	if err := openbsdRequireRcScript(p, service); err != nil {
		return err
	}
	cmd := exec.Command("rcctl", "check", service)
	cmd.Stdout = stdoutWriter()
	cmd.Stderr = stderrWriter()
	return cmd.Run()
}

func init() {
	cleanupLifecycleFn = cleanupOpenBSDLifecycle
	renderSystemctlStatus = renderOpenBSDStatus
}
