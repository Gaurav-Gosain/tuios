package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const readAgentWorker = `T=@DIR@/aaaaaaaa-1111-4222-8333-444444444444.jsonl
say() { printf '%s\n' "$1" >> "$T"; }
hook() { printf '%s' "$1" | tuios agent-hook claude-code; }
say '{"type":"user","uuid":"q1","timestamp":"2026-12-23T10:00:00Z","message":{"content":"count the files"}}'
say '{"type":"assistant","timestamp":"2026-12-23T10:00:01Z","message":{"id":"m1","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"a private thought"},{"type":"text","text":"There are 42 files.\n\nNo file is empty."}]}}'
say '{"type":"user","uuid":"q2","timestamp":"2026-12-23T10:00:02Z","message":{"content":"now sort them"}}'
say '{"type":"assistant","timestamp":"2026-12-23T10:00:03Z","message":{"id":"m2","stop_reason":"tool_use","content":[{"type":"text","text":"I sort them first."}]}}'
hook '{"hook_event_name":"SessionStart","session_id":"aaaaaaaa-1111-4222-8333-444444444444","transcript_path":"'"$T"'","source":"startup"}'
hook '{"hook_event_name":"UserPromptSubmit","session_id":"aaaaaaaa-1111-4222-8333-444444444444","transcript_path":"'"$T"'","prompt":"now sort them"}'
printf '╭──────────╮\n│ sorting  │\n╰──────────╯\n'
while [ ! -e @DIR@/go ]; do sleep 0.1; done
say '{"type":"assistant","timestamp":"2026-12-23T10:00:05Z","message":{"id":"m3","stop_reason":"end_turn","content":[{"type":"text","text":"They are sorted."}]}}'
touch @DIR@/done
exec sleep 600
`

// TestALeadReadsItsWorker: a lead reads a fake harness from its own pane. While
// the second question is open it gets the first answer, whole, with its question,
// and apart from it the open one with the last thing that the worker said. After the final message it gets the second. No hook
// says that the turn ended.
//
// How it could pass wrongly, written down first:
//   - the text could come from the screen: the screen holds only the box;
//   - progress could count as the answer: the open turn has progress text.
func TestALeadReadsItsWorker(t *testing.T) {
	f := newChildBoundsFixture(t, "", nil)
	dir := filepath.Join(atProjects(f.base), "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := strings.ReplaceAll(readAgentWorker, "@DIR@", dir)
	if err := os.WriteFile(filepath.Join(f.base, "worker.sh"), []byte(script), 0o755); err != nil { //nolint:gosec // a pane runs it
		t.Fatal(err)
	}
	f.child("worker", "worker.sh", f.lead)
	waitUntil(t, "the worker works", 30*time.Second, func() (bool, string) {
		out, _ := tuiosCLI(t, f.base, "get-agent-state", "-s", f.sess, "-w", "worker")
		return strings.Contains(out, "working"), out
	})
	read := func(name string) string {
		t.Helper()
		out := filepath.Join(f.base, name+".out")
		f.typeIn(f.lead, "tuios read-agent -s "+f.sess+" -w worker > "+out+" 2>&1; echo RC=$? >> "+out)
		return waitForFileText(t, out, func(s string) bool { return strings.Contains(s, "RC=") }, name+" never finished")
	}
	got := read("first")
	for _, want := range []string{
		"worker: state working\nstill working, not an answer. The turn began ", "│ question: now sort them\n│ last said: I sort them first.\n---", "finished turn from claude-code, conversation aaaaaaaa-1111-4222-8333-444444444444, answered ",
		"│ question: count the files\n│ \n│ There are 42 files.\n│ \n│ No file is empty.\n---", "RC=0",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("ASSERTION: the first read lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "sorting") || strings.Contains(got, "private") {
		t.Errorf("ASSERTION: the first read holds the screen or thinking:\n%s", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the final message is in the file", 20*time.Second, func() (bool, string) {
		_, err := os.Stat(filepath.Join(dir, "done"))
		return err == nil, ""
	})
	if got := read("second"); !strings.Contains(got, "│ question: now sort them\n│ \n│ They are sorted.\n---") || strings.Contains(got, "not an answer") {
		t.Errorf("ASSERTION: the second read gives:\n%s", got)
	}
}
