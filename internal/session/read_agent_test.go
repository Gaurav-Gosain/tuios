package session

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	convA = "aaaaaaaa-1111-4222-8333-444444444444"
	convB = "bbbbbbbb-1111-4222-8333-444444444444"
)

func ccRecord(t *testing.T, id, question, answer string) string {
	t.Helper()
	out := recLine(t, map[string]any{"type": "user", "uuid": id, "timestamp": "2026-12-23T10:00:00Z", "message": map[string]any{"content": question}})
	if answer != "" {
		out += recLine(t, map[string]any{"type": "assistant", "timestamp": "2026-12-23T10:00:05Z", "message": map[string]any{
			"id": "m" + id, "stop_reason": "end_turn", "content": []any{map[string]any{"type": "thinking", "thinking": "private thought"}, map[string]any{"type": "text", "text": answer}},
		}})
	}
	return out
}

func joinRecord(t *testing.T, sess *Session, window, harnessID, format, conversation, body string) {
	t.Helper()
	path := writeTranscript(t, filepath.Join(t.TempDir(), "p"), conversation+".jsonl", body)
	if err := sess.JoinAgentTranscriptAs(window, harnessID, format, path, true); err != nil {
		t.Fatal(err)
	}
}

func agentInPane(t *testing.T, d *Daemon, sess *Session, window, name, script string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	runAgentInPane(t, d, sess, window, name, path)
	inFront(t, d, sess, window, path)
}

func inFront(t *testing.T, d *Daemon, sess *Session, window, arg string) {
	t.Helper()
	w, _ := findWindowState(sess.GetState(), window)
	eventually(t, "the program is in front", 5*time.Second, func() bool {
		info, running := d.foregroundResolver(sess)(w.PTYID)
		return running && (arg == "" && info.atShell() && plainShell(info) || arg != "" && !info.atShell() && strings.Contains(strings.Join(info.argv, " "), arg))
	})
}

func readTurns(t *testing.T, resp map[string]any) []map[string]any {
	t.Helper()
	rows, _ := result(t, resp)["turns"].([]any)
	out := make([]map[string]any, len(rows))
	for i, r := range rows {
		out[i], _ = r.(map[string]any)
	}
	return out
}

// TestReadAgentHasTheRightsOfCapturePane: over every grant, both scopes of a
// connection and two link policies, a caller may read an agent exactly when it
// may capture the pane.
//
// Negative control: with the scope of read-agent set to scopeOpen, a pane
// without the read grant reads and this fails.
func TestReadAgentHasTheRightsOfCapturePane(t *testing.T) {
	d, sp, a1, a2, b1 := scopeFixture(t)
	for _, w := range []struct{ session, window string }{{"a", a2}, {"b", b1}} {
		joinRecord(t, d.manager.GetSession(w.session), w.window, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "k", "Q", "the answer"))
	}
	asked := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	ids := map[string]string{}
	for _, w := range []struct{ session, window string }{{"a", a2}, {"b", b1}} {
		ids[w.window] = d.notePrompt(d.manager.GetSession(w.session), w.window, "Q")
		d.queue.sent.typing(ids[w.window], "Q", asked)
	}
	same := func(what string, call func(verb string, p map[string]any) map[string]any) {
		t.Helper()
		for _, target := range []map[string]any{{"session": "a", "window": a2}, {"session": "b", "window": b1}} {
			captured := call("capture-pane", target)
			read := call("read-agent", map[string]any{"session": target["session"], "window": target["window"], "turn": convA + ".k"})
			if (captured["error"] == nil) != (read["error"] == nil) {
				t.Errorf("%s in session %s: capture-pane gives %v, read-agent gives %v", what, target["session"], captured["error"], read["error"])
			}
			if read["error"] == nil && !strings.Contains(jsonParams(read), "the answer") {
				t.Errorf("%s in session %s gives %v", what, target["session"], read)
			}
			id := ids[target["window"].(string)]
			byID := call("read-agent", map[string]any{"session": target["session"], "window": target["window"], "answer_to": id})
			if (captured["error"] == nil) != (byID["error"] == nil) {
				t.Errorf("%s in session %s: capture-pane gives %v, read-agent with answer_to gives %v", what, target["session"], captured["error"], byID["error"])
			}
			if byID["error"] == nil && !strings.Contains(jsonParams(byID), "the answer") {
				t.Errorf("%s in session %s gives %v for its prompt", what, target["session"], byID)
			}
			if bare := call("read-agent", map[string]any{"answer_to": id}); bare["error"] == nil && captured["error"] != nil {
				t.Errorf("%s in session %s cannot capture the pane, and reads %v by the ID alone", what, target["session"], bare)
			}
		}
	}
	same("the person", func(verb string, p map[string]any) map[string]any { return callP(dialVerb(t, sp), t, verb, p) })
	for _, allow := range [][]string{{config.LinkAllowList}, {config.LinkAllowMail}} {
		d.SetLinkPolicies(map[string]config.HostConfig{"*": {Allow: allow}})
		same(fmt.Sprint("a link with ", allow), func(verb string, p map[string]any) map[string]any { return callP(dialLink(t, sp), t, verb, p) })
	}
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	for _, g := range []Grants{0, GrantRead, GrantWrite, GrantFan, GrantRead | GrantFan, GrantAdmin} {
		d.manager.grants.set(a1, &g)
		same("a pane with "+g.String(), func(verb string, p map[string]any) map[string]any { return callP(dialVerb(t, sp), t, verb, p) })
	}
	c := dialVerb(t, sp)
	restrict(t, c, map[string]any{"scope": "own", "read_only": true})
	same("a restricted connection", func(verb string, p map[string]any) map[string]any { return callP(c, t, verb, p) })
}

// TestReadAgentGivesTheLastFinishedAnswer: the answer comes with its question
// and its record, a later open question is named, and no hook text and no
// thinking gets in.
func TestReadAgentGivesTheLastFinishedAnswer(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	call := func(p map[string]any) map[string]any {
		p["session"], p["window"] = "s", w
		return callP(dialVerb(t, sp), t, "read-agent", p)
	}
	if code := errCode(t, call(map[string]any{})); code != ErrVerbNoTranscript {
		t.Errorf("a shell pane answers %s", code)
	}
	agentInPane(t, d, sess, w, "claude", "sleep 600\n")
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA,
		ccRecord(t, "k1", "First", "one")+ccRecord(t, "k2", "Second", "two\nlines, API_KEY=abcdef123456")+ccRecord(t, "k3", "Third", ""))
	result(t, callP(dialVerb(t, sp), t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "done", "harness": "claude-code",
		"activity": map[string]any{"event": "turn_end", "text": "a text from a hook"}}))

	resp := call(map[string]any{})
	turns := readTurns(t, resp)
	if len(turns) != 1 || turns[0]["question"] != "Second" || turns[0]["answer"] != "two\nlines, API_KEY=[redacted]" || turns[0]["conversation"] != convA || turns[0]["harness"] != "claude-code" {
		t.Errorf("the last answer is %v", turns)
	}
	if res := result(t, resp); res["open_turn"].(map[string]any)["question"] != "Third" || res["untrusted"] != true || strings.Contains(jsonParams(resp), "thought") || strings.Contains(jsonParams(resp), "hook") {
		t.Errorf("the reply is %v", res)
	}
	turns = readTurns(t, call(map[string]any{"list": 5}))
	if len(turns) != 2 || turns[0]["question"] != "First" || turns[0]["answer"] != nil {
		t.Fatalf("the list is %v", turns)
	}
	if got := readTurns(t, call(map[string]any{"turn": turns[0]["key"]})); got[0]["answer"] != "one" {
		t.Errorf("the key gives %v", got)
	}
	if got := call(map[string]any{"turn": convA + ".k3"}); result(t, got)["open_turn"] == nil || len(readTurns(t, got)) != 0 {
		t.Errorf("an open turn gives %v", got)
	}
	if code := errCode(t, call(map[string]any{"turn": "nothing"})); code != ErrVerbInvalidParams {
		t.Errorf("an unknown key answers %s", code)
	}
}

// TestANewConversationHasOnlyItsOwnTurns: after a new conversation, and after
// another agent in the same pane, the old answer needs its key. Before the
// first question of the new agent there is no answer.
//
// Negative control: with isCurrent always true, Codex is given Claude's answer.
func TestANewConversationHasOnlyItsOwnTurns(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	c := dialVerb(t, sp)
	call := func(p map[string]any) map[string]any {
		p["session"], p["window"] = "s", w
		return callP(c, t, "read-agent", p)
	}
	state := func(harnessID, conversation string) {
		result(t, callP(c, t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "idle", "harness": harnessID, "agent_session_id": conversation, "session_start": true}))
	}
	agentInPane(t, d, sess, w, "claude", "sleep 600\n")
	state("claude-code", convA)
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "k1", "Old", "OLD"))
	if got := readTurns(t, call(map[string]any{})); got[0]["answer"] != "OLD" {
		t.Fatalf("the first conversation gives %v", got)
	}
	state("claude-code", convB)
	if resp := call(map[string]any{}); strings.Contains(jsonParams(resp), "OLD") {
		t.Errorf("a new conversation with no file gives %v", resp)
	}
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convB, ccRecord(t, "k2", "New", ""))
	if resp := call(map[string]any{}); strings.Contains(jsonParams(resp), "OLD") || len(readTurns(t, resp)) != 0 {
		t.Errorf("a new conversation gives %v", resp)
	}
	if got := readTurns(t, call(map[string]any{"turn": convA + ".k1"})); got[0]["answer"] != "OLD" || got[0]["conversation"] != convA {
		t.Errorf("the old key gives %v", got)
	}
	state("claude-code", convA)
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "k1", "Old", "OLD"))
	result(t, callP(c, t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "none"}))
	result(t, callP(c, t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "idle", "harness": "codex"}))
	if resp := call(map[string]any{}); strings.Contains(jsonParams(resp), "OLD") {
		t.Errorf("a new agent in the pane gives %v", resp)
	}
}

// TestReadAgentListsAConversationOnce: the agent goes back to an earlier
// conversation. The list has each turn once.
//
// Negative control: with the joined file left in the earlier ones, "Old" is
// there twice.
func TestReadAgentListsAConversationOnce(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	c := dialVerb(t, sp)
	agentInPane(t, d, sess, w, "claude", "sleep 600\n")
	dir := filepath.Join(t.TempDir(), "p")
	paths := map[string]string{
		convA: writeTranscript(t, dir, convA+".jsonl", ccRecord(t, "k1", "Old", "OLD")),
		convB: writeTranscript(t, dir, convB+".jsonl", ccRecord(t, "k2", "New", "NEW")),
	}
	for _, conversation := range []string{convA, convB, convA} {
		result(t, callP(c, t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "idle", "harness": "claude-code", "agent_session_id": conversation, "session_start": true}))
		if err := sess.JoinAgentTranscriptAs(w, "claude-code", "claude-code-jsonl", paths[conversation], true); err != nil {
			t.Fatal(err)
		}
	}
	var questions []any
	for _, turn := range readTurns(t, callP(c, t, "read-agent", map[string]any{"session": "s", "window": w, "list": 5})) {
		questions = append(questions, turn["question"])
	}
	if len(questions) != 2 || questions[0] != "New" || questions[1] != "Old" {
		t.Errorf("the list has %v, want New and Old", questions)
	}
}

// TestAnotherProgramHasNoOldAnswer: when the agent ends and its shell, or a new
// agent that wrote nothing yet, is in front, the default read gives no old
// work. It names --list, and the list has the old turn.
//
// Negative control: with frontWrote always true, each read gives OLD.
func TestAnotherProgramHasNoOldAnswer(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	c := dialVerb(t, sp)
	call := func(p map[string]any) map[string]any {
		p["session"], p["window"] = "s", w
		return callP(c, t, "read-agent", p)
	}
	state := func() {
		result(t, callP(c, t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "idle", "harness": "claude-code"}))
	}
	stop := filepath.Join(t.TempDir(), "stop")
	agentInPane(t, d, sess, w, "claude", "while [ ! -e "+stop+" ]; do sleep 0.05; done\n")
	state()
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "k1", "Old", "OLD"))
	if got := readTurns(t, call(map[string]any{})); len(got) != 1 || got[0]["answer"] != "OLD" {
		t.Fatalf("the agent that wrote the file gives %v", got)
	}
	none := func(what string) {
		t.Helper()
		resp := call(map[string]any{})
		if strings.Contains(jsonParams(resp), "OLD") || !strings.Contains(jsonParams(resp), "has not answered yet") || !strings.Contains(jsonParams(resp), "--list 10") {
			t.Errorf("%s gives %v", what, resp)
		}
		if got := readTurns(t, call(map[string]any{"list": 5})); len(got) != 1 || got[0]["key"] != convA+".k1" {
			t.Errorf("%s lists %v", what, got)
		}
	}
	if err := os.WriteFile(stop, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	inFront(t, d, sess, w, "")
	none("a shell")
	exitEditor := filepath.Join(t.TempDir(), "exit-editor")
	agentInPane(t, d, sess, w, "editor", "while [ ! -e "+exitEditor+" ]; do sleep 0.05; done\n")
	none("an editor")
	if err := os.WriteFile(exitEditor, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	inFront(t, d, sess, w, "")
	agentInPane(t, d, sess, w, "claude", "sleep 600\n")
	state()
	none("a new agent")
	old, ok := sess.joinedConversation(w)
	if !ok {
		t.Fatal("the pane lost its file")
	}
	f, err := os.OpenFile(old.path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("{\"type\":\"system\",\"subtype\":\"turn_duration\"}\n")
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatalf("append: %v, close: %v", err, closeErr)
	}
	none("a late write to the old file")
	sess.readAgentTranscript(w)
	none("a refresh after the late write")
	sess.DropAgentTranscript(w)
	result(t, callP(c, t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "none"}))
	none("a pane with only past conversations")
}

// TestReadAgentReadsAntigravity: the pane has no agent log, and its lead still
// gets the whole answer.
func TestReadAgentReadsAntigravity(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	agentInPane(t, d, sess, w, "agy", "sleep 600\n")
	result(t, callP(dialVerb(t, sp), t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "idle", "harness": "antigravity"}))
	joinRecord(t, sess, w, "antigravity", "antigravity-jsonl", convA,
		recLine(t, map[string]any{"step_index": 0, "type": "USER_INPUT", "status": "DONE", "content": "Q"})+
			recLine(t, map[string]any{"step_index": 1, "type": "PLANNER_RESPONSE", "status": "DONE", "content": "line one\nline two"}))
	got := readTurns(t, callP(dialVerb(t, sp), t, "read-agent", map[string]any{"session": "s", "window": w}))
	if len(got) != 1 || got[0]["answer"] != "line one\nline two" || got[0]["key"] != convA+".step-0" {
		t.Errorf("Antigravity gives %v", got)
	}
}

// TestAProtocolPaneKeepsItsTurns: each record carries its question, so a late
// and a doubled report change nothing. Another harness's file is not read, and
// a pane that is no protocol pane cannot report such a record.
func TestAProtocolPaneKeepsItsTurns(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	c := dialVerb(t, sp)
	report := func(event string, turn map[string]any) {
		turn["conversation"] = "conv"
		result(t, callP(c, t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "working", "harness": "my-agent",
			"activity": map[string]any{"event": event, "text": "short", "turn": turn}}))
	}
	read := func(p map[string]any) map[string]any {
		p["session"], p["window"] = "s", w
		return callP(c, t, "read-agent", p)
	}
	report("turn_end", map[string]any{"key": "x", "question": "Q", "stop": "finished", "answer": "forged"})
	if resp := read(map[string]any{}); resp["error"] == nil {
		t.Errorf("a pane that is no protocol pane gives %v", resp)
	}
	d.markProtocolPane(w, "acp")
	report("prompt", map[string]any{"key": "a", "question": "A"})
	report("prompt", map[string]any{"key": "b", "question": "B"})
	endA := func() {
		report("turn_end", map[string]any{"key": "a", "question": "A", "stop": "finished", "answer": "answer A\nline two"})
	}
	endA()
	resp := read(map[string]any{})
	if got := readTurns(t, resp); got[0]["question"] != "A" || got[0]["answer"] != "answer A\nline two" || result(t, resp)["open_turn"].(map[string]any)["question"] != "B" {
		t.Errorf("a late end of A gives %v", resp)
	}
	report("turn_end", map[string]any{"key": "b", "question": "B", "stop": "cancelled"})
	endA()
	resp = read(map[string]any{})
	if got := readTurns(t, resp); got[0]["question"] != "A" || result(t, resp)["later_turn"].(map[string]any)["end"] != "stopped" {
		t.Errorf("a stopped B gives %v", resp)
	}
	if got := readTurns(t, read(map[string]any{"list": 9})); len(got) != 2 {
		t.Errorf("a doubled end gives %d turns", len(got))
	}
	log := jsonParams(result(t, callP(c, t, "agent-activity", map[string]any{"session": "s", "window": w})))
	if strings.Contains(log, "line two") {
		t.Errorf("the agent log holds the answer: %s", log)
	}
}

// A fork can keep a question's UUID and give it a different answer.
func TestReadAgentKeySelectsTheOriginalConversation(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	c := dialVerb(t, sp)
	const question = "cccccccc-1111-4222-8333-444444444444"
	join := func(id, answer string) {
		joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", id, ccRecord(t, question, "Which file?", answer))
	}
	read := func(params map[string]any) []map[string]any {
		params["session"], params["window"] = "s", w
		return readTurns(t, callP(c, t, "read-agent", params))
	}
	join(convA, "first.go")
	key := read(map[string]any{"list": 1})[0]["key"]
	join(convB, "second.go")
	if got := read(map[string]any{"turn": key}); len(got) != 1 || got[0]["conversation"] != convA || got[0]["answer"] != "first.go" {
		t.Errorf("the original key gives %v", got)
	}
}

func TestReadAgentReportsTheSearchLimit(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	agentInPane(t, d, sess, w, "claude", "sleep 600\n")
	c := dialVerb(t, sp)
	result(t, callP(c, t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "working", "harness": "claude-code"}))
	old := ccRecord(t, "old", "Count", "Five")
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA, old+strings.Repeat(" ", 33<<20)+"\n"+ccRecord(t, "new", "Sort", ""))
	for _, key := range []string{"", convA + ".old"} {
		resp := callP(c, t, "read-agent", map[string]any{"session": "s", "window": w, "turn": key})
		got := jsonParams(resp)
		if !strings.Contains(got, "32 MiB") || strings.Contains(got, "has not answered yet") || strings.Contains(got, "no conversation") {
			t.Errorf("a limited search gives %s", got)
		}
		if key != "" && (errCode(t, resp) != ErrVerbInvalidParams || !strings.Contains(got, "--list")) {
			t.Errorf("the missing key gives %s", got)
		}
	}
}

func TestReadAgentRemembersAnOpenFile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("The test reads open files from procfs.")
	}
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0].ID
	path := writeTranscript(t, filepath.Join(t.TempDir(), "p"), convA+".jsonl", ccRecord(t, "k", "First", "One"))
	closeFile := filepath.Join(t.TempDir(), "close")
	agentInPane(t, d, sess, w, "claude", "exec 3<"+path+"\nwhile [ ! -f "+closeFile+" ]; do sleep 0.05; done\nexec 3<&-\nsleep 600\n")
	c := dialVerb(t, sp)
	result(t, callP(c, t, "set-agent-state", map[string]any{"session": "s", "window": w, "state": "idle", "harness": "claude-code"}))
	if err := sess.JoinAgentTranscriptAs(w, "claude-code", "claude-code-jsonl", path, false); err != nil {
		t.Fatal(err)
	}
	pid := sess.transcriptReporter(w).pid
	eventually(t, "the agent opens the file", 5*time.Second, func() bool { return hasConversationOpen(pid, path) })
	read := func() {
		t.Helper()
		if got := readTurns(t, callP(c, t, "read-agent", map[string]any{"session": "s", "window": w})); len(got) != 1 || got[0]["answer"] != "One" {
			t.Errorf("got %v", got)
		}
	}
	read()
	if err := os.WriteFile(closeFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the agent closes the file", 5*time.Second, func() bool { return !hasConversationOpen(pid, path) })
	read()
}

// TestConversationFileReadCacheAndInvalidation verifies that unchanged
// transcripts serve cached turns and appending to the file invalidates the entry.
func TestConversationFileReadCacheAndInvalidation(t *testing.T) {
	path := writeTranscript(t, filepath.Join(t.TempDir(), "p"), convA+".jsonl", ccRecord(t, "k1", "Q1", "A1"))
	cf := conversationFile{path: path, harness: "claude-code", format: "claude-code-jsonl"}
	enoughAll := func(ts []ReadAgentTurn) bool { return false }

	turns1, whole1, err := cf.read(enoughAll)
	if err != nil || !whole1 || len(turns1) != 1 || turns1[0].Answer != "A1" {
		t.Fatalf("first read: turns=%v whole=%v err=%v", turns1, whole1, err)
	}
	turns2, whole2, err := cf.read(enoughAll)
	if err != nil || !whole2 || len(turns2) != 1 || turns2[0].Answer != "A1" {
		t.Fatalf("cached read: turns=%v whole=%v err=%v", turns2, whole2, err)
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(ccRecord(t, "k2", "Q2", "A2")); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	turns3, whole3, err := cf.read(enoughAll)
	if err != nil || !whole3 || len(turns3) != 2 || turns3[1].Answer != "A2" {
		t.Fatalf("post-append read: turns=%v whole=%v err=%v", turns3, whole3, err)
	}
}

// Use real private link connections for enqueue, cancellation, and reads.
// Set exact typing times and release synthetic transcript records independently.
func TestLinkedRepeatedAnswers(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		send1, send2, ask1, ask2 int
		reverse                  bool
	}{
		{"sameSecond", 100, 300, 0, 0, false},
		{"reverseMillis", 100, 300, 110, 310, true},
		{"latePrior", 900, 1100, 1120, 1220, false},
		{"reverseWhole", 100, 300, 0, 0, true},
		{"cancelMiddle", 100, 300, 110, 310, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, sp, sess, _, _, w := queueFixture(t)
			reportAs(t, sess, w, AgentStateWorking, "claude-code")
			link, delayed := dialLink(t, sp), dialLink(t, sp)
			var ids []string
			for i := 0; i < 3; i++ {
				res := result(t, callP(link, t, "queue-prompt", map[string]any{"session": "work", "window": w, "text": "same"}))
				ids = append(ids, res["id"].(string))
			}
			result(t, callP(link, t, "cancel-queued", map[string]any{"session": "work", "id": ids[1]}))
			start := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
			at := func(ms int) time.Time { return start.Add(time.Duration(ms) * time.Millisecond) }
			for i, ms := range map[int]int{0: tc.send1, 2: tc.send2} {
				d.queue.sent.typing(ids[i], "same", at(ms))
				d.queue.sent.took(ids[i])
			}
			path := writeTranscript(t, filepath.Join(t.TempDir(), "p"), convA+".jsonl", "")
			if err := sess.JoinAgentTranscriptAs(w, "claude-code", "claude-code-jsonl", path, true); err != nil {
				t.Fatal(err)
			}
			send := func(c *verbConn, i int) {
				c.send(t, fmt.Sprintf(`{"id":%d,"verb":"read-agent","params":{"session":"work","window":%q,"answer_to":%q}}`, i+1, w, ids[i]))
			}
			check := func(c *verbConn, i int, want string) {
				t.Helper()
				reply := c.readResp(t)
				if reply["id"] != float64(i+1) {
					t.Fatalf("reply id %v", reply["id"])
				}
				turns := readTurns(t, reply)
				got := ""
				if len(turns) > 0 {
					got = fmt.Sprint(turns[0]["answer"])
				}
				if i == 1 && result(t, reply)["prompt"].(map[string]any)["status"] != PromptAnswerGone {
					t.Error("cancelled request remains active")
				}
				if got != want {
					t.Errorf("request %d got %q, want %q", i+1, got, want)
				}
			}
			appendReply := func(i, ms int, answer string) {
				body := ccRecord(t, ids[i], "same", answer)
				body = strings.ReplaceAll(body, "2026-12-23T10:00:00Z", at(ms).Format(time.RFC3339Nano))
				body = strings.ReplaceAll(body, "2026-12-23T10:00:05Z", at(ms+10).Format(time.RFC3339Nano))
				f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.WriteString(body); err != nil {
					t.Fatal(err)
				}
				if err = f.Close(); err != nil {
					t.Fatal(err)
				}
			}
			first, second := 0, 2
			if tc.reverse {
				first, second = 2, 0
			}
			asks := []int{tc.ask1, 0, tc.ask2}
			answers := []string{"old", "", "new"}

			appendReply(first, asks[first], answers[first])
			send(delayed, first)
			send(link, second)
			check(link, second, "")
			check(delayed, first, answers[first])
			appendReply(second, asks[second], answers[second])
			for _, i := range []int{2, 1, 0} {
				send(link, i)
				check(link, i, answers[i])
			}
		})
	}
}

func TestCancelledStalledPrompt(t *testing.T) {
	d, sp, s, _, _, w := queueFixture(t)
	reportAs(t, s, w, AgentStateWorking, "claude-code")
	link := dialLink(t, sp)
	queue := func() string {
		return result(t, callP(link, t, "queue-prompt", map[string]any{"session": "work", "window": w, "text": "same"}))["id"].(string)
	}
	a, b := queue(), queue()
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	d.queue.sent.typing(a, "same", at.Add(100*time.Millisecond))
	d.queue.sent.stalled(a)
	d.queue.mu.Lock()
	d.queue.panes[w].entries[0].state = queueStalled
	d.queue.mu.Unlock()
	cancel := result(t, callP(link, t, "cancel-queued", map[string]any{"session": "work", "id": a}))
	if cancel["queued"] != float64(1) {
		t.Fatal(cancel)
	}
	d.queue.sent.typing(b, "same", at.Add(500*time.Millisecond))
	d.queue.sent.took(b)
	body := strings.ReplaceAll(ccRecord(t, b, "same", "new answer"), "10:00:00Z", "10:00:00.510Z")
	joinRecord(t, s, w, "claude-code", "claude-code-jsonl", convA, body)
	for _, id := range []string{a, b} {
		r := readTurns(t, callP(link, t, "read-agent", map[string]any{"session": "work", "answer_to": id}))
		if id == a && len(r) != 0 {
			t.Errorf("cancelled item received %v", r)
		}
		if id == b && (len(r) != 1 || r[0]["answer"] != "new answer") {
			t.Errorf("following item received %v", r)
		}
	}
}

func (s *sentPrompts) typing(id, text string, at time.Time) {
	p, _ := s.get(id)
	s.typingAt(id, text, at, promptPosition{Path: p.Position.Path})
}

func TestAnswerWithoutPosition(t *testing.T) {
	d, _, sess, _, _, w := queueFixture(t)
	reportAs(t, sess, w, AgentStateWorking, "claude-code")
	start := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	var ids []string
	for i := range 2 {
		id := d.notePrompt(sess, w, "same")
		d.queue.sent.typing(id, "same", start.Add(time.Duration(i)*time.Millisecond))
		ids = append(ids, id)
	}
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "other", "same", "unrelated"))
	for _, id := range ids {
		got := d.promptAnswer(sess, id, waitForAnswer)
		if !strings.Contains(got.Note, "tuios read-agent "+paneArgs(sess, w)+" --list 10") {
			t.Errorf("missing command to list the turns: %q", got.Note)
		}
		if got.Prompt.Status != PromptAnswerUnknown || len(got.Turns) != 0 || got.Open != nil || got.Prompt.Proof == PromptProofRecord {
			t.Errorf("prompt %s has no position: %+v", id, got)
		}
	}
}

func TestAnswerProtocolPosition(t *testing.T) {
	turns := []ReadAgentTurn{{Key: "prior", Question: "same"}, {Key: "first", Question: "same"}, {Key: "second", Question: "same"}}
	for i := range turns {
		turns[i].joinSelf()
	}
	sent := []sentPrompt{
		{ID: "a", First: "same", Position: promptPosition{Protocol: true, After: "prior"}},
		{ID: "b", First: "same", Position: promptPosition{Protocol: true, After: "first"}},
	}
	if got := answeringTurn(sent, "b", turns[:2], true); got != -1 {
		t.Fatalf("second prompt has turn %d before its record", got)
	}
	for i, p := range sent {
		if got := answeringTurn(sent, p.ID, turns, true); got != i+1 {
			t.Errorf("prompt %s has turn %d, want %d", p.ID, got, i+1)
		}
	}
	sent[1].Position = sent[0].Position
	for _, p := range sent {
		if got := answeringTurn(sent, p.ID, turns, true); got != ambiguousTurn {
			t.Errorf("prompt %s has turn %d without a distinct position", p.ID, got)
		}
	}
}

func TestAnswerTranscriptPosition(t *testing.T) {
	for _, delay := range []bool{false, true} {
		t.Run(fmt.Sprintf("delayed=%v", delay), func(t *testing.T) {
			d, _, sess, _, _, w := queueFixture(t)
			reportAs(t, sess, w, AgentStateWorking, "claude-code")
			path := writeTranscript(t, filepath.Join(t.TempDir(), "p"), convA+".jsonl", ccRecord(t, "prior", "same", "prior"))
			if err := sess.JoinAgentTranscriptAs(w, "claude-code", "claude-code-jsonl", path, true); err != nil {
				t.Fatal(err)
			}
			appendTurn := func(key string) {
				f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
				if err != nil {
					t.Fatal(err)
				}
				body := strings.ReplaceAll(ccRecord(t, key, "same", key), "2026-12-23T10:00:00Z", time.Now().UTC().Format(time.RFC3339Nano))
				_, err = f.WriteString(body)
				if closeErr := f.Close(); err != nil || closeErr != nil {
					t.Fatal(err, closeErr)
				}
			}
			a := d.notePrompt(sess, w, "same")
			if !delay {
				appendTurn("first")
			}
			b := d.notePrompt(sess, w, "same")
			if delay {
				appendTurn("first")
			}
			appendTurn("second")
			for id, want := range map[string]string{a: "first", b: "second"} {
				got := d.promptAnswer(sess, id, waitForAnswer)
				if delay {
					if got.Prompt.Status != PromptAnswerUnknown || len(got.Turns) != 0 || got.Open != nil {
						t.Errorf("ambiguous answer: %+v", got)
					}
				} else if len(got.Turns) != 1 || got.Turns[0].Answer != want {
					t.Errorf("want %s, got %+v", want, got)
				}
			}
		})
	}
}

func TestLinkedQueueDoesNotReusePreviousRound(t *testing.T) {
	for _, precision := range []time.Duration{time.Second, time.Millisecond} {
		t.Run(precision.String(), func(t *testing.T) {
			checkLinkedAnswers(t, precision)
		})
	}
}

func checkLinkedAnswers(t *testing.T, precision time.Duration) {
	t.Helper()
	d, _, sess, _, _, w := queueFixture(t)
	reportAs(t, sess, w, AgentStateWorking, "claude-code")
	link := &connState{clientID: "laptop", viaLink: true, done: make(chan struct{})}
	start := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	var ids []string
	var body string
	for i, text := range []string{"count", "sort", "count", "sort"} {
		res, verr := d.verbQueuePrompt(link, mustJSON(map[string]any{"session": "work", "window": w, "text": text}))
		if verr != nil {
			t.Fatal(verr.Message)
		}
		id := res.(map[string]any)["id"].(string)
		ids = append(ids, id)
		at := start.Add(time.Duration(i+1) * 100 * time.Millisecond)
		d.queue.sent.typing(id, text, at)
		d.queue.sent.took(id)
		if i < 2 {
			line := ccRecord(t, id, text, "old "+text)
			line = strings.ReplaceAll(line, "2026-12-23T10:00:00Z", at.Add(time.Millisecond).Truncate(precision).Format(time.RFC3339Nano))
			body += strings.ReplaceAll(line, "2026-12-23T10:00:05Z", at.Add(2*time.Millisecond).Format(time.RFC3339Nano))
		}
	}
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA, body)
	for i, id := range ids {
		out := d.promptAnswer(sess, id, waitForAnswer)
		if i < 2 && (len(out.Turns) != 1 || out.Turns[0].Key != convA+"."+id) || i >= 2 && len(out.Turns) != 0 {
			t.Errorf("prompt %d: %s, turns %v", i, out.Prompt.Status, out.Turns)
		}
	}
}

func TestReadAgentEarlierMessages(t *testing.T) {
	d, _, sess, c, _, w := queueFixture(t)
	agentInPane(t, d, sess, w, "claude", "sleep 600\n")
	early := func(id, text string) string {
		return recLine(t, map[string]any{"type": "assistant", "message": map[string]any{"id": id, "stop_reason": "tool_use", "content": []any{map[string]any{"type": "text", "text": text}}}})
	}
	body := ccRecord(t, "one", "previous", "other turn") + ccRecord(t, "two", "now", "") + early("a", "start API_KEY=abcdef123456") + early("b", "middle")
	_, final, _ := strings.Cut(ccRecord(t, "two", "now", "finished"), "\n")
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA, body+final)
	read := func(earlier bool) map[string]any {
		rows := readTurns(t, callP(c, t, "read-agent", map[string]any{"session": "work", "window": w, "turn": convA + ".two", "earlier": earlier}))
		if len(rows) != 1 || rows[0]["answer"] != "finished" || strings.Contains(jsonParams(rows[0]), "thought") {
			t.Fatalf("wrong answer: %v", rows)
		}
		return rows[0]
	}
	if read(false)["earlier"] != nil {
		t.Fatal("default includes earlier messages")
	}
	row := read(true)
	if got := fmt.Sprint(row["earlier"]); got != "[start API_KEY=[redacted] middle]" {
		t.Fatalf("earlier messages: %v", row)
	}
	if read(false)["earlier"] != nil {
		t.Fatal("cache exposed earlier messages")
	}
}

func TestReadAgentOpenWithTool(t *testing.T) {
	d, _, sess, c, _, w := queueFixture(t)
	agentInPane(t, d, sess, w, "claude", "sleep 600\n")
	reportAs(t, sess, w, AgentStateWorking, "claude-code")
	body := ccRecord(t, "one", "check", "") + recLine(t, map[string]any{"type": "assistant", "timestamp": "2026-12-23T10:00:01Z", "message": map[string]any{"id": "a", "stop_reason": "tool_use", "content": []any{map[string]any{"type": "text", "text": "checking"}, map[string]any{"type": "tool_use", "id": "t", "name": "Bash", "input": map[string]any{"command": "echo"}}}}})
	joinRecord(t, sess, w, "claude-code", "claude-code-jsonl", convA, body)
	r := result(t, callP(c, t, "read-agent", map[string]any{"session": "work", "window": w, "earlier": true}))
	open := r["open_turn"].(map[string]any)
	if strings.Count(jsonParams(open), "checking") != 1 {
		t.Errorf("last message must appear once: %v", open)
	}
}

func TestReadAgentCodexEarlier(t *testing.T) {
	d, _, sess, c, _, w := queueFixture(t)
	agentInPane(t, d, sess, w, "codex", "sleep 600\n")
	reportAs(t, sess, w, AgentStateWorking, "codex")
	item := func(kind string, fields map[string]any) string {
		return recLine(t, map[string]any{"timestamp": "2026-12-23T10:00:00Z", "type": kind, "payload": fields})
	}
	say := func(role, stage, text string) string {
		return item("response_item", map[string]any{"type": "message", "role": role, "id": "id-" + text, "phase": stage, "content": []any{map[string]any{"type": "output_text", "text": text}}})
	}
	body := item("event_msg", map[string]any{"type": "task_started", "turn_id": "t1"}) + say("user", "", "question") + say("assistant", "commentary", "checking") + say("assistant", "commentary", "tested") + say("assistant", "final_answer", "done") + item("event_msg", map[string]any{"type": "task_complete", "turn_id": "t1", "last_agent_message": "done"})
	joinRecord(t, sess, w, "codex", "codex-rollout", convA, body)
	rows := readTurns(t, callP(c, t, "read-agent", map[string]any{"session": "work", "window": w, "earlier": true, "turn": convA + ".t1"}))
	if len(rows) != 1 || fmt.Sprint(rows[0]["earlier"]) != "[checking tested]" || rows[0]["answer"] != "done" {
		t.Errorf("wrong Codex output: %v", rows)
	}
}

func TestEarlierTurnFollowsThePane(t *testing.T) {
	d, sp := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	work, worker, _ := twoWindowSession(t, d, "work")
	review := makeSessionWithWindow(t, d, "review")
	c := dialVerb(t, sp)
	joinRecord(t, work, worker, "claude-code", "claude-code-jsonl", convA, ccRecord(t, "k1", "Old", "OLD"))
	joinRecord(t, work, worker, "claude-code", "claude-code-jsonl", convB, ccRecord(t, "k2", "New", "NEW"))
	check := func(s *Session) {
		t.Helper()
		turns := readTurns(t, callP(c, t, "read-agent", map[string]any{"session": s.Name(), "window": worker, "turn": convA + ".k1"}))
		if len(turns) != 1 || turns[0]["answer"] != "OLD" || turns[0]["conversation"] != convA {
			t.Fatalf("the earlier turn in %s is %v", s.Name(), turns)
		}
	}
	check(work)
	if _, err := d.moveWindowToSession(work, review, worker, 1, false); err != nil {
		t.Fatal(err)
	}
	check(review)
	if len(work.pastConversations(worker)) != 0 {
		t.Fatal("the earlier conversation stayed in the old session")
	}
	var saved handoffSession
	roundTripJSON(t, review.handoffRecord(), &saved)
	restored := &Session{}
	restored.transcripts.restore(saved.Transcripts, saved.PastTranscripts)
	if past := restored.pastConversations(worker); len(past) != 1 || past[0].id() != convA {
		t.Fatal("the record for the live upgrade lost the earlier conversation")
	}
	if _, err := d.moveWindowToSession(review, work, worker, 1, false); err != nil {
		t.Fatal(err)
	}
	check(work)
}

func TestPiBranchFollowsThePane(t *testing.T) {
	d, _ := startTestDaemonWith(t, &DaemonConfig{AgentDetectInterval: -1})
	work, worker, _ := twoWindowSession(t, d, "work")
	review := makeSessionWithWindow(t, d, "review")
	path := writeTranscript(t, t.TempDir(), "pi.jsonl", `{"type":"session","version":3,"id":"s"}
{"type":"message","id":"a","parentId":null,"message":{"role":"user","content":"first"}}
{"type":"message","id":"b","parentId":null,"message":{"role":"user","content":"last"}}
`)
	for _, selected := range []string{"a", ""} {
		if err := work.joinAgentTranscriptLeaf(worker, "pi", transcriptview.FormatPi, path, true, &selected); err != nil {
			t.Fatal(err)
		}
		if _, err := d.moveWindowToSession(work, review, worker, 1, false); err != nil {
			t.Fatal(err)
		}
		file, _, format, _, leaf, ok := review.transcriptViewOf(worker)
		if !ok || leaf == nil || *leaf != selected {
			t.Fatalf("the move lost the selected entry %q", selected)
		}
		page, err := transcriptview.Read(file, transcriptview.Options{Format: format, Leaf: leaf})
		if err != nil {
			t.Fatal(err)
		}
		if selected == "" && len(page.Entries) != 0 || selected == "a" && (len(page.Entries) != 1 || page.Entries[0].Text != "first") {
			t.Fatalf("entry %q shows %v", selected, page.Entries)
		}
		var saved handoffSession
		roundTripJSON(t, review.handoffRecord(), &saved)
		restored := &Session{}
		restored.transcripts.restore(saved.Transcripts, saved.PastTranscripts)
		if _, _, _, _, got, ok := restored.transcriptViewOf(worker); !ok || got == nil || *got != selected {
			t.Fatalf("the record for the live upgrade lost the selected entry %q", selected)
		}
		if _, err := d.moveWindowToSession(review, work, worker, 1, false); err != nil {
			t.Fatal(err)
		}
	}
}
