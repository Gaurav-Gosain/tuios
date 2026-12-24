package tuie2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

type jobRow struct {
	Name    string `json:"name"`
	State   string `json:"state"`
	WaitsOn string `json:"waits_on"`
	Unread  bool   `json:"finished_unread"`
	Program []struct {
		State string `json:"state"`
	} `json:"program_status"`
}

func agentJobRow(t *testing.T, base, session, name string) jobRow {
	t.Helper()
	var res struct {
		Agents []jobRow `json:"agents"`
	}
	out := mustCLI(t, base, "list-agents", "-s", session, "--json")
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("list-agents: %v\n%s", err, out)
	}
	for _, r := range res.Agents {
		if r.Name == name {
			return r
		}
	}
	return jobRow{}
}

func waitJobRow(t *testing.T, base, session, name, what string, ok func(jobRow) bool) jobRow {
	t.Helper()
	var r jobRow
	waitUntil(t, what, 30*time.Second, func() (bool, string) {
		r = agentJobRow(t, base, session, name)
		b, _ := json.Marshal(r)
		return ok(r), string(b)
	})
	return r
}

// TestAnAgentAtRestWaitsOnItsJob: an agent sits at its prompt while its own
// background job runs, and still reports working. The list, the command and
// the header say that it waits on a job.
//
// How this could pass wrongly, written down first:
//   - The agent could rest because it reported so. It reports working for as
//     long as the job runs, and the test reads that report.
//   - The count could come from words of the agent. The job's own command holds
//     another count, and so does a prompt in the conversation above.
//   - The note could be there only until a client writes the layout back. The
//     test reads it again after a client came, changed a pane and left.
//   - A wide pane could be the only one that works. A narrow one has no count
//     in its footer.
//   - A turn could hide under the note. A turn beside the job reads working.
//   - The rest could count as a finished turn, and the end of the job not.
//   - The note could stay when the job is over.
//
// Negative controls (NEGATIVE_CONTROLS.md, An agent that waits on its job).
func TestAnAgentAtRestWaitsOnItsJob(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	buildFakeAgy(t, base)
	const session, name, job = "e2e-home", "builder", "1 background task"
	mustCLI(t, base, "new", session, "--detach")
	id := startFakeAgy(t, base, session, name)
	prompt := func(text string) {
		t.Helper()
		mustCLI(t, base, "send-text", "-s", session, "-w", id, text+"\n")
	}
	rests := func(r jobRow) bool { return r.State == "idle" && r.WaitsOn == job }

	prompt("list · 7 task(s) · /tasks")
	waitAgyGot(t, base, id, 1, 30*time.Second)
	waitCapture(t, base, session, id, "? for shortcuts")
	if r := waitJobRow(t, base, session, name, "the agent rests", func(r jobRow) bool { return r.State == "idle" }); r.WaitsOn != "" {
		t.Fatalf("a count in the conversation reads as %q", r.WaitsOn)
	}

	prompt("/job serve · 9 task(s) needs you")
	r := waitJobRow(t, base, session, name, "the agent waits on its job", rests)
	if len(r.Program) == 0 || r.Program[0].State != "working" {
		t.Fatalf("the agent reported %v, so the test proves nothing about a report of working", r.Program)
	}
	if out := mustCLI(t, base, "list-agents", "-s", session); !strings.Contains(out, "idle (waits on "+job+")") {
		t.Errorf("list-agents does not say that the agent waits:\n%s", out)
	}

	term := startIn(t, base, startOpts{args: []string{"attach", session}, cols: 160, rows: 45})
	waitText(t, term, "the client is attached", "1 task(s)")
	pause(t, "no sign on screen says a client that just booted is ready for keys", insertGuard)
	sendKeys(t, term, tuitest.Ctrl('b'), "i")
	waitUntil(t, "the agents view says that the agent waits", 15*time.Second, func() (bool, string) {
		s := term.Screen().Text()
		return strings.Contains(s, "waits on a job") && strings.Contains(s, "Waits on "+job), s
	})
	if s := term.Screen().Text(); strings.Contains(s, "Waits on 9") {
		t.Errorf("the job's own words are in the state:\n%s", s)
	}
	_ = term.Close()
	term = startIn(t, base, startOpts{args: []string{"attach", session}, cols: 80, rows: 24})
	waitUntil(t, "a narrow pane cuts the count from the footer", 15*time.Second, func() (bool, string) {
		s := capture(t, base, session, id)
		return strings.Contains(s, "? for shortcuts") && !strings.Contains(s, "1 task(s)"), s
	})
	pause(t, "a look at the narrow screen has its time", 2*time.Second)
	if r := agentJobRow(t, base, session, name); !rests(r) {
		t.Errorf("in a narrow pane the agent reads %+v", r)
	}
	_ = term.Close()
	mustCLI(t, base, "set-window", "-s", session, "-w", id, "--name", name)
	pause(t, "a write of the layout has its time", mailWakeWait)
	if r := agentJobRow(t, base, session, name); !rests(r) {
		t.Errorf("after a client came and went the agent reads %+v", r)
	}

	prompt("/long")
	waitJobRow(t, base, session, name, "a turn beside the job reads working", func(r jobRow) bool {
		return r.State == "working" && r.WaitsOn == ""
	})
	if r := waitJobRow(t, base, session, name, "the agent waits on its job again", rests); r.Unread {
		t.Errorf("an agent that waits on its job counts as finished: %+v", r)
	}

	prompt("/job")
	waitJobRow(t, base, session, name, "the agent is done with its job", func(r jobRow) bool {
		return r.WaitsOn == "" && r.State == "done" && r.Unread
	})
}
