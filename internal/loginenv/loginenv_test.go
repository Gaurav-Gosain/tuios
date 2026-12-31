package loginenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMerge(t *testing.T) {
	base := []string{"PATH=/usr/bin", "HOME=/h", "TERM=xterm", "TUIOS_SOCKET=/s"}
	captured := []string{"PATH=/h/bin:/usr/bin", "HOME=/other", "GOPATH=/h/go", "TERM=dumb", "TUIOS_SOCKET=/x", "LD_PRELOAD=/e.so", "SHLVL=3"}
	got := Merge(base, captured)
	want := []string{"PATH=/h/bin:/usr/bin", "HOME=/h", "TERM=xterm", "TUIOS_SOCKET=/s", "GOPATH=/h/go"}
	if !slices.Equal(got, want) {
		t.Fatalf("Merge = %q, want %q", got, want)
	}
}

func TestParse(t *testing.T) {
	m := "MARK"
	out := []byte("motd noise" + m + "A=1\x00B=two words\x00bad key=x\x00\x00" + m + "trailing")
	got, err := parse(out, m)
	if err != nil || !slices.Equal(got, []string{"A=1", "B=two words"}) {
		t.Fatalf("parse = %q, %v", got, err)
	}
	if _, err := parse([]byte("no marker"), m); err == nil {
		t.Fatal("parse took output with no marker")
	}
}

// TestCaptureReadsTheInteractiveRC runs a real sh with ENV pointing at a
// startup file, as an interactive shell reads it, and checks the capture
// sees what the file exports and the capture marker variable.
func TestCaptureReadsTheInteractiveRC(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	rc := filepath.Join(t.TempDir(), "rc")
	if err := os.WriteFile(rc, []byte("export FROM_RC=yes\nexport SAW_CAPTURE=$TUIOS_ENV_CAPTURE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENV", rc)
	env, err := Capture(sh, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(env, "FROM_RC=yes") || !slices.Contains(env, "SAW_CAPTURE=1") {
		t.Fatalf("the capture missed the startup file: %q", env)
	}
}

// TestCaptureKillsAHungShell gives the shell a startup file that never
// ends. The capture must give up at its limit, and the child the file
// started must be gone.
func TestCaptureKillsAHungShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	rc := filepath.Join(dir, "rc")
	if err := os.WriteFile(rc, []byte("sleep 300 & echo $! > "+pidFile+"\nwhile :; do :; done\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENV", rc)
	start := time.Now()
	if _, err := Capture(sh, 500*time.Millisecond); err == nil {
		t.Fatal("a hung shell gave an environment")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the capture took %s, the limit is 500ms", took)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid := strings.TrimSpace(string(data))
	alive := func() bool {
		stat, err := os.ReadFile("/proc/" + pid + "/stat")
		return err == nil && !strings.Contains(string(stat), ") Z") && !strings.Contains(string(stat), ") X")
	}
	for deadline := time.Now().Add(2 * time.Second); alive(); {
		if time.Now().After(deadline) {
			t.Fatalf("the child %s of the hung shell is still alive", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestDropTakesAwayWhatTheShellAdds: a dropped name is in neither the
// environment of the process nor in what the captured login shell adds, and a
// name that is off the list again comes back from the capture.
//
// Negative control: without the filter in Environ, the captured value shows.
func TestDropTakesAwayWhatTheShellAdds(t *testing.T) {
	t.Setenv("DROP_OWN", "a")
	state.mu.Lock()
	was := state.env
	state.env = []string{"DROP_OWN=b", "DROP_SHELL=c"}
	state.mu.Unlock()
	t.Cleanup(func() {
		Drop(nil)
		state.env = was
	})
	if had := Drop([]string{"DROP_OWN", "DROP_SHELL"}); !slices.Equal(had, []string{"DROP_OWN"}) {
		t.Errorf("Drop took away %q", had)
	}
	if env := Environ(); slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "DROP_") }) {
		t.Errorf("a dropped name is still there: %q", env)
	}
	Drop([]string{"DROP_OWN"})
	if env := Environ(); !slices.Contains(env, "DROP_SHELL=c") {
		t.Error("a name that is off the list did not come back from the login shell")
	}
}
