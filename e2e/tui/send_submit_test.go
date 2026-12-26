package tuie2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSendTextSubmit(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	buildFakeAgy(t, base)
	const session = "e2e-submit"
	mustCLI(t, base, "new", session, "--detach")
	id := startFakeAgy(t, base, session, "worker")
	text := strings.Repeat("check the build ", 40) + "\nreport the result"
	out := mustCLI(t, base, "send-text", "-s", session, "-w", id, "--submit", text)
	if !strings.Contains(out, "The prompt was typed and taken.") || !strings.Contains(out, "--answer-to q") {
		t.Fatalf("no proof or prompt ID in %q", out)
	}
	if got := waitAgyGot(t, base, id, 1, 5*time.Second); len(got) != 1 || got[0] != text {
		t.Fatalf("the first prompt changed: %q", got)
	}
	waitAgentState(t, base, session, id, "idle", "", &stateLog{name: "submit"}, "ready for another prompt")
	out = mustCLI(t, base, "send-text", "-s", session, "-w", id, "--submit", "--json", "second")
	var res struct {
		ID    string
		Taken bool
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || !res.Taken || res.ID == "" {
		t.Fatalf("no proof in JSON: %s", out)
	}
	if got := waitAgyGot(t, base, id, 2, 5*time.Second); len(got) != 2 || got[1] != "second" {
		t.Fatalf("the second prompt changed: %q", got)
	}
	waitAgentState(t, base, session, id, "idle", "", &stateLog{name: "submit"}, "ready for a long prompt")
	out, err := tuiosCLI(t, base, "send-text", "-s", session, "-w", id, "--submit", strings.Repeat("long line\n", 120))
	if err == nil || !strings.Contains(out, "held Enter") || !strings.Contains(out, "cannot see the full input box") {
		t.Fatalf("missing box after paste: %s, %v", out, err)
	}
	if got := agyNotes(base, "got", id); len(got) != 2 {
		t.Fatalf("Enter went to a pane without a visible box: %q", got)
	}
}
