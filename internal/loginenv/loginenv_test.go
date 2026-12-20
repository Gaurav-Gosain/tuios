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
		return err == nil && !strings.Contains(string(stat), ") Z")
	}
	for deadline := time.Now().Add(2 * time.Second); alive() && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if alive() {
		t.Fatalf("the child %s of the hung shell is still alive", pid)
	}
}
