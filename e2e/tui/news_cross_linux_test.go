package tuie2e

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

type newsUpgrade struct {
	t          *testing.T
	base, lead string
	image      daemonImage
	revision   string
	file       os.FileInfo
}

func startNewsUpgrade(t *testing.T, bin string, after time.Duration) *newsUpgrade {
	t.Helper()
	requireReal(t, "daemon upgrade execs another binary")
	setKnobs(t, "handoff=1", "news_gather_ms=3000")
	c := &newsUpgrade{t: t, base: t.TempDir()}
	writeConfig(t, c.base, fmt.Sprintf("[daemon]\nagent_detect_seconds = -1\nagent_stall_seconds = -1\n[agents]\nsilent_after = %q\n", after.String()))
	killDaemon(t, c.base)
	if out, err := tuiosCLIBinEnv(t, bin, c.base, nil, "start-server"); err != nil {
		t.Fatalf("start %s: %v\n%s", bin, err, out)
	}
	c.image = helloImage(t, c.base)
	c.checkImage(bin)
	c.lead = newCommandWindow(t, c.base, "crew", "lead", false, "sleep", "600")
	c.state(c.lead, "idle", "", "")
	return c
}

func (c *newsUpgrade) checkImage(bin string) {
	t := c.t
	t.Helper()
	img := c.image
	exe := executableOf(t, img.PID)
	file, err := os.Stat(fmt.Sprintf("/proc/%d/exe", img.PID))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(bin)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(file, want) || c.file != nil && os.SameFile(c.file, file) {
		t.Fatalf("daemon did not switch to %s, running %s", bin, exe)
	}
	c.file = file
	hello := mustCall(t, c.base, "hello", map[string]any{})
	version, err := tuiosCLIBinEnv(t, bin, c.base, []string{"NO_COLOR=1"}, "--version")
	first, _, _ := strings.Cut(version, "\n")
	_, commit, _ := strings.Cut(version, "Commit: ")
	c.revision, _, _ = strings.Cut(commit, "\n")
	t.Logf("daemon %+v, exe %s, inode %d, handoff %v, binary %s", img, exe, imageIno(t, img.PID), hello["handoff"], version)
	if err != nil || hello["instance"] != img.Instance || hello["handoff"] != float64(5) || img.Version == "" || !strings.Contains(first, img.Version) {
		t.Fatalf("expected %s serving handoff v5, version error %v, hello %v", bin, err, hello)
	}
}

func (c *newsUpgrade) upgrade(bin string, mixed bool) (time.Time, time.Time) {
	t := c.t
	t.Helper()
	before, rev := c.image, c.revision
	pids := panePIDs(t, c.base, "crew")
	if pids[c.lead] <= 1 {
		t.Fatalf("missing lead process: %v", pids)
	}
	for id, pid := range pids {
		if pid <= 1 {
			t.Fatalf("missing process for pane %s: %v", id, pids)
		}
	}
	start := time.Now()
	if _, out, err := daemonUpgrade(t, c.base, bin); err != nil {
		t.Fatalf("upgrade to %s: %v\n%s", bin, err, out)
	}
	c.image = awaitNewImage(t, c.base, before, 20*time.Second)
	end := time.Now()
	c.checkImage(bin)
	different := before.Version != c.image.Version || (rev != "" && c.revision != "" && rev != c.revision)
	if different != mixed {
		t.Fatalf("wrong build pair: %s (%s) -> %s (%s)", before.Version, rev, c.image.Version, c.revision)
	}
	after := panePIDs(t, c.base, "crew")
	t.Logf("handoff %v to %v, panes %v -> %v", start, end, pids, after)
	if before.PID != c.image.PID || !maps.Equal(pids, after) {
		t.Fatalf("daemon or pane restarted: %+v -> %+v", before, c.image)
	}
	return start, end
}

func (c *newsUpgrade) worker(parent, name string, script ...string) string {
	c.t.Helper()
	agent, args := "sleep", []string{"600"}
	if len(script) > 0 {
		agent, args = "bash", script
	}
	res := mustCall(c.t, c.base, "start-agent", map[string]any{
		"session": "crew", "name": name, "parent": parent, "agent": agent, "args": args, "news": "root", "no_wait": true,
	})
	id, _ := res["window_id"].(string)
	if id == "" {
		c.t.Fatalf("cannot start %s: %v", name, res)
	}
	return id
}

func (c *newsUpgrade) state(id, state, kind, message string) {
	c.t.Helper()
	res := mustCall(c.t, c.base, "set-agent-state", map[string]any{
		"session": "crew", "window": id, "harness": "claude-code", "state": state, "kind": kind, "message": message,
	})
	if res["applied"] != true {
		c.t.Fatalf("cannot set %s to %s: %v", id, state, res)
	}
}

func (c *newsUpgrade) row(id string) map[string]any {
	c.t.Helper()
	res := mustCall(c.t, c.base, "list-agents", map[string]any{"session": "crew"})
	rows, _ := res["agents"].([]any)
	for _, item := range rows {
		row := item.(map[string]any)
		if row["window_id"] == id {
			return row
		}
	}
	c.t.Fatalf("no agent %s in %v", id, res)
	return nil
}

func newsStamp(t *testing.T, item map[string]any, key string) time.Time {
	t.Helper()
	n, ok := item[key].(float64)
	if !ok || n <= 0 {
		t.Fatalf("missing %s in %v", key, item)
	}
	return time.Unix(0, int64(n))
}

func (c *newsUpgrade) mail() (string, time.Time) {
	c.t.Helper()
	res := mustCall(c.t, c.base, "read-agent-messages", map[string]any{"session": "crew", "to": c.lead, "peek": true, "limit": 100})
	messages, _ := res["messages"].([]any)
	var lines []string
	var latest time.Time
	for _, item := range messages {
		m := item.(map[string]any)
		if m["from"] == "tuios" {
			lines = append(lines, m["text"].(string))
			if at := newsStamp(c.t, m, "sent_at"); at.After(latest) {
				latest = at
			}
		}
	}
	return strings.Join(lines, "\n"), latest
}

func (c *newsUpgrade) awaitMail(word string) string {
	c.t.Helper()
	var text string
	waitUntil(c.t, "lead gets "+word, 20*time.Second, func() (bool, string) {
		text, _ = c.mail()
		return strings.Contains(text, word), text
	})
	return text
}

func (c *newsUpgrade) awaitSilence(id string, due time.Time) {
	c.t.Helper()
	waitUntil(c.t, "silence after "+due.String(), 20*time.Second+time.Until(due), func() (bool, string) {
		row := c.row(id)
		now := time.Now()
		if row["state"] == "unknown" && row["reason"] == "silent" {
			c.t.Logf("observed silence at %v, due %v", now, due)
			if now.Before(due) {
				c.t.Errorf("early silence: %v", row)
			}
			return true, ""
		}
		return false, fmt.Sprint(row)
	})
}

func checkUrgentMail(t *testing.T, text string) {
	t.Helper()
	for _, want := range []string{"Which file?", "waits on an approval", "build failed", "9am"} {
		if strings.Count(text, want) != 1 {
			t.Errorf("expected one %q in %q", want, text)
		}
	}
}

// TestNewsHandoffVersions checks mail that must flush before exec, and the
// silence clock of a working agent whose most recent hook changed no state.
func TestNewsHandoffVersions(t *testing.T) {
	old := os.Getenv("TUIOS_E2E_OLD_BIN")
	if old == "" {
		t.Skip("set TUIOS_E2E_OLD_BIN to the previous v5 binary")
	}
	old, err := filepath.Abs(old)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, from, to string
		back           bool
	}{
		{"old-to-new", old, tuiosBin, false},
		{"new-to-old", tuiosBin, old, false},
		{"immediate-downgrade", old, tuiosBin, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const after = 6 * time.Second
			c := startNewsUpgrade(t, tc.from, after)
			parent := c.worker(c.lead, "middle")
			c.state(parent, "idle", "", "")
			workers := []struct{ id, state, kind, message string }{
				{c.worker(parent, "ask"), "needs_input", "question", "Which file?"},
				{c.worker(parent, "approve"), "needs_input", "approval", "Approve?"},
				{c.worker(parent, "error"), "errored", "", "build failed"},
				{c.worker(parent, "limit"), "limit_reached", "", "resets 9am"},
			}
			clock := newCommandWindow(t, c.base, "crew", "clock", false, "sleep", "600")
			c.state(clock, "working", "", "")
			original := newsStamp(t, c.row(clock), "agent_state_at")
			c.awaitSilence(clock, original.Add(after))
			for _, w := range workers {
				c.state(w.id, "working", "", "")
			}
			refresh := mustCall(t, c.base, "set-agent-state", map[string]any{
				"session": "crew", "window": clock, "harness": "claude-code", "state": "idle", "if_state": "needs_input",
			})
			row := c.row(clock)
			heard := newsStamp(t, row, "last_heard_at")
			if refresh["applied"] != false || row["state"] != "working" || !newsStamp(t, row, "agent_state_at").Equal(original) || !heard.After(original.Add(after)) {
				t.Fatalf("need a fresh hook on a stale turn: %v, %v", refresh, row)
			}
			first := time.Now()
			for _, w := range workers {
				c.state(w.id, w.state, w.kind, w.message)
			}
			if text, _ := c.mail(); text != "" {
				t.Fatalf("already mailed before upgrade: %s", text)
			}
			start, end := c.upgrade(tc.to, true)
			if tc.back {
				c.upgrade(old, true)
			}
			text, sent := c.mail()
			checkUrgentMail(t, text)
			if sent.Before(start) || !sent.Before(first.Add(3*time.Second)) {
				t.Fatalf("cannot attribute mail to handoff: first report %v, upgrade %v, sent %v", first, start, sent)
			}
			t.Logf("first report %v, urgent mail %v: %s", first, sent, text)
			row = c.row(clock)
			stateAt := newsStamp(t, row, "agent_state_at")
			due := start.Add(after)
			switch {
			case tc.back:
				if stateAt.Before(start) || stateAt.After(end) {
					t.Errorf("downgrade lost the start of grace: %v outside [%v,%v]", stateAt, start, end)
				}
				due = stateAt.Add(after)
			case tc.to == old:
				if !stateAt.Equal(heard) {
					t.Errorf("old reader saw %v, want last report %v", stateAt, heard)
				}
				due = heard.Add(after)
			default:
				if !stateAt.Equal(original) || !newsStamp(t, row, "last_heard_at").Equal(original) {
					t.Errorf("adoption rewrote the old turn: %v", row)
				}
			}
			if row["state"] != "working" || !time.Now().Before(due) {
				t.Fatalf("cannot observe working during grace ending %v: %v", due, row)
			}
			c.awaitSilence(clock, due)
			text, _ = c.mail()
			checkUrgentMail(t, text)
		})
	}
}

func (c *newsUpgrade) openTurn() func() {
	t := c.t
	t.Helper()
	const sid = "aaaaaaaa-1111-4222-8333-444444444444"
	path := filepath.Join(atProjects(c.base), "demo", sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stamp := func() string { return time.Now().UTC().Format(time.RFC3339Nano) }
	appendLines(t, path,
		`{"type":"user","uuid":"q","timestamp":"`+stamp()+`","message":{"role":"user","content":"Inspect now"}}`,
		`{"type":"assistant","timestamp":"`+stamp()+`","message":{"id":"m1","role":"assistant","stop_reason":"tool_use","content":[{"type":"text","text":"Checking files"}]}}`)
	id := c.worker(c.lead, "held", "-c", `exec 3<"$1" && exec sleep 600`, "worker", path)
	pid := panePIDs(t, c.base, "crew")[id]
	fd := fmt.Sprintf("/proc/%d/fd/3", pid)
	waitUntil(t, "foreground process holds the transcript", 10*time.Second, func() (bool, string) {
		exe := executableOf(t, pid)
		return filepath.Base(exe) == "sleep" && sameFile(fd, path), exe
	})
	join := func() {
		res := mustCall(t, c.base, "set-agent-session", map[string]any{
			"session": "crew", "window": id, "harness": "claude-code", "agent_session_id": sid, "transcript_path": path,
		})
		if res["applied"] != true || res["transcript_refused"] != nil {
			t.Fatalf("transcript join failed: %v", res)
		}
	}
	c.state(id, "working", "", "")
	join()
	c.state(id, "done", "", "held-result")
	query := map[string]any{"session": "crew", "window": id}
	res := mustCall(t, c.base, "read-agent", query)
	open, _ := res["open_turn"].(map[string]any)
	if open["question"] != "Inspect now" || open["said"] != "Checking files" || open["key"] == "" || open["key"] == nil {
		t.Fatalf("need an open tool step: %v", res)
	}
	before := c.row(id)
	if before["state"] != "done" || before["completion_seq"] == nil || before["agent_session_id"] != sid {
		t.Fatalf("missing early completion: %v", before)
	}
	control := c.worker(c.lead, "control")
	flush := func(marker string) string {
		c.state(control, "working", "", "")
		c.state(control, "done", "", marker)
		return c.awaitMail(marker)
	}
	if text := flush("before-exec"); strings.Contains(text, "“held”") {
		t.Fatalf("the initial batch did not hold the open turn: %s", text)
	}
	return func() {
		t.Helper()
		if text := flush("after-exec"); strings.Contains(text, "“held”") {
			t.Errorf("announced an open turn before any new hook: %s", text)
		}
		appendLines(t, path, `{"type":"assistant","timestamp":"`+stamp()+`","message":{"id":"m2","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"Final answer"}]}}`)
		join()
		query["turn"] = open["key"]
		res := mustCall(t, c.base, "read-agent", query)
		turns, _ := res["turns"].([]any)
		if len(turns) != 1 || turns[0].(map[string]any)["answer"] != "Final answer" || res["open_turn"] != nil {
			t.Fatalf("same turn did not close: %v", res)
		}
		if row := c.row(id); row["state"] != "done" || row["completion_seq"] != before["completion_seq"] || row["agent_state_at"] != before["agent_state_at"] {
			t.Errorf("rejoin changed the completion: %v -> %v", before, row)
		}
		for _, marker := range []string{"after-answer", "next-batch"} {
			if text := flush(marker); strings.Count(text, "held-result") != 1 || strings.Count(text, "“held”") != 1 {
				t.Errorf("expected one held finish by %s: %s", marker, text)
			}
		}
	}
}

const newsCommandScript = `set -eu
report() {
    "$1" call "$2" "{\"session\":\"crew\",\"window\":\"$TUIOS_PANE_ID\",\"harness\":\"claude-code\",\"harness_pid\":$$,\"agent_session_id\":\"command\",$3}"
}
report "$1" set-agent-state '"state":"working"'
for n in 1 2; do
    report "$1" report-agent-activity '"activity":{"event":"tool","tool":"Bash","target":"head -n 1"}'
    echo "command-$n-ready"
    head -n 1
    report "$1" report-agent-activity '"activity":{"event":"tool_done","tool":"Bash","target":"head -n 1","ok":true}'
done
`

func (c *newsUpgrade) activity(id string) map[string]any {
	c.t.Helper()
	return mustCall(c.t, c.base, "agent-activity", map[string]any{"session": "crew", "window": id})
}

func (c *newsUpgrade) commandStart(id string, run int) (time.Time, time.Duration) {
	t := c.t
	t.Helper()
	waitHandoffPane(t, c.base, "crew", id, regexp.MustCompile(fmt.Sprintf("command-%d-ready", run)), 10*time.Second)
	var log map[string]any
	waitUntil(t, "verified command in the activity log", 10*time.Second, func() (bool, string) {
		log = c.activity(id)
		return strings.HasPrefix(fmt.Sprint(log["running"]), "runs head -n 1 for "), fmt.Sprint(log)
	})
	var stamps []time.Time
	for _, item := range log["entries"].([]any) {
		e := item.(map[string]any)
		if e["tool"] != "Bash" || e["target"] != "head -n 1" {
			continue
		}
		if len(stamps) == 1 {
			if e["kind"] != "tool_done" || e["ok"] != true {
				t.Fatalf("need a successful sample: %v", log)
			}
		} else if e["kind"] != "tool" {
			t.Fatalf("unexpected activity: %v", log)
		}
		stamps = append(stamps, newsStamp(t, e, "at"))
	}
	if len(stamps) != 2*run-1 {
		t.Fatalf("unexpected command history for run %d: %v", run, log)
	}
	if run == 1 {
		return stamps[0], 0
	}
	return stamps[2], stamps[1].Sub(stamps[0])
}

func (c *newsUpgrade) commandAge(id string, start time.Time, age time.Duration) {
	c.t.Helper()
	waitUntil(c.t, "command reaches "+age.String(), age+10*time.Second, func() (bool, string) {
		row := c.row(id)
		if row["state"] != "working" || !strings.HasPrefix(fmt.Sprint(row["running"]), "runs head -n 1 for ") {
			c.t.Fatalf("lost the running command before exec: %v", row)
		}
		return time.Since(start) >= age, fmt.Sprint(row["running"])
	})
}

// TestNewsHandoffCurrent keeps an open tool turn and a foreground command
// across the same exec. A completed command supplies the measured median.
// The next one already exceeds the default limit when the daemon changes.
func TestNewsHandoffCurrent(t *testing.T) {
	const after = 4 * time.Second
	c := startNewsUpgrade(t, tuiosBin, after)
	bin := copyTuios(t)
	closeTurn := c.openTurn()
	id := c.worker(c.lead, "command", "-c", newsCommandScript, "worker", tuiosBin)
	first, _ := c.commandStart(id, 1)
	c.commandAge(id, first, 2*after)
	typeInPane(t, c.base, "crew", id, "finish the sample")
	start, usual := c.commandStart(id, 2)
	due := start.Add(3 * usual)
	t.Logf("successful sample %v, second command %v, original deadline %v", usual, start, due)
	c.commandAge(id, start, 4*after)
	pid := panePIDs(t, c.base, "crew")[id]
	children := childCommands(t, pid)
	if len(children) != 1 || !strings.HasSuffix(children[0], " head -n 1") {
		t.Fatalf("missing foreground command: %v", children)
	}
	if text, _ := c.mail(); strings.Contains(text, "“held”") || strings.Contains(text, "“command”") {
		t.Fatalf("early notice before upgrade: %s", text)
	}
	began, _ := c.upgrade(bin, false)
	if got := childCommands(t, pid); len(got) != 1 || got[0] != children[0] {
		t.Fatalf("command process changed: %v -> %v", children, got)
	}
	row, log := c.row(id), c.activity(id)
	if !time.Now().Before(due) {
		t.Fatalf("handoff missed the observation window before %v", due)
	}
	for where, view := range map[string]map[string]any{"list": row, "log": log} {
		var seconds int
		if _, err := fmt.Sscanf(fmt.Sprint(view["running"]), "runs head -n 1 for %d seconds", &seconds); err != nil || seconds < int(4*after/time.Second) || view["state"] != "working" {
			t.Errorf("%s lost the running command or reset its age: %v", where, view)
		}
	}
	c.awaitSilence(id, due)
	if !time.Now().Before(began.Add(3 * usual)) {
		t.Errorf("warning waited for a fresh command deadline after exec")
	}
	t.Logf("foreground process %s before and after exec, list %v, activity %v", children[0], row["running"], log["running"])
	c.awaitMail("“command”")
	if text, sent := c.mail(); sent.Before(due) {
		t.Errorf("warning at %v before %v: %s", sent, due, text)
	}
	if got := childCommands(t, pid); len(got) != 1 || got[0] != children[0] {
		t.Errorf("foreground command absent at the warning: %v", got)
	}
	closeTurn()
	text, _ := c.mail()
	if strings.Count(text, "may need help") != 1 || strings.Count(text, "head -n 1") != 1 || strings.Contains(text, "sent no report") {
		t.Errorf("expected one command warning: %s", text)
	}
}
