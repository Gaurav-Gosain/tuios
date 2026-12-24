package session

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/shellinteg"
)

const warmPreexecRC = `
__bp_preexec_invoke_exec() {
	local f
	[[ -n ${__bp_mode-} ]] || return 0
	__bp_mode=
	for f in "${preexec_functions[@]}"; do "$f" "$BASH_COMMAND"; done
}
__bp_interactive_mode() { __bp_mode=on; }
preexec() { echo "trap:$1" >> "$OUT"; }
__bp_install() {
	trap '__bp_preexec_invoke_exec "$_"' DEBUG
	eval "local prior=(${__bp_trap_string-})"
	if [[ -n ${prior[2]-} ]]; then
		eval "__bp_original_debug_trap() { ${prior[2]}
}"
		preexec_functions+=(__bp_original_debug_trap)
	fi
	preexec_functions+=(preexec)
	PROMPT_COMMAND=${PROMPT_COMMAND/"$__bp_install_string"/:}
	if ((BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1))); then
		PROMPT_COMMAND+=(__bp_interactive_mode)
	else
		PROMPT_COMMAND+=$'\n__bp_interactive_mode'
	fi
	__bp_interactive_mode
}
__bp_install_string=$'__bp_trap_string="$(trap -p DEBUG)"\ntrap - DEBUG\n__bp_install'
PROMPT_COMMAND=$__bp_install_string
`

func warmTestBashes(t *testing.T) []string {
	t.Helper()
	var out, seen []string
	for _, name := range []string{"bash", "/bin/bash", "/usr/bin/bash"} {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil || slices.Contains(seen, real) {
			continue
		}
		seen = append(seen, real)
		out = append(out, path)
	}
	if len(out) == 0 {
		t.Skip("no bash")
	}
	return out
}

// TestWarmBashKeepsTheUsersDebugTrap: the warm hook of bash is a DEBUG trap,
// and bash has one. A user's own trap must neither keep the pane from its
// variables nor be lost at the take, whether the user's file sets it, the
// first prompt sets it, or bash-preexec does. warmPreexecRC stands in for the
// last: it sets its trap at the first prompt, keeps the trap it finds as one
// more preexec function, and calls preexec once for each prompt. The test runs
// against each bash the machine has, because macOS has bash 3.2 beside the one
// the user installs.
func TestWarmBashKeepsTheUsersDebugTrap(t *testing.T) {
	if !warmSupported {
		t.Skip("no warm pool on this platform")
	}
	const trap = `trap 'echo "trap:$BASH_COMMAND" >> "$OUT"' DEBUG`
	cases := []struct{ name, rc, keeps string }{
		{"no trap", "", ""},
		{"set by .bashrc", trap + "\n", "trap:$BASH_COMMAND"},
		{"set at the first prompt", "own_trap='" + strings.ReplaceAll(trap, "'", `'\''`) + "'\nPROMPT_COMMAND='eval \"${own_trap-}\"; unset own_trap'\n", "trap:$BASH_COMMAND"},
		{"bash-preexec", warmPreexecRC, "__bp_preexec_invoke_exec"},
	}
	for _, bash := range warmTestBashes(t) {
		for _, c := range cases {
			t.Run(bash+"/"+c.name, func(t *testing.T) {
				t.Setenv("XDG_STATE_HOME", t.TempDir())
				home := t.TempDir()
				out := filepath.Join(home, "out")
				if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte(c.rc), 0o600); err != nil {
					t.Fatal(err)
				}
				cmd := warmTestCmd(home, "HOME="+home, "OUT="+out)
				cmd.Path = bash
				args, _, ok := shellinteg.Setup(bash, cmd.Env)
				if !ok {
					t.Fatal("no shell integration for bash")
				}
				cmd.Args = append(cmd.Args, args...)

				p := newWarmPool()
				p.setDir(t.TempDir())
				p.setSize(1)
				t.Cleanup(p.Close)
				p.want("k", warmTemplate{answer: true, cmd: cmd, kind: "bash", w: 80, h: 24}, 0)
				deadline := time.Now().Add(20 * time.Second)
				var ws *warmShell
				for ws == nil {
					if time.Now().After(deadline) {
						t.Fatal("ASSERTION: the shell never got ready for a pane")
					}
					if ws = p.take("k"); ws == nil {
						time.Sleep(20 * time.Millisecond)
					}
				}
				t.Cleanup(func() { ws.discardAndWait(time.Second) })
				if err := ws.hand(append(slices.Clone(ws.env), envvars.PaneID+"=pane-1"), 80, 24, 0, 0); err != nil {
					t.Fatal(err)
				}
				go func() { _, _ = io.Copy(io.Discard, ws.pty) }()
				got := ""
				for i, line := range []string{
					`echo "first:$TUIOS_PANE_ID" >> "$OUT"; echo done0 >> "$OUT"`,
					`: second; echo done1 >> "$OUT"`,
					`{ trap -p DEBUG; declare -p PROMPT_COMMAND; echo done2; } >> "$OUT"`,
				} {
					if _, err := ws.pty.Write([]byte(line + "\r")); err != nil {
						t.Fatal(err)
					}
					done := "\ndone" + string(rune('0'+i)) + "\n"
					for !strings.Contains("\n"+got, done) {
						if time.Now().After(deadline) {
							t.Fatalf("the shell never ran %q; it wrote:\n%s", line, got)
						}
						time.Sleep(10 * time.Millisecond)
						b, _ := os.ReadFile(out)
						got = string(b)
					}
				}
				if !strings.Contains(got, "first:pane-1\n") {
					t.Errorf("ASSERTION: the first command did not see the pane's variables:\n%s", got)
				}
				if _, err := os.Stat(ws.envFile); !os.IsNotExist(err) {
					t.Errorf("ASSERTION: the variables file is still there: %v", err)
				}
				if ran := strings.Contains(got, "trap:: second"); ran != (c.keeps != "") {
					t.Errorf("ASSERTION: the user's trap ran for the second command = %v:\n%s", ran, got)
				}
				_, end, _ := strings.Cut(got, "done1\n")
				if set := strings.Contains(end, "\ntrap -- ") || strings.HasPrefix(end, "trap -- "); set != (c.keeps != "") || !strings.Contains(end, c.keeps) {
					t.Errorf("ASSERTION: the DEBUG trap after the take is not the user's:\n%s", end)
				}
				if strings.Contains(end, "__tuios_warm") {
					t.Errorf("ASSERTION: the warm hook is still in the shell:\n%s", end)
				}
			})
		}
	}
}
