package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestNewAgentStartsBeforeTheAgentsAreRead presses ctrl+enter in the New
// agent sheet before tuios knows which agents are installed. The press waits
// and the agent starts by itself.
//
// How this could pass wrongly, written down first:
//   - The agents could be read before the press. The knob agents_read_hold_ms
//     holds the read for four seconds, and the test waits for the words that
//     say tuios still looks.
//
// Negative control, recorded in NEGATIVE_CONTROLS.md: before the change the
// sheet says to try again.
func TestNewAgentStartsBeforeTheAgentsAreRead(t *testing.T) {
	base, work, term := startWithKnob(t, "agents_read_hold_ms=4000")
	dir := artifactDir(t)
	windowManagementMode(t, term)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitText(t, term, "the agents view", "Agents", "New agent")
	sendKeys(t, term, "n")
	waitText(t, term, "the New agent sheet", "Where it works", "Start agent")
	sendKeys(t, term, "Say hello there")
	waitText(t, term, "the task of the agent", "Say hello there")
	sendKeys(t, term, tuitest.Key("\x1b[13;5u"))
	waitText(t, term, "the New agent sheet waits for the agents", "tuios looks for the agents")
	saveArtifact(t, term, dir, "agent-waits")
	savePNG(t, term.Screen(), hostPalette(t, ""), dir, "agent-waits")
	waitPaneCwd(t, base, "say-hello-there", work)
	alive(t, term, "after the starts")
}

func startWithKnob(t *testing.T, hold string) (base, work string, term *tuitest.Terminal) {
	t.Helper()
	base = t.TempDir()
	killDaemon(t, base)
	useShippedLooks(base)
	work = filepath.Join(base, "work")
	bin := filepath.Join(base, "bin")
	for _, d := range []string{work, bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script := strings.ReplaceAll(fakeFolderClaude, "__TUIOS__", tuiosBin)
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "new", "home", "--detach", "--cwd", work); err != nil {
		t.Fatalf("create session home: %v\n%s", err, out)
	}
	term = startIn(t, base, startOpts{args: []string{"attach", "home"}, cols: 160, rows: 45, shippedLooks: true,
		env: []string{"PATH=" + bin + string(os.PathListSeparator) + agentFreePath("/usr/bin", "/bin"), "TERM=xterm-256color", "COLORTERM=truecolor", "TUIOS_KITTY_GRAPHICS=0",
			knob(hold)}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	return base, work, term
}
