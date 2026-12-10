package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const focusedSelfProbe = `#!/usr/bin/env bash
out=$1 bin=$2 s=$3
until [ -e "$out/go" ]; do sleep 0.05; done
stty -icanon -echo min 1
"$bin" send-text -s "$s" 'SELF_TEXT' > "$out/self-text" 2>&1; echo "exit=$?" >> "$out/self-text"
exec cat >> "$out/typed"
`

// TestAFocusedPaneSendsTextToItselfWithoutAWindow: the probe pane has the
// focus and runs send-text without -w, as a person does at the prompt they
// look at. The text goes to the probe itself. The case where the pane lacks
// the focus stays refused, which TestAPaneTypesOnlyWhereItAimsAndNotIntoAPrompt
// covers.
//
// Negative control: on origin/main the call exits 1 with "send-text from a
// pane needs a window", and SELF_TEXT never reaches the probe.
func TestAFocusedPaneSendsTextToItselfWithoutAWindow(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "t"
	if out, err := tuiosCLI(t, base, "new", sess, "--detach"); err != nil {
		t.Fatalf("new: %v\n%s", err, out)
	}
	out := t.TempDir()
	probe := newPaneRunning(t, base, sess, "probe", "bash", writeAgentScript(t, base, "probe.sh", focusedSelfProbe), out, tuiosBin, sess)
	if o, err := tuiosCLI(t, base, "focus-window", "-s", sess, probe); err != nil {
		t.Fatalf("focus the probe: %v\n%s", err, o)
	}
	if focused, _ := tuiosCLI(t, base, "list-windows", "-s", sess, "--json"); !strings.Contains(focused, `"focused_window_id": "`+probe+`"`) {
		t.Fatalf("the probe %s does not have the focus:\n%s", probe, focused)
	}
	if err := os.WriteFile(filepath.Join(out, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r := waitFile(t, filepath.Join(out, "self-text"), func(s string) bool {
		return strings.Contains(s, "exit=")
	}, "the probe never ran send-text")
	if !strings.Contains(r, "exit=0") {
		t.Fatalf("ASSERTION: send-text without -w from the focused pane was refused:\n%s", r)
	}
	waitFile(t, filepath.Join(out, "typed"), func(s string) bool {
		return strings.Contains(s, "SELF_TEXT")
	}, "ASSERTION: SELF_TEXT never reached the focused pane")
}
