package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

func recLine(t *testing.T, v map[string]any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

func assistantRec(t *testing.T, stop, cwd, version string) string {
	return recLine(t, map[string]any{
		"type": "assistant", "sessionId": "sess-1", "cwd": cwd, "version": version,
		"timestamp": "2026-08-16T10:00:00.000Z", "isSidechain": false,
		"message": map[string]any{
			"role": "assistant", "stop_reason": stop,
			"content": []any{map[string]any{"type": "text", "text": "invented"}},
		},
	})
}

func writeTranscript(t *testing.T, dir, name, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

type fakeWatch struct {
	mu   sync.Mutex
	cbs  map[string]func()
	fail bool
}

func newFakeWatch() *fakeWatch { return &fakeWatch{cbs: map[string]func(){}} }

func (f *fakeWatch) Watch(path, _ string, onChange func()) error {
	if f.fail {
		return errNoTranscriptWatcher
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cbs[path] = onChange
	return nil
}

func (f *fakeWatch) Unwatch(path, _ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.cbs, path)
}

func (f *fakeWatch) fire(path string) {
	f.mu.Lock()
	cb := f.cbs[path]
	f.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (f *fakeWatch) watching(path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.cbs[path]
	return ok
}

func TestJoinReadsTheTurnAndPublishesIt(t *testing.T) {
	s := newTestSessionWithWindow(t)
	win := s.GetState().Windows[0].ID
	w := newFakeWatch()
	s.SetTranscriptWatcher(w)

	dir := t.TempDir()
	path := writeTranscript(t, dir, "a.jsonl", assistantRec(t, "tool_use", "/p", "2.1.222"))
	if err := s.JoinAgentTranscript(win, "claude-code", path, true); err != nil {
		t.Fatal(err)
	}
	if got := s.GetState().Windows[0].AgentState; got != AgentStateWorking {
		t.Fatalf("state = %q, want working", got)
	}
	if s.agentClaimFor(win).source != AgentSourceTranscript {
		t.Fatalf("claim source = %q", s.agentClaimFor(win).source)
	}

	appendLine(t, path, assistantRec(t, "end_turn", "/p", "2.1.222"))
	w.fire(path)
	waitFor(t, "the debounced read to publish done", func() bool {
		return s.GetState().Windows[0].AgentState == AgentStateDone
	})
}

// end_turn is the whole point: it is the same fact the Stop hook reports, with
// no hook installed.
func TestEndTurnIsDoneAndNothingElseIsAsserted(t *testing.T) {
	s := newTestSessionWithWindow(t)
	win := s.GetState().Windows[0].ID
	s.SetTranscriptWatcher(newFakeWatch())

	dir := t.TempDir()
	path := writeTranscript(t, dir, "a.jsonl", assistantRec(t, "end_turn", "/p", "2.1.222"))
	if err := s.JoinAgentTranscript(win, "claude-code", path, true); err != nil {
		t.Fatal(err)
	}
	if got := s.GetState().Windows[0].AgentState; got != AgentStateDone {
		t.Fatalf("state = %q, want done", got)
	}
}

// A local command run at rest, such as /effort, is written as user records and
// starts no turn. When a look had read its picker as a prompt, reading those
// records as a turn moved the pane to working from outside it, which held the
// pane as still on the picker: every pane without respond was refused when it
// typed into a pane at rest.
func TestALocalCommandAtRestIsNoTurn(t *testing.T) {
	s := newTestSessionWithWindow(t)
	win := s.GetState().Windows[0].ID
	w := newFakeWatch()
	s.SetTranscriptWatcher(w)

	path := writeTranscript(t, t.TempDir(), "a.jsonl", "")
	if err := s.JoinAgentTranscript(win, "claude-code", path, true); err != nil {
		t.Fatal(err)
	}
	if _, applied, err := s.ApplyAgentReport(win, AgentReport{State: AgentStateNeedsInput, Kind: "question", Source: AgentSourceScreen, paneWroteAt: time.Now().UnixNano()}); err != nil || !applied {
		t.Fatalf("the look at the picker: applied=%v err=%v", applied, err)
	}

	local := func(content string) string {
		return recLine(t, map[string]any{
			"type": "user", "sessionId": "sess-1", "cwd": "/p", "version": "2.1.309",
			"timestamp": "2026-08-16T10:00:01.000Z", "isSidechain": false,
			"message": map[string]any{"role": "user", "content": content},
		})
	}
	appendLine(t, path, local("<command-name>/effort</command-name>")+local("<local-command-stdout>invented</local-command-stdout>"))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	w.fire(path)
	waitFor(t, "the read of the command's records", func() bool {
		s.transcripts.mu.Lock()
		defer s.transcripts.mu.Unlock()
		j := s.transcripts.joins[win]
		return j != nil && j.reader.Offset() == info.Size()
	})

	if got := s.GetState().Windows[0].AgentState; got != AgentStateNeedsInput {
		t.Errorf("state = %q after the local command, want needs_input until a look finds the picker gone", got)
	}
	if s.agentClaimFor(win).promptHold != 0 {
		t.Error("the local command held the pane as still on the picker")
	}
}

// The source must never claim needs_input. That signature is an inference that
// was never validated against a live permission prompt, and it is the one state
// that raises an alert, so a wrong one is worse than a missing one.
func TestTranscriptNeverAssertsNeedsInputOrIdle(t *testing.T) {
	s := newTestSessionWithWindow(t)
	win := s.GetState().Windows[0].ID
	for _, state := range []AgentState{AgentStateNeedsInput, AgentStateIdle, AgentStateErrored} {
		if s.applyTranscriptTurn(win, "claude-code", 99) {
			t.Fatal("an unknown turn published something")
		}
		if got := s.GetState().Windows[0].AgentState; got == state {
			t.Fatalf("transcript published %q", state)
		}
	}
}

// A vanished transcript is an agent that is not coming back. The claim goes with
// the file, or the pane holds its last known state against every weaker tier for
// the rest of its life.
func TestAVanishedFileGivesTheClaimBack(t *testing.T) {
	s := newTestSessionWithWindow(t)
	win := s.GetState().Windows[0].ID
	w := newFakeWatch()
	s.SetTranscriptWatcher(w)

	dir := t.TempDir()
	path := writeTranscript(t, dir, "a.jsonl", assistantRec(t, "tool_use", "/p", "2.1.222"))
	if err := s.JoinAgentTranscript(win, "claude-code", path, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s.readAgentTranscript(win)
	if !s.hasTranscriptJoin(win) {
		t.Fatal("a single missed read ended the join")
	}
	for range transcriptMissingLimit {
		s.readAgentTranscript(win)
	}
	if s.hasTranscriptJoin(win) {
		t.Fatal("the join outlived its file")
	}
	if s.agentClaimFor(win).source == AgentSourceTranscript {
		t.Fatal("the claim outlived its file")
	}
	if w.watching(path) {
		t.Fatal("the watch outlived its file")
	}
	if got := s.GetState().Windows[0].AgentState; got != AgentStateWorking {
		t.Fatalf("state = %q, want the last read left alone", got)
	}
	if _, applied, err := s.ApplyAgentReport(win, AgentReport{
		State: AgentStateNeedsInput, Source: AgentSourceScreen,
	}); err != nil || !applied {
		t.Fatalf("screen after the file went: %v applied=%v", err, applied)
	}
}

// The harness naming its own file is not something a directory search can
// improve on.
func TestAnExactJoinOutranksASearchedOne(t *testing.T) {
	s := newTestSessionWithWindow(t)
	win := s.GetState().Windows[0].ID
	s.SetTranscriptWatcher(newFakeWatch())
	dir := t.TempDir()
	searched := writeTranscript(t, dir, "searched.jsonl", assistantRec(t, "tool_use", "/p", "2.1.222"))
	exact := writeTranscript(t, dir, "exact.jsonl", assistantRec(t, "end_turn", "/p", "2.1.222"))

	if err := s.JoinAgentTranscript(win, "claude-code", searched, false); err != nil {
		t.Fatal(err)
	}
	if err := s.JoinAgentTranscript(win, "claude-code", exact, true); err != nil {
		t.Fatal(err)
	}
	if got := s.GetState().Windows[0].AgentState; got != AgentStateDone {
		t.Fatalf("state = %q, want the exact join's answer", got)
	}
	if err := s.JoinAgentTranscript(win, "claude-code", searched, false); err != nil {
		t.Fatal(err)
	}
	if got := s.GetState().Windows[0].AgentState; got != AgentStateDone {
		t.Fatalf("a search displaced an exact join: state = %q", got)
	}
}

// When notification is unavailable the join still works, driven by the pane's
// own output, and nothing is watched.
func TestAnUnwatchableJoinFallsBackToOutput(t *testing.T) {
	s := newTestSessionWithWindow(t)
	win := s.GetState().Windows[0].ID
	w := newFakeWatch()
	w.fail = true
	s.SetTranscriptWatcher(w)

	dir := t.TempDir()
	path := writeTranscript(t, dir, "a.jsonl", assistantRec(t, "tool_use", "/p", "2.1.222"))
	if err := s.JoinAgentTranscript(win, "claude-code", path, true); err != nil {
		t.Fatal(err)
	}
	if !s.transcriptFallbackDue(win) {
		t.Fatal("a join the watcher refused must be on the output fallback")
	}
	if got := s.GetState().Windows[0].AgentState; got != AgentStateWorking {
		t.Fatalf("state = %q: the join must still read once", got)
	}
	appendLine(t, path, assistantRec(t, "end_turn", "/p", "2.1.222"))
	s.readAgentTranscript(win)
	if got := s.GetState().Windows[0].AgentState; got != AgentStateDone {
		t.Fatalf("state = %q, want done from the output-driven read", got)
	}
}

// A watched join must not also read on output, or every machine with working
// notification would read each file twice.
func TestAWatchedJoinDoesNotReadOnOutput(t *testing.T) {
	s := newTestSessionWithWindow(t)
	win := s.GetState().Windows[0].ID
	s.SetTranscriptWatcher(newFakeWatch())
	dir := t.TempDir()
	path := writeTranscript(t, dir, "a.jsonl", assistantRec(t, "tool_use", "/p", "2.1.222"))
	if err := s.JoinAgentTranscript(win, "claude-code", path, true); err != nil {
		t.Fatal(err)
	}
	if s.transcriptFallbackDue(win) {
		t.Fatal("a watched join asked for output-driven reads too")
	}
}

func TestSearchVerifiesAgainstThePane(t *testing.T) {
	tr := &harness.Transcript{
		Reader: harness.ReaderJSONL,
		Dir:    "{home}/none", Glob: "*.jsonl",
		Verify: []string{"cwd", "version"},
	}
	dir := t.TempDir()
	writeTranscript(t, dir, "mine.jsonl", assistantRec(t, "tool_use", "/proj", "2.1.222"))
	writeTranscript(t, dir, "other-version.jsonl", assistantRec(t, "tool_use", "/proj", "2.1.100"))
	writeTranscript(t, dir, "other-cwd.jsonl", assistantRec(t, "tool_use", "/elsewhere", "2.1.222"))

	got, ok := searchTranscriptIn(dir, tr, "/proj", "2.1.222")
	if !ok || filepath.Base(got) != "mine.jsonl" {
		t.Fatalf("search = %q ok=%v, want mine.jsonl", got, ok)
	}
	if _, ok := searchTranscriptIn(dir, tr, "/proj", ""); ok {
		t.Fatal("joined without being able to check the version")
	}
}

// Two files that both verify means neither is used. A wrong join attributes one
// agent's state to another pane, which is a confident lie; no join is merely no
// state, and the pane behaves exactly as it did before this source existed.
func TestSearchRefusesWhenTwoCandidatesBothVerify(t *testing.T) {
	tr := &harness.Transcript{
		Reader: harness.ReaderJSONL,
		Dir:    "{home}/none", Glob: "*.jsonl",
		Verify: []string{"cwd", "version"},
	}
	dir := t.TempDir()
	writeTranscript(t, dir, "a.jsonl", assistantRec(t, "tool_use", "/proj", "2.1.222"))
	writeTranscript(t, dir, "b.jsonl", assistantRec(t, "end_turn", "/proj", "2.1.222"))
	if got, ok := searchTranscriptIn(dir, tr, "/proj", "2.1.222"); ok {
		t.Fatalf("search picked %q instead of refusing", got)
	}
}

// TestSearchSkipsThePastOfAFolder: a folder with many past conversations costs
// one stat for each old file, and the search still picks the file it picked
// when it read them all.
func TestSearchSkipsThePastOfAFolder(t *testing.T) {
	tr := &harness.Transcript{Reader: harness.ReaderJSONL, Dir: "{home}/none", Glob: "*.jsonl", Verify: []string{"cwd"}}
	dir := t.TempDir()
	started := time.Now().Add(-time.Hour)
	add := func(name, session string, first, last time.Time, pad int) string {
		body := ""
		for _, at := range []time.Time{first, last} {
			body += recLine(t, map[string]any{
				"type": "assistant", "sessionId": session, "cwd": "/proj", "version": "1",
				"timestamp": at.UTC().Format(time.RFC3339Nano),
				"message":   map[string]any{"stop_reason": "end_turn", "content": strings.Repeat("x", pad)},
			})
		}
		p := writeTranscript(t, dir, name, body)
		if err := os.Chtimes(p, last, last); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const past = 64
	for i := range past {
		at := started.Add(-time.Duration(i+1) * time.Hour)
		add(fmt.Sprintf("past%d.jsonl", i), fmt.Sprint("past", i), at, at, 60<<10)
	}
	newest := filepath.Join(dir, "past0.jsonl")
	search := func(own transcriptOwner) string {
		t.Helper()
		got, ok := searchOwnTranscriptIn(dir, tr, "/proj", "1", own)
		if ok != (got != "") {
			t.Fatalf("search = %q, %v", got, ok)
		}
		return got
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: search = %q, want %q", what, got, want)
		}
	}
	fresh := transcriptOwner{window: "w", started: started}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	want("only past files", search(fresh), "")
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > past*(8<<10) {
		t.Fatalf("a search of %d past files took %d bytes of memory", past, n)
	}

	older := add("older.jsonl", "older", started.Add(-time.Hour), started.Add(time.Minute), 1)
	want("an older conversation that another program goes on with", search(fresh), "")
	mine := add("mine.jsonl", "mine", started.Add(-time.Second), started.Add(-time.Second), 1)
	want("a file made as the agent started", search(fresh), mine)
	other := add("other.jsonl", "other", started.Add(time.Minute), started.Add(time.Minute), 1)
	want("two new files", search(fresh), "")
	fresh.taken = map[string]string{other: "elsewhere", mine: "w"}
	want("one of two is taken", search(fresh), mine)

	want("a resumed conversation", search(transcriptOwner{window: "w", started: started, resumed: "past7"}), filepath.Join(dir, "past7.jsonl"))
	for _, p := range []string{older, mine, other} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	want("the last conversation", search(transcriptOwner{window: "w", started: started, continued: true}), newest)
	want("no start time", search(transcriptOwner{window: "w"}), "")
}

func appendLine(t *testing.T, path, body string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(body); err != nil {
		t.Fatal(err)
	}
}
