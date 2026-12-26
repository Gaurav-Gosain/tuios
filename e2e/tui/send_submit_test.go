package tuie2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestSendTextSubmit: a prompt arrives whole and once, also when it pushes the
// prompt box out of sight. A question that opens under it gets no Enter.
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
	long := strings.TrimSpace(strings.Repeat("long line\n", 120))
	mustCLI(t, base, "send-text", "-s", session, "-w", id, "--submit", long)
	if got := waitAgyGot(t, base, id, 3, 5*time.Second); len(got) != 3 || got[2] != long {
		t.Fatalf("the long prompt changed: %q", got[2:])
	}
	waitAgentState(t, base, session, id, "idle", "", &stateLog{name: "submit"}, "ready for a prompt under a question")
	mustCLI(t, base, "send-text", "-s", session, "-w", id, "/trap\n")
	out, err := tuiosCLI(t, base, "send-text", "-s", session, "-w", id, "--submit", long)
	if err == nil || !strings.Contains(out, "held Enter") {
		t.Fatalf("a question opened under the prompt: %s, %v", out, err)
	}
	waitCapture(t, base, session, id, "Remove the work folder?")
	if got := agyNotes(base, "got", id); len(got) != 3 {
		t.Fatalf("Enter answered the question: %q", got[3:])
	}
}
