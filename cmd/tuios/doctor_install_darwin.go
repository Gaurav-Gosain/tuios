package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/Gaurav-Gosain/tuios/internal/service"
	"github.com/adrg/xdg"
	"golang.org/x/sys/unix"
)

func checkPlatformInstall(out io.Writer, exe string, replaceable bool) {
	if _, err := unix.Getxattr(exe, "com.apple.quarantine", nil); err == nil {
		fmt.Fprintln(out, "macOS marked this binary for quarantine. Review its source before you reinstall it.")
	}
	if translated, _ := unix.SysctlUint32("sysctl.proc_translated"); translated == 1 {
		fmt.Fprintln(out, "Rosetta runs this build. Install the arm64 release to run it directly.")
	}
	if replaceable && unix.Access(filepath.Dir(exe), unix.W_OK) != nil {
		fmt.Fprintln(out, "The installation folder is read-only. Install tuios in a writable folder before you update it.")
	}
	checkConfigFolder(out, filepath.Join(xdg.ConfigHome, "tuios"))
	if !hasChecksumTool() {
		fmt.Fprintln(out, "The installer cannot verify downloads. Install shasum, sha256sum or sha256.")
	}
	if fi, err := os.Lstat(filepath.Join(filepath.Dir(exe), "tuios-web")); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		fmt.Fprintln(out, "The adjacent tuios-web is a link. Update it separately with its installer.")
	}
	checkAgentInstall(out, exe, service.InspectAgent(serviceName()))
	if app := defaultDaemonAppPath(); isDaemonApp(app) {
		if bin, err := daemonAppTarget(app); err != nil || !sameFile(bin, exe) {
			fmt.Fprintln(out, "The daemon app does not point to this binary. Run 'tuios daemon-app status' to check the path.")
		}
	}
}

func hasChecksumTool() bool {
	for _, name := range []string{"shasum", "sha256sum", "sha256"} {
		if _, err := exec.LookPath(name); err == nil {
			return true
		}
	}
	return false
}

func checkAgentInstall(out io.Writer, exe string, st service.Status) {
	if st.Running || st.PID != 0 {
		fmt.Fprintln(out, "The launch agent is running. Save your work in all panes before you stop the daemon or reinstall the service.")
	}
	if !st.Installed {
		if st.Detail != "" && st.Detail != "not loaded" {
			fmt.Fprintln(out, "The launch agent is still loaded after removal of its file. Save your work before you log out to unload it.")
		}
		return
	}
	if !sameFile(st.Binary, exe) {
		fmt.Fprintf(out, "The launch agent names a different or missing binary (%s). Check '%s' before you reinstall the service.\n", st.Binary, serverCommand("daemon service-status"))
	}
	if st.Detail == "not loaded" {
		fmt.Fprintf(out, "The launch agent is not loaded. Check '%s' or log in again.\n", serverCommand("daemon service-status"))
	}
}

func checkConfigFolder(out io.Writer, dir string) {
	parent := dir
	for {
		_, err := os.Stat(parent)
		if !os.IsNotExist(err) || filepath.Dir(parent) == parent {
			break
		}
		parent = filepath.Dir(parent)
	}
	if info, err := os.Stat(parent); err != nil || !info.IsDir() || unix.Access(parent, unix.W_OK|unix.X_OK) != nil {
		fmt.Fprintf(out, "Cannot write settings in %s. Check permissions or set XDG_CONFIG_HOME to a writable folder.\n", dir)
	}
	var fs unix.Statfs_t
	if unix.Statfs(parent, &fs) == nil && fs.Bavail == 0 {
		fmt.Fprintf(out, "The disk for %s is full. Free space before you save settings.\n", dir)
	}
}
