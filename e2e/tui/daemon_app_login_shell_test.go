package tuie2e

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestDaemonAppReadsTheLoginShellsPath: a daemon the TUIOS Daemon app starts
// with no client behind it, as the login item or a person opening the app
// does, gets the PATH the person's login shell sets, for fish as for bash.
// LaunchServices gives an app a bare environment, and the panes and every
// agent the daemon starts inherit the daemon's PATH, so without this an agent
// in ~/.local/bin, which fish users add in config.fish, is "not installed".
//
// How it could pass wrongly, written down first:
//   - The PATH could come from the test's own environment: the launcher runs
//     with PATH=/usr/bin:/bin, and the folder the test looks for is only in
//     the shell's login file.
//   - The login file could be read and the arguments mangled: an argument
//     with a space and one that looks like an option must reach the target
//     as they were, and the bundle's own path has a space in it.
//   - fish could read config.fish without being a login shell: the line sits
//     behind `status is-login`.
//
// NEGATIVE CONTROL: without the fish case in runDaemonAppLauncher, the fish
// case gets the fixed PATH and fails; the bash case passes either way.
func TestDaemonAppReadsTheLoginShellsPath(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the TUIOS Daemon app exists only on macOS")
	}
	for _, c := range []struct {
		shell string
		file  string
		line  string
	}{
		{"fish", ".config/fish/config.fish", "if status is-login\n    set -gx PATH %s $PATH\nend\n"},
		{"bash", ".bash_profile", "PATH=%s:$PATH; export PATH\n"},
	} {
		t.Run(c.shell, func(t *testing.T) {
			shell, err := exec.LookPath(c.shell)
			if err != nil {
				t.Skipf("%s is not installed", c.shell)
			}
			base := t.TempDir()
			home := filepath.Join(base, "home")
			marker := filepath.Join(base, "login only", "bin")
			login := filepath.Join(home, c.file)
			if err := os.MkdirAll(filepath.Dir(login), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(marker, 0o755); err != nil {
				t.Fatal(err)
			}
			quoted := "'" + marker + "'"
			if err := os.WriteFile(login, []byte(strings.Replace(c.line, "%s", quoted, 1)), 0o644); err != nil {
				t.Fatal(err)
			}

			app := filepath.Join(base, "TUIOS Daemon.app")
			exe := filepath.Join(app, "Contents", "MacOS", "tuios-daemon-app")
			out := filepath.Join(base, "seen")
			target := filepath.Join(base, "stand in", "tuios")
			for _, d := range []string{filepath.Dir(exe), filepath.Join(app, "Contents", "Resources"), filepath.Dir(target)} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			bin, err := os.ReadFile(tuiosBin)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(exe, bin, 0o755); err != nil { //nolint:gosec // the bundle's executable
				t.Fatal(err)
			}
			script := "#!/bin/sh\n{ printf '%s\\n' \"$PATH\"; for a; do printf '<%s>' \"$a\"; done; echo; } > '" + out + "'\n"
			if err := os.WriteFile(target, []byte(script), 0o755); err != nil { //nolint:gosec // the stand-in runs
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(app, "Contents", "Resources", "tuios-path"), []byte(target+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			cmd := exec.Command(exe, "daemon", "--flag-like", "two words")
			cmd.Env = []string{
				"HOME=" + home,
				"SHELL=" + shell,
				"PATH=/usr/bin:/bin",
				"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
				"XDG_DATA_HOME=" + filepath.Join(base, "data"),
				"XDG_CACHE_HOME=" + filepath.Join(base, "cache"),
			}
			if b, err := cmd.CombinedOutput(); err != nil {
				log, _ := os.ReadFile(filepath.Join(home, "Library", "Logs", "tuios-daemon-app.log"))
				t.Fatalf("the launcher failed: %v\n%s\nlog:\n%s", err, b, log)
			}
			seen := waitForFileText(t, out, func(s string) bool { return strings.Contains(s, "<") }, "the stand-in never ran")
			saveText(t, c.shell+"-seen", seen)
			lines := strings.SplitN(strings.TrimSpace(seen), "\n", 2)
			if len(lines) != 2 {
				t.Fatalf("the stand-in wrote %q, want the PATH and the arguments", seen)
			}
			if !strings.Contains(":"+lines[0]+":", ":"+marker+":") {
				t.Errorf("ASSERTION: the daemon's PATH %q lacks %s, which only the %s login file adds", lines[0], marker, c.shell)
			}
			if want := "<daemon><--flag-like><two words>"; lines[1] != want {
				t.Errorf("ASSERTION: the daemon got the arguments %s, want %s", lines[1], want)
			}
		})
	}
}

// TestDaemonAppStaysTheDaemonsParent: the TUIOS Daemon app starts the daemon
// as its child and waits for it, so that the app stays the process macOS
// holds responsible for the panes. Since macOS 27.2 the Local Network check
// names that process by the code it runs now: an app that exec'd the ad-hoc
// signed tuios in place was seen as a.out, and panes got "No route to host"
// for local addresses (issue #2640). A signal that stops the app reaches the
// daemon, and the app exits with the daemon's status.
//
// How it could pass wrongly, written down first:
//   - The stand-in could be the app itself, exec'd in place: then its own PID
//     is the launcher's, and its parent is the test. The test compares both.
//   - The app could return before the daemon ends: the stand-in waits for a
//     signal, and the test checks that the app is still running first.
//   - The signal could reach the stand-in some other way: the test sends it
//     to the app's PID only, and the stand-in runs in a session of its own.
//
// NEGATIVE CONTROL: with syscall.Exec in runDaemonAppLauncher in place of
// superviseDaemon, the stand-in's PID is the app's and the test fails; with
// the signal forwarding removed, the stand-in never sees SIGTERM and the test
// fails on the wait.
func TestDaemonAppStaysTheDaemonsParent(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the TUIOS Daemon app exists only on macOS")
	}
	base := t.TempDir()
	app := filepath.Join(base, "TUIOS Daemon.app")
	exe := filepath.Join(app, "Contents", "MacOS", "tuios-daemon-app")
	target := filepath.Join(base, "stand in", "tuios")
	ids := filepath.Join(base, "ids")
	got := filepath.Join(base, "got")
	for _, d := range []string{filepath.Dir(exe), filepath.Join(app, "Contents", "Resources"), filepath.Dir(target)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bin, err := os.ReadFile(tuiosBin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, bin, 0o755); err != nil { //nolint:gosec // the bundle's executable
		t.Fatal(err)
	}
	script := "#!/bin/sh\n" +
		"trap 'echo TERM > \"$2\"; exit 3' TERM\n" +
		"echo \"$$ $PPID\" > \"$1\"\n" +
		"while :; do sleep 0.05; done\n"
	if err := os.WriteFile(target, []byte(script), 0o755); err != nil { //nolint:gosec // the stand-in runs
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "Contents", "Resources", "tuios-path"), []byte(target+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(base, "env")
	if err := os.WriteFile(envFile, []byte("HOME="+base+"\x00PATH=/usr/bin:/bin\x00"), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(exe, "--env-file", envFile, ids, got)
	cmd.Env = []string{"HOME=" + base, "PATH=/usr/bin:/bin"}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
	})

	seen := strings.Fields(waitForFileText(t, ids, func(s string) bool { return strings.Contains(s, "\n") }, "the stand-in never ran"))
	saveText(t, "ids", strings.Join(seen, " "))
	appPID := strconv.Itoa(cmd.Process.Pid)
	if len(seen) != 2 {
		t.Fatalf("the stand-in wrote %q, want its PID and its parent's", seen)
	}
	if seen[0] == appPID {
		t.Fatalf("ASSERTION: the stand-in runs as the app's own PID %s: the app exec'd it in place", appPID)
	}
	if seen[1] != appPID {
		t.Fatalf("ASSERTION: the stand-in's parent is %s, want the app %s", seen[1], appPID)
	}
	select {
	case err := <-exited:
		exited <- err
		t.Fatalf("ASSERTION: the app returned (%v) while the daemon still runs", err)
	default:
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		exited <- err
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 3 {
			t.Errorf("ASSERTION: the app ended with %v, want the stand-in's status 3", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ASSERTION: the app did not end within 10s of SIGTERM: the signal did not reach the daemon")
	}
	if b, _ := os.ReadFile(got); strings.TrimSpace(string(b)) != "TERM" {
		t.Errorf("ASSERTION: the stand-in saw %q, want TERM from the app", b)
	}
}
