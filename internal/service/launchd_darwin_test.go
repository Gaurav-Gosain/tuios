package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstallRefusesAHomeOfItsOwn is the macOS side of the bug where an e2e
// test wrote the person's real service: a process whose HOME is not the
// account's writes no agent into the real LaunchAgents and loads nothing.
func TestInstallRefusesAHomeOfItsOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s := Spec{Name: "tuios-daemon-unittest", Binary: "/usr/bin/true", Socket: filepath.Join(t.TempDir(), "s.sock")}
	real := filepath.Join(passwdHome(), "Library", "LaunchAgents", label(s.Name)+".plist")

	err := Install(s, true)
	if err == nil {
		t.Fatal("Install with a HOME of its own succeeded")
	}
	if !strings.Contains(err.Error(), "HOME="+home) {
		t.Errorf("the error does not name the HOME: %v", err)
	}
	if _, err := os.Stat(real); err == nil {
		t.Fatalf("Install wrote %s", real)
	}
	if entries, _ := os.ReadDir(filepath.Join(home, "Library", "LaunchAgents")); len(entries) > 0 {
		t.Error("Install wrote an agent under the test's HOME")
	}
	if err := Start(s.Name); err == nil {
		t.Error("Start with a HOME of its own succeeded")
	}
}

func TestInstallAgentKeepsRunningJob(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.plist")
	for _, st := range []Status{{Running: true}, {PID: 42}, {Detail: "starting"}} {
		err := installAgent(path, "new", st, func(args ...string) error {
			t.Fatalf("unexpected launchctl %v", args)
			return nil
		})
		if err == nil {
			t.Fatal("expected a refusal even after uninstall removed the file")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("agent file changed: %v", err)
		}
	}
}

func TestInstallAgentBootstrapFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.plist")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	var calls []string
	err := installAgent(path, "new", Status{Detail: "not running"}, func(args ...string) error {
		calls = append(calls, args[0])
		if args[0] == "bootstrap" {
			return os.ErrPermission
		}
		return nil
	})
	if err == nil || strings.Join(calls, ",") != "bootout,bootstrap" {
		t.Fatalf("calls %v, error %v", calls, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "old" {
		t.Fatalf("previous agent file = %q, error %v", b, err)
	}
}

func TestInstallAgentLoginAndCrashPolicy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := Spec{Name: DefaultName, Socket: "/tmp/test & demo/sock", Binary: "/Users/Example User/bin/tuios", Shell: "/bin/zsh"}
	path, text, err := Render(s)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "dev.tuios.tuios-daemon.plist" {
		t.Fatalf("unexpected agent path %q", path)
	}
	for _, want := range []string{"<key>RunAtLoad</key>\n\t<true/>", "<key>KeepAlive</key>", "<key>SuccessfulExit</key>\n\t\t<false/>", "test &amp; demo", "daemon --service"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %s", want, text)
		}
	}
	s.App = "/Users/Example User/Applications/TUIOS Daemon.app"
	_, text, err = Render(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "/usr/bin/open") || !strings.Contains(text, s.App) || strings.Contains(text, "KeepAlive") {
		t.Fatalf("unexpected app launch policy: %s", text)
	}
}
