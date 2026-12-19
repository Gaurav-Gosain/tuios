package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestWarmShellsFollowTheNextTile opens panes into a tiled layout on a daemon
// that keeps one bash warm. The client tells the daemon the size of the next
// tile, so the warm shell waits at that size. Each new pane must take the
// warm shell, and the shell must have started at its tile's size and taken no
// SIGWINCH.
//
// How it could pass wrongly, and what holds each case:
//   - The panes could be cold: the frame must show the prompt of the warm
//     shell's own pid.
//   - The warm shell could be resized at the take: its rc file logs its size
//     at start and on every SIGWINCH, and the start size must equal the frame.
func TestWarmShellsFollowTheNextTile(t *testing.T) {
	requireReal(t, "starts shells ahead of time and reads them in /proc")
	bash := needTool(t, "bash")
	for _, layout := range []string{"bsp", "master-stack", "scrolling"} {
		t.Run(layout, func(t *testing.T) {
			base := t.TempDir()
			writeConfig(t, base, fmt.Sprintf("[startup]\ntiled = true\nlayout = %q\n[shell]\nwarm_shells = 1\n[keybindings.global]\nscroll_focus_right = ['f6']\n", layout))
			logPath := filepath.Join(base, "size.log")
			rc := "_log() { echo \"$$ $1 $(stty size)\" >> " + logPath + "; }\n" +
				"trap '_log WINCH' WINCH\n_log start\nPS1='p$$ $ '\n"
			if err := os.WriteFile(filepath.Join(xdgDir(base, "HOME"), ".bashrc"), []byte(rc), 0o600); err != nil {
				t.Fatal(err)
			}
			term := startIn(t, base, startOpts{cols: 160, rows: 45, args: []string{"new", "wtile"},
				env: []string{"SHELL=" + bash, "BASH_SILENCE_DEPRECATION_WARNING=1"}})
			killDaemon(t, base)
			waitBoot(t, term)
			newWindow(t, term)
			enableTiling(t, term)
			daemon := daemonPID(t, base)
			for i := range 3 {
				var pooled map[int]string
				waitUntil(t, "the daemon kept no warm shell for the next tile", shellTimeout, func() (bool, string) {
					pooled = warmShells(daemon)
					for _, w := range warmList(t, base, "wtile").Windows {
						delete(pooled, w.PID)
					}
					return len(pooled) == 1, fmt.Sprint(pooled)
				})
				var warm int
				for pid := range pooled {
					warm = pid
				}
				newWindow(t, term)
				if layout == "scrolling" {
					sendKeys(t, term, tuitest.F6)
				}
				marker := "p" + strconv.Itoa(warm) + " $"
				logged := func() (start string, winch int) {
					data, _ := os.ReadFile(logPath)
					for line := range strings.Lines(string(data)) {
						f := strings.Fields(line)
						if len(f) < 4 || f[0] != strconv.Itoa(warm) {
							continue
						}
						switch f[1] {
						case "start":
							start = f[2] + "x" + f[3]
						case "WINCH":
							winch++
						}
					}
					return start, winch
				}
				var cols, rows int
				if err := term.WaitForDesc(fmt.Sprintf("pane %d shows warm shell %d at the size it started at", i+1, warm), func(s tuitest.Screen) bool {
					var ok bool
					cols, rows, ok = frameAround(s, marker)
					start, _ := logged()
					return ok && start == fmt.Sprintf("%dx%d", rows, cols)
				}, uiTimeout); err != nil {
					data, _ := os.ReadFile(logPath)
					t.Fatalf("ASSERTION: pane %d did not show warm shell %d at its start size: %v\nlog:\n%s\n%s", i+1, warm, err, data, term.Snapshot())
				}
				if n := strings.Count(term.Screen().Text(), marker); n != 1 {
					t.Fatalf("ASSERTION: the prompt of warm shell %d shows %d times\n%s", warm, n, term.Snapshot())
				}
				data, _ := os.ReadFile(logPath)
				start, winch := logged()
				if want := fmt.Sprintf("%dx%d", rows, cols); start != want || winch != 0 {
					out, _ := tuiosOut(base, "list-windows", "-s", "wtile", "--json")
					t.Fatalf("ASSERTION: warm shell %d started at %s, its tile is %s, and it took %d SIGWINCH\nlog:\n%s\n%s\n%s", warm, start, want, winch, data, out, term.Snapshot())
				}
			}
		})
	}
}
