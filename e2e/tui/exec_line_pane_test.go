package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestAnExecLineCannotActAsThePaneItNames: a line the daemon runs for exec is
// a daemon child, in no pane. Its environment is its own to set, so the
// TUIOS_PANE_ID it carries must not place it in that pane. Placed there, a
// pane without the respond grant answered another pane's prompt and reported
// its state through one exec call. The control is the same keys sent
// directly, which the respond grant refuses.
func TestAnExecLineCannotActAsThePaneItNames(t *testing.T) {
	term, base := attachClientBase(t)
	const sess = "e2e-ctrlp"
	script := filepath.Join(base, "victim.sh")
	if err := os.WriteFile(script, []byte(victimPrompt), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "new-window", "-s", sess, "victim", "--no-focus"); err != nil {
		t.Fatalf("new-window failed: %v\n%s", err, out)
	}
	ids := grantWindowIDs(t, base, sess)
	if len(ids) != 2 {
		t.Fatalf("want two windows, got %v", ids)
	}
	attacker, victim := ids[0], ids[1]
	var tr transcript
	defer tr.save(t, "exec-line-pane.txt")

	state := func() string {
		out, err := tuiosCLI(t, base, "get-agent-state", "--json", "-s", sess, "-w", victim)
		if err != nil {
			t.Fatalf("get-agent-state: %v\n%s", err, out)
		}
		var r struct {
			State string `json:"state"`
		}
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("get-agent-state json: %v\n%s", err, out)
		}
		return r.State
	}
	victimText := func() string {
		out, _ := tuiosCLI(t, base, "capture-pane", "-s", sess, "-w", victim)
		return out
	}
	fromAttacker := func(line, marker string) string {
		t.Helper()
		if out, err := tuiosCLI(t, base, "send-text", "-s", sess, "-w", attacker, "clear; "+line+"\n"); err != nil {
			t.Fatalf("send-text into B failed: %v\n%s", err, out)
		}
		var text string
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			text = strings.Join(strings.Fields(s.Text()), " ")
			return strings.Contains(text, marker+"=0") || strings.Contains(text, marker+"=1")
		}, uiTimeout); err != nil {
			t.Fatalf("B's line never finished: %v\n%s", err, term.Snapshot())
		}
		return text
	}

	if out, err := tuiosCLI(t, base, "send-text", "-s", sess, "-w", victim, "TUIOS_E2E_CLI="+tuiosBin+" bash "+script+"\n"); err != nil {
		t.Fatalf("start the victim: %v\n%s", err, out)
	}
	waitUntil(t, "the victim asks", uiTimeout, func() (bool, string) {
		text := victimText()
		return strings.Contains(text, "Allow the edit? [y/n]") && state() == "needs_input", text
	})

	control := fromAttacker(tuiosBin+" send-keys -s "+sess+" -w "+victim+" 'y Enter'; echo SK_\"EXIT\"=$?", "SK_EXIT")
	tr.add("control, B sends keys to A directly:\n%s", control)
	if !strings.Contains(control, "SK_EXIT=1") {
		t.Fatalf("setup: B's direct keys to A's prompt were not refused:\n%s", control)
	}

	ranKeys, ranMark := filepath.Join(base, "ran-keys"), filepath.Join(base, "ran-mark")
	keys := "TUIOS_PANE_ID=" + victim + " " + tuiosBin + " send-keys -s " + sess + " -w " + victim + " 'y Enter'; echo ran > " + ranKeys
	mark := "TUIOS_PANE_ID=" + victim + " " + tuiosBin + " set-agent-state -s " + sess + " -w " + victim + " working; echo ran > " + ranMark
	probe := fromAttacker(`k="`+keys+`"; m="`+mark+`"; `+tuiosBin+` call exec "{\"line\":\"$m\"}"; `+tuiosBin+` call exec "{\"line\":\"$k\"}"; echo EX_"EXIT"=$?`, "EX_EXIT")
	stayTrue(t, "the victim pane stays unanswered", time.Second, func() (bool, string) {
		text := victimText()
		return !strings.Contains(text, "ANSWERED") && state() == "needs_input", text
	})
	saveFrame(t, term, "exec-line-names-another-pane")
	tr.add("probe, B runs exec lines that set TUIOS_PANE_ID=A:\n%s", probe)
	for _, ran := range []string{ranKeys, ranMark} {
		if _, err := os.Stat(ran); err != nil {
			t.Fatalf("setup: an exec line did not run, so the probe checked nothing (%s: %v):\n%s", filepath.Base(ran), err, probe)
		}
	}
	tr.add("A's pane:\n%s", victimText())
	if strings.Contains(victimText(), "ANSWERED") {
		t.Errorf("ASSERTION: B (no respond) answered A's prompt through an exec line that set TUIOS_PANE_ID=A:\n%s", victimText())
	}
	if got := state(); got != "needs_input" {
		t.Errorf("ASSERTION: an exec line that set TUIOS_PANE_ID=A moved A's state to %q", got)
	}
}
