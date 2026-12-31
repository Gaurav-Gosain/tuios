package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/service"
	"golang.org/x/sys/unix"
)

func TestDoctorInstallOnMac(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	exe := filepath.Join(t.TempDir(), "tuios")
	if err := os.WriteFile(exe, []byte("fixture"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	path := filepath.Join(dir, "tuios")
	if err := os.Symlink("missing", path); err != nil {
		t.Fatal(err)
	}
	checkInstallPath(&out, exe)
	if !strings.Contains(out.String(), "Broken link") || !strings.Contains(out.String(), "cannot find") {
		t.Fatal(out.String())
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("other"), 0o755); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	checkInstallPath(&out, exe)
	checkPlatformInstall(&out, exe, true)
	checkAgentInstall(&out, exe, service.Status{Installed: true, Binary: "missing", Detail: "not loaded"})
	for _, want := range []string{"PATH selects", "verify downloads", "missing binary", "not loaded"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %s in %s", want, out.String())
		}
	}
}

func TestDoctorInstallQuarantine(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	exe := filepath.Join(dir, "quarantined")
	if err := os.WriteFile(exe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := unix.Setxattr(exe, "com.apple.quarantine", []byte("0081;00000000;Test;"), 0); err != nil {
		t.Skip(err)
	}
	var out bytes.Buffer
	checkPlatformInstall(&out, exe, true)
	if !strings.Contains(out.String(), "quarantine") {
		t.Fatal(out.String())
	}
}

func TestDoctorInstallRenamedBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var out bytes.Buffer
	checkInstallPath(&out, "/example/release-1")
	if !strings.Contains(out.String(), "link it as tuios") {
		t.Fatal(out.String())
	}
}

func TestDoctorInstallMissingConfigParent(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only folder")
	}
	parent := t.TempDir()
	dir := filepath.Join(parent, "missing", "tuios")
	var out bytes.Buffer
	checkConfigFolder(&out, dir)
	if out.Len() != 0 {
		t.Fatal(out.String())
	}
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(parent, 0o700) }()
	checkConfigFolder(&out, dir)
	if !strings.Contains(out.String(), "XDG_CONFIG_HOME") {
		t.Fatal(out.String())
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("doctor created a folder: %v", err)
	}
}

func TestDoctorInstallRemovedAgent(t *testing.T) {
	var out bytes.Buffer
	checkAgentInstall(&out, "tuios", service.Status{Detail: "not loaded"})
	if out.Len() != 0 {
		t.Fatalf("absent agent: %s", out.String())
	}
	checkAgentInstall(&out, "tuios", service.Status{Detail: "running", PID: 123})
	for _, want := range []string{"Save your work", "still loaded", "log out"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
}

func TestDoctorInstallConfigIsAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "my settings")
	if err := os.WriteFile(path, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	checkConfigFolder(&out, path)
	if !strings.Contains(out.String(), "XDG_CONFIG_HOME") {
		t.Fatalf("no warning for a file in place of the settings folder: %s", out.String())
	}
}
