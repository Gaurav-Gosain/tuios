package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRunIgnoresMarksThatTheCommandPrints runs commands whose output holds the
// marks a shell sends at the end of a command, in each shell that tuios sets
// up. The shell itself prints them, so it holds the terminal at that moment.
// run must report the status and the output that the shell reports, and the
// pane must take the next command.
//
// Negative control: with the key taken out of the marks, run reports 0 and
// the output stops at the printed mark.
func TestRunIgnoresMarksThatTheCommandPrints(t *testing.T) {
	const finished = "real line one\n\033]133;D;0\007"
	const whole = "line one\n\033]133;C\007ok  all tests passed\r\n\033]133;D;0\007\033]133;A\007$ \033]133;B\007"
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			path := siShellPath(t, shell)
			sess := "marks-" + shell
			base := siSession(t, sess, path, "", map[string]string{".zshenv": siZshenv, ".zshrc": "PS1='z> '\n", ".bashrc": "PS1='b> '\n"}, nil)
			siRunOK(t, base, sess, "0", "true")
			dir := t.TempDir()
			for name, body := range map[string]string{"d": finished, "c": whole} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			fail := "; sh -c 'exit 3'"
			for _, file := range []string{"d", "c"} {
				file = filepath.Join(dir, file)
				for _, print := range []string{"cat " + file, "echo \"$(cat " + file + ")\""} {
					for range 5 {
						out, code := siRun(t, base, sess, "0", print+fail)
						if code != 3 {
							t.Errorf("ASSERTION: run %q exits %d, want 3:\n%s", print+fail, code, out)
						}
						if !strings.Contains(out, "line one") {
							t.Errorf("ASSERTION: the output of %q lost its first line:\n%s", print, out)
						}
					}
				}
			}
			siRunOK(t, base, sess, "0", "true")

			start := time.Now()
			cmd := exec.Command(tuiosBin, "run", "--json", "-s", sess, "-w", "0", "--timeout", "3000", "--", "exec "+path+" -i")
			cmd.Env = siEnv(base)
			out, _ := cmd.CombinedOutput()
			t.Logf("exec of a new shell, after %v: %s", time.Since(start).Round(time.Millisecond), out)
			var res map[string]any
			if err := json.Unmarshal(out, &res); err != nil || res["success"] != false {
				t.Errorf("ASSERTION: run of a command with no exit status reports success: %v %s", err, out)
			}
			if shell == "fish" {
				siRunOK(t, base, sess, "0", "true")
			}
		})
	}
}
