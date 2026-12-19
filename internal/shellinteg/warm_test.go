package shellinteg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWarmScriptRoundTrips sources the variables file in each shell that is
// installed and reads the values back. Quotes, backslashes, dollars and a
// newline must arrive as they were, and an unset name must go.
func TestWarmScriptRoundTrips(t *testing.T) {
	value := "it's a \"test\" with \\ and $HOME and\na newline"
	for _, kind := range []string{"bash", "zsh", "fish"} {
		path, err := exec.LookPath(kind)
		if err != nil {
			continue
		}
		t.Run(kind, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "env")
			script := WarmScript(kind, []string{"WARM_A=" + value, "bad name=x"}, []string{"WARM_GONE"})
			if err := os.WriteFile(file, script, 0o600); err != nil {
				t.Fatal(err)
			}
			read := "source " + file + "; printf '%s|%s' \"$WARM_A\" \"${WARM_GONE-unset}\""
			if kind == "fish" {
				read = "source " + file + "; printf '%s|%s' \"$WARM_A\" (set -q WARM_GONE; and echo set; or echo unset)"
			}
			cmd := exec.Command(path, "-c", read)
			cmd.Env = append(os.Environ(), "WARM_GONE=1")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v: %s", kind, err, out)
			}
			if got := string(out); got != value+"|unset" {
				t.Fatalf("ASSERTION: %s read back %q", kind, got)
			}
			if strings.Contains(string(script), "bad name") {
				t.Fatal("ASSERTION: a name that is not a shell name reached the file")
			}
		})
	}
}

func TestWarmAddsTheHook(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	for _, kind := range []string{"bash", "zsh", "fish"} {
		cmd := exec.Command("/usr/bin/" + kind)
		cmd.Env = []string{"PATH=/usr/bin"}
		if !Warm(cmd, "/run/f") {
			t.Fatalf("ASSERTION: Warm refused %s", kind)
		}
		env := strings.Join(cmd.Env, "\n")
		if !strings.Contains(env, WarmEnv+"=/run/f") {
			t.Errorf("ASSERTION: %s has no %s", kind, WarmEnv)
		}
		switch kind {
		case "bash":
			if !strings.Contains(strings.Join(cmd.Args, " "), "--rcfile") || !strings.Contains(env, NoMarksEnv+"=1") {
				t.Errorf("ASSERTION: bash without the integration got %q %q", cmd.Args, cmd.Env)
			}
		case "zsh":
			if !strings.Contains(env, "ZDOTDIR=") || !strings.Contains(env, NoMarksEnv+"=1") {
				t.Errorf("ASSERTION: zsh without the integration got %q", cmd.Env)
			}
		case "fish":
			if !strings.Contains(strings.Join(cmd.Args, " "), "-C source") {
				t.Errorf("ASSERTION: fish got %q", cmd.Args)
			}
		}
	}
	if Warm(exec.Command("/bin/sh"), "/run/f") {
		t.Error("ASSERTION: Warm took sh, which has no hook")
	}
}
