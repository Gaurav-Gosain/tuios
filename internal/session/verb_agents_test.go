package session

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func twoWindowSession(t *testing.T, d *Daemon, name string) (*Session, string, string) {
	t.Helper()
	sess := makeSessionWithWindow(t, d, name)
	if _, err := sess.AddDaemonWindow("Second", nil); err != nil {
		t.Fatalf("AddDaemonWindow: %v", err)
	}
	st := sess.GetState()
	if len(st.Windows) < 2 {
		t.Fatalf("wanted two windows, got %d", len(st.Windows))
	}
	return sess, st.Windows[0].ID, st.Windows[1].ID
}

// TestReadingWithoutAnInboxMarksNothing pins the rule that keeps one agent from
// emptying another's mailbox as a side effect of looking around.
func TestReadingWithoutAnInboxMarksNothing(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, b := twoWindowSession(t, d, "peek")
	c := dialVerb(t, sp)

	c.call(t, `{"id":1,"verb":"send-agent-message","params":{"session":"peek","to":"`+b+`","from":"`+a+`","text":"for b only"}}`)
	result(t, c.call(t, `{"id":2,"verb":"read-agent-messages","params":{"session":"peek"}}`))

	unread := result(t, c.call(t, `{"id":3,"verb":"read-agent-messages","params":{"session":"peek","to":"`+b+`","unread":true}}`))
	if n, _ := unread["messages"].([]any); len(n) != 1 {
		t.Errorf("a session-wide read consumed the recipient's mail: %v", unread)
	}
}

// TestSelfAddressedMessageIsRefused is the shortest loop there is.
func TestSelfAddressedMessageIsRefused(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, _ := twoWindowSession(t, d, "self")
	c := dialVerb(t, sp)

	resp := c.call(t, `{"id":1,"verb":"send-agent-message","params":{"session":"self","to":"`+a+`","from":"`+a+`","text":"note to self"}}`)
	if code := errCode(t, resp); code != ErrVerbLoopRefused {
		t.Errorf("code = %q, want %q", code, ErrVerbLoopRefused)
	}
}

// TestMessageToAClosedWindowReadsUndeliverable pins the honest answer about a
// window's inbox dying with the window: the message stays in the log and says
// it was never delivered, rather than being re-homed onto whatever pane takes
// the old one's name.
func TestMessageToAClosedWindowReadsUndeliverable(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "gone")
	c := dialVerb(t, sp)

	c.call(t, `{"id":1,"verb":"send-agent-message","params":{"session":"gone","to":"`+b+`","from":"`+a+`","text":"are you there"}}`)
	if _, err := sess.CloseDaemonWindow(b, "a test"); err != nil {
		t.Fatalf("CloseDaemonWindow: %v", err)
	}

	read := result(t, c.call(t, `{"id":2,"verb":"read-agent-messages","params":{"session":"gone"}}`))
	msgs, _ := read["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("got %d messages, want 1", len(msgs))
	}
	if m := msgs[0].(map[string]any); m["undeliverable"] != true {
		t.Errorf("a message to a closed window did not read undeliverable: %v", m)
	}
}

// TestRateCapRefusesAFlood covers the bound that stops two agents answering each
// other from running forever.
func TestRateCapRefusesAFlood(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, b := twoWindowSession(t, d, "flood")
	c := dialVerb(t, sp)

	call := `{"id":1,"verb":"send-agent-message","params":{"session":"flood","to":"` + b + `","from":"` + a + `","text":"x"}}`
	for i := range agentSendBurst {
		if resp := c.call(t, call); resp["error"] != nil {
			t.Fatalf("send %d was refused inside the burst: %v", i, resp["error"])
		}
	}
	if code := errCode(t, c.call(t, call)); code != ErrVerbRateLimited {
		t.Errorf("code = %q, want %q", code, ErrVerbRateLimited)
	}
}

// TestRingEvictsAndSaysSo pins the other bound: a full ring drops its oldest and
// reports the count, rather than growing or losing messages quietly.
func TestRingEvictsAndSaysSo(t *testing.T) {
	bus := busWith("s")
	for range agentMailboxMaxMessages + 5 {
		mustMail(t, bus, "s", AgentMessage{Kind: agentMsgNotice, Text: "x"})
	}
	res := bus.read("s", readQuery{limit: 1000})
	if res.Total != agentMailboxMaxMessages {
		t.Errorf("ring holds %d, want the cap of %d", res.Total, agentMailboxMaxMessages)
	}
	if res.Evicted != 5 {
		t.Errorf("evicted = %d, want 5", res.Evicted)
	}
}

// TestRingIsBoundedByBytesToo covers the second cap, which is the one that
// matters when every message is at the size limit.
func TestRingIsBoundedByBytesToo(t *testing.T) {
	bus := busWith("s")
	big := strings.Repeat("x", agentMsgMaxText)
	for range 200 {
		mustMail(t, bus, "s", AgentMessage{Kind: agentMsgNotice, Text: big})
	}
	bus.mu.Lock()
	held := bus.box("s").bytes
	bus.mu.Unlock()
	if held > agentMailboxMaxBytes {
		t.Errorf("ring holds %d bytes, over the %d cap", held, agentMailboxMaxBytes)
	}
}

func TestOversizedMessageIsRefused(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, b := twoWindowSession(t, d, "big")
	c := dialVerb(t, sp)

	params, err := json.Marshal(map[string]any{
		"session": "big", "to": b, "from": a,
		"text": strings.Repeat("x", agentMsgMaxText+1),
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	resp := c.call(t, `{"id":1,"verb":"send-agent-message","params":`+string(params)+`}`)
	if code := errCode(t, resp); code != ErrVerbInvalidParams {
		t.Errorf("code = %q, want %q", code, ErrVerbInvalidParams)
	}
}

func TestAttachmentMustBeAnExistingAbsolutePath(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, b := twoWindowSession(t, d, "badattach")
	c := dialVerb(t, sp)

	for _, path := range []string{"relative/path.png", "/nonexistent/nope.png"} {
		resp := c.call(t, `{"id":1,"verb":"send-agent-message","params":{"session":"badattach","to":"`+b+`","from":"`+a+`","text":"look","attachments":["`+path+`"]}}`)
		if code := errCode(t, resp); code != ErrVerbInvalidParams {
			t.Errorf("%s: code = %q, want %q", path, code, ErrVerbInvalidParams)
		}
	}
}

// TestWaitForAgentMessageMatchesMailAlreadyWaiting covers the race a poll loop
// would have had to work around.
func TestWaitForAgentMessageMatchesMailAlreadyWaiting(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, b := twoWindowSession(t, d, "waitmail")
	c := dialVerb(t, sp)

	c.call(t, `{"id":1,"verb":"send-agent-message","params":{"session":"waitmail","to":"`+b+`","from":"`+a+`","subject":"early","text":"sent before the wait"}}`)
	res := result(t, c.call(t, `{"id":2,"verb":"wait-for","params":{"condition":"agent-message","session":"waitmail","window":"`+b+`","timeout":2000}}`))
	if res["matched"] != true || res["subject"] != "early" {
		t.Errorf("wait did not match a message already in the inbox: %v", res)
	}
}

// TestAskCycleIsRefusedBeforeItSpins is the loop guard for the synchronous path.
// The graph is checked before the edge is added, so B asking A back while A is
// still blocked on B fails instead of deadlocking both.
func TestAskCycleIsRefusedBeforeItSpins(t *testing.T) {
	bus := busWith("s")
	if !bus.openAsk("a", "b") {
		t.Fatal("the first edge was refused")
	}
	if bus.openAsk("b", "a") {
		t.Error("an edge closing a cycle was allowed")
	}
	if !bus.openAsk("b", "c") {
		t.Fatal("b -> c was refused")
	}
	if bus.openAsk("c", "a") {
		t.Error("a three-hop cycle was allowed")
	}
	bus.closeAsk("a", "b")
	if !bus.openAsk("b", "a") {
		t.Error("the edge stayed blocked after the ask it belonged to finished")
	}
}

// TestAskRefusesABlockedAgent covers the permission menu. An agent on
// needs_input is waiting on a prompt, and text typed there is read as the
// answer, so ask-agent refuses it with agent_blocked and writes nothing. force
// does not change that; only allow_blocked does.
func TestAskRefusesABlockedAgent(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "blocked")
	c := dialVerb(t, sp)

	if _, _, err := sess.ApplyAgentReport(b, AgentReport{
		State: AgentStateNeedsInput, Message: "Do you want to run rm -rf build?", Kind: "approval",
	}); err != nil {
		t.Fatalf("ApplyAgentReport: %v", err)
	}
	pty, err := d.resolvePTYForTarget(sess, b)
	if err != nil {
		t.Fatalf("resolvePTYForTarget: %v", err)
	}
	waitForQuiet(t, pty, 300*time.Millisecond, 5*time.Second)
	before := pty.CaptureContent(true, false)

	for _, params := range []string{
		`"text":"echo tuios_blocked_marker"`,
		`"text":"echo tuios_blocked_marker","force":true`,
	} {
		resp := c.call(t, `{"id":1,"verb":"ask-agent","params":{"session":"blocked","window":"`+b+`","from":"`+a+`",`+params+`,"ready_timeout":250}}`)
		if code := errCode(t, resp); code != ErrVerbAgentBlocked {
			t.Fatalf("with %s: code = %q, want %q", params, code, ErrVerbAgentBlocked)
		}
		e := resp["error"].(map[string]any)
		if !strings.Contains(e["message"].(string), "an approval") {
			t.Errorf("refusal did not say what the agent waits on: %v", e["message"])
		}
		hint, _ := e["hint"].(map[string]any)
		if hint == nil || hint["verb"] != "peek-prompt" {
			t.Errorf("refusal did not point at peek-prompt: %v", e["hint"])
		}
	}

	time.Sleep(300 * time.Millisecond)
	if after := pty.CaptureContent(true, false); after != before || strings.Contains(after, "tuios_blocked_marker") {
		t.Errorf("a refused ask wrote to the pane:\nbefore %q\nafter  %q", before, after)
	}

	res := result(t, c.call(t, `{"id":2,"verb":"ask-agent","params":{"session":"blocked","window":"`+b+`","from":"`+a+`","text":"echo tuios_blocked_marker","allow_blocked":true,"settle":700,"timeout":15000}}`))
	if res["waited_for"] != "needs_input" {
		t.Errorf("waited_for = %v, want needs_input", res["waited_for"])
	}
	if reply, _ := res["reply"].(string); !strings.Contains(reply, "tuios_blocked_marker") {
		t.Errorf("allow_blocked did not type the question: %q", reply)
	}
}

func waitForQuiet(t *testing.T, pty *PTY, quiet, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if last := pty.LastOutput(); last != 0 && time.Since(time.Unix(0, last)) >= quiet {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the pane did not go quiet within %v", limit)
}

// TestAskStopsWaitingWhenTheAgentBlocks covers an agent that goes from working
// to a prompt while an ask waits on it. Waiting on does not clear a prompt, so
// the wait ends with agent_blocked instead of running out the ready timeout.
func TestAskStopsWaitingWhenTheAgentBlocks(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "blocks")
	c := dialVerb(t, sp)

	if _, _, err := sess.ApplyAgentReport(b, AgentReport{State: AgentStateWorking}); err != nil {
		t.Fatalf("ApplyAgentReport: %v", err)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		_, _, _ = sess.ApplyAgentReport(b, AgentReport{State: AgentStateNeedsInput, Message: "which branch?", Kind: "question"})
	}()

	start := time.Now()
	resp := c.call(t, `{"id":1,"verb":"ask-agent","params":{"session":"blocks","window":"`+b+`","from":"`+a+`","text":"hello","ready_timeout":20000}}`)
	if code := errCode(t, resp); code != ErrVerbAgentBlocked {
		t.Fatalf("code = %q, want %q", code, ErrVerbAgentBlocked)
	}
	if waited := time.Since(start); waited > 10*time.Second {
		t.Errorf("the wait ran on for %v after the agent blocked", waited)
	}
	if msg := errorOf(t, resp)["message"].(string); !strings.Contains(msg, "a question") {
		t.Errorf("refusal did not say the agent waits on a question: %q", msg)
	}
}

// TestAgentKindSurvivesAClientSync covers the merge: a client never sends the
// kind, so a sync that omits it must not wipe it.
func TestAgentKindSurvivesAClientSync(t *testing.T) {
	canonical := &SessionState{Windows: []WindowState{{ID: "w", AgentState: AgentStateNeedsInput, AgentKind: "approval", AgentStateAt: 1}}}
	incoming := &SessionState{Windows: []WindowState{{ID: "w"}}}
	retainDaemonExclusive(incoming, canonical)
	if got := incoming.Windows[0].AgentKind; got != "approval" {
		t.Errorf("AgentKind = %q after a client sync, want approval", got)
	}
}

// TestBlockedByFollowsTheRuleKind covers blocked_by in list-agents and
// get-agent-state: the kind a report carries while the pane is on
// needs_input, and nothing once it has moved on.
func TestBlockedByFollowsTheRuleKind(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, _, b := twoWindowSession(t, d, "kind")
	c := dialVerb(t, sp)

	read := func() (map[string]any, map[string]any) {
		t.Helper()
		row := result(t, c.call(t, `{"id":1,"verb":"list-agents","params":{"session":"kind"}}`))["agents"].([]any)[0].(map[string]any)
		st := result(t, c.call(t, `{"id":2,"verb":"get-agent-state","params":{"session":"kind","window":"`+b+`"}}`))
		return row, st
	}

	if _, _, err := sess.ApplyAgentReport(b, AgentReport{State: AgentStateNeedsInput, Message: "pick one", Kind: "question", Source: AgentSourceScreen}); err != nil {
		t.Fatalf("ApplyAgentReport: %v", err)
	}
	row, st := read()
	for name, got := range map[string]map[string]any{"list-agents": row, "get-agent-state": st} {
		if got["blocked_by"] != "question" || got["ready"] != false {
			t.Errorf("%s: blocked_by = %v ready = %v, want question and false", name, got["blocked_by"], got["ready"])
		}
	}

	if _, _, err := sess.ApplyAgentReport(b, AgentReport{State: AgentStateIdle}); err != nil {
		t.Fatalf("ApplyAgentReport: %v", err)
	}
	row, st = read()
	for name, got := range map[string]map[string]any{"list-agents": row, "get-agent-state": st} {
		if got["blocked_by"] != "" || got["ready"] != true {
			t.Errorf("%s: blocked_by = %v ready = %v after idle, want empty and true", name, got["blocked_by"], got["ready"])
		}
	}
}

// TestAskReachesARestingAgent drives the whole composition against a plain
// shell, which is the pane that reports nothing: the settle timer is the only
// signal, and the reply is what the pane printed after the question.
func TestAskReachesARestingAgent(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, b := twoWindowSession(t, d, "ask")
	c := dialVerb(t, sp)

	res := result(t, c.call(t, `{"id":1,"verb":"ask-agent","params":{"session":"ask","window":"`+b+`","from":"`+a+`","text":"echo tuios_ask_reply","settle":700,"timeout":15000}}`))
	if res["untrusted"] != true {
		t.Error("a reply did not report itself as untrusted")
	}
	if res["settled_by"] != "idle" {
		t.Errorf("settled_by = %v, want idle for a pane that reports no state", res["settled_by"])
	}
	if reply, _ := res["reply"].(string); !strings.Contains(reply, "tuios_ask_reply") {
		t.Errorf("reply did not carry what the pane printed: %q", reply)
	}
}

// TestTailLinesReturnsOnlyWhatCameAfter pins the delta the reply is built from.
func TestTailLinesReturnsOnlyWhatCameAfter(t *testing.T) {
	content := "one\ntwo\nthree\nfour"
	got, truncated := tailLines(content, 2, 10)
	if got != "three\nfour" {
		t.Errorf("tail = %q, want the lines after the baseline", got)
	}
	if truncated {
		t.Error("nothing was cut but truncated was set")
	}
	got, truncated = tailLines(content, 0, 2)
	if got != "three\nfour" || !truncated {
		t.Errorf("capped tail = %q truncated=%v", got, truncated)
	}
	if got, _ = tailLines(content, 99, 10); got != "" {
		t.Errorf("tail past the end = %q, want empty", got)
	}
}

// TestDiffScreenLinesCapturesReplyAboveTUIFooter is a regression test for
// ask-agent screen capture on TUI agents without a transcript reader (such as
// Antigravity CLI), where a short reply inserted above a multi-line bottom
// input box fell above the raw before line count and was cut off.
func TestDiffScreenLinesCapturesReplyAboveTUIFooter(t *testing.T) {
	footer := "────────\n>\n────────\n? for shortcuts"
	before := "old turn\n" + footer
	after := "old turn\n> which model?\n  Gemini 4 Neon\n" + footer

	got, truncated := diffScreenLines(before, after, 200)
	if truncated {
		t.Error("short reply should not be marked truncated")
	}
	want := "> which model?\n  Gemini 4 Neon"
	if got != want {
		t.Errorf("diffScreenLines = %q, want %q", got, want)
	}

	afterChangedFooter := "old turn\n> which model?\n  Gemini 4 Neon\n────────\n>\n────────\n? for shortcuts 12%"
	got, _ = diffScreenLines(before, afterChangedFooter, 200)
	if !strings.Contains(got, "Gemini 4 Neon") {
		t.Errorf("reply lost when footer changed: %q", got)
	}

	beforeNotice := "banner\nnotice 1\nnotice 2\nnotice 3\n" + footer
	afterShorter := "banner\n> hi\n  hello\n" + footer
	got, _ = diffScreenLines(beforeNotice, afterShorter, 200)
	if got != "> hi\n  hello" {
		t.Errorf("shorter after diff = %q, want %q", got, "> hi\n  hello")
	}

	beforeRolled := "L0\nL1\nL2\nL3\nL4\n" + footer
	afterRolled := "L2\nL3\nL4\n> q\n  a\n" + footer
	got, _ = diffScreenLines(beforeRolled, afterRolled, 200)
	if got != "> q\n  a" {
		t.Errorf("rolled scrollback diff = %q, want %q", got, "> q\n  a")
	}

	if got, _ = diffScreenLines(before, before, 200); got != "" {
		t.Errorf("unchanged screen = %q, want empty", got)
	}
}

// TestFirstReadIsMarkedNew covers what ReadAt cannot say on the call that sets
// it. A marking read stamps every message it returns, so without this a reader
// could not tell the message that just arrived from the twenty it had already
// seen, and the per-message flag disagreed with the unread count in the footer.
func TestFirstReadIsMarkedNew(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, a, b := twoWindowSession(t, d, "wasunread")
	c := dialVerb(t, sp)

	c.call(t, `{"id":1,"verb":"send-agent-message","params":{"session":"wasunread","to":"`+b+`","from":"`+a+`","text":"first"}}`)

	read := result(t, c.call(t, `{"id":2,"verb":"read-agent-messages","params":{"session":"wasunread","to":"`+b+`"}}`))
	m := read["messages"].([]any)[0].(map[string]any)
	if m["was_unread"] != true {
		t.Errorf("the first read did not mark the message new: %v", m)
	}
	if m["read_at"] == nil {
		t.Error("the first read did not also stamp read_at")
	}

	read = result(t, c.call(t, `{"id":3,"verb":"read-agent-messages","params":{"session":"wasunread","to":"`+b+`"}}`))
	m = read["messages"].([]any)[0].(map[string]any)
	if m["was_unread"] == true {
		t.Errorf("a second read still called the message new: %v", m)
	}
}

// TestUnclaimedPaneReportsNoSource pins the absence. An unset claim reads back
// as "report" because that is the default a caller naming no source gets, so
// listing it verbatim said a pane sitting at a shell prompt had reported itself.
func TestUnclaimedPaneReportsNoSource(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "nosource")
	c := dialVerb(t, sp)

	if _, _, err := sess.ApplyAgentReport(b, AgentReport{State: AgentStateIdle}); err != nil {
		t.Fatalf("ApplyAgentReport: %v", err)
	}

	res := result(t, c.call(t, `{"id":1,"verb":"list-agents","params":{"session":"nosource","all":true}}`))
	for _, raw := range res["agents"].([]any) {
		row := raw.(map[string]any)
		switch row["window_id"] {
		case a:
			if row["source"] != "" {
				t.Errorf("a pane nothing claimed reported source %v", row["source"])
			}
		case b:
			if row["source"] != "report" {
				t.Errorf("a reporting pane lost its source: %v", row["source"])
			}
		}
	}
}

// TestAskingThePersonIsRefusedWithNoKeyboard: human is an inbox with no pane,
// so ask-agent -w human has nothing to type into. It is refused with
// no_keyboard, the hint names the way that works (mail to human, then a wait
// on the asker's own inbox), and nothing reaches the ring.
func TestAskingThePersonIsRefusedWithNoKeyboard(t *testing.T) {
	d, sp := startTestDaemon(t)
	twoWindowSession(t, d, "askhuman")
	c := dialVerb(t, sp)

	resp := c.call(t, `{"id":1,"verb":"ask-agent","params":{"session":"askhuman","window":"human","text":"which retry policy?"}}`)
	if code := errCode(t, resp); code != ErrVerbNoKeyboard {
		t.Fatalf("code = %q, want %q", code, ErrVerbNoKeyboard)
	}
	e := resp["error"].(map[string]any)
	if msg, _ := e["message"].(string); !strings.Contains(msg, "human has no pane") {
		t.Errorf("message = %q, want it to say human has no pane", msg)
	}
	hint, _ := e["hint"].(map[string]any)
	if hint == nil || hint["param"] != "window" {
		t.Fatalf("the refusal did not name window: %v", e)
	}
	if cmd, _ := hint["command"].(string); !strings.Contains(cmd, "send-agent-message -w human") {
		t.Errorf("hint command = %q, want send-agent-message -w human", cmd)
	}
	if detail, _ := hint["detail"].(string); !strings.Contains(detail, "wait-for agent-message on your own inbox") {
		t.Errorf("hint detail = %q, want the wait on the asker's own inbox", detail)
	}

	read := result(t, c.call(t, `{"id":2,"verb":"read-agent-messages","params":{"session":"askhuman","peek":true}}`))
	if n, _ := read["messages"].([]any); len(n) != 0 {
		t.Errorf("a refused ask left a record in the ring: %v", read)
	}
}

func TestSendToClosedInboxNamesTimeWithoutOtherPanes(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, a, b := twoWindowSession(t, d, "gone")
	c := dialVerb(t, sp)
	if err := sess.RenameDaemonWindow(b, "recipient"); err != nil {
		t.Fatal(err)
	}
	before := time.Now().UTC().Truncate(time.Second)
	if _, err := sess.CloseDaemonWindow(b, "test"); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{b, b[:8], "recipient"} {
		resp := callVerb(t, c, "send-agent-message", map[string]any{"session": "gone", "to": target, "text": "hello"})
		e := errorOf(t, resp)
		_, tail, found := strings.Cut(e["message"].(string), " closed at ")
		stamp, _, _ := strings.Cut(tail, ". ")
		at, err := time.Parse(time.RFC3339, stamp)
		if !found || err != nil || at.Before(before) || at.After(time.Now()) || e["code"] != ErrVerbWindowNotFound || hintOf(t, e)["available"] != nil {
			t.Fatalf("target %s: %v", target, e)
		}
	}
	if err := sess.RenameDaemonWindow(a, "recipient"); err != nil {
		t.Fatal(err)
	}
	result(t, callVerb(t, c, "send-agent-message", map[string]any{"session": "gone", "to": "recipient", "text": "hello"}))
}

func TestClosedPaneNotifiesMailSender(t *testing.T) {
	d, sp, sender, recipient, other := mailFixture(t, "read", "write", "mail")
	c := dialVerb(t, sp)
	send := func(name, to string) {
		result(t, callP(c, t, "send-agent-message", map[string]any{"session": name, "to": to, "text": "private message"}))
	}
	send("a", recipient)
	send("b", other)
	d.setApprovalPeer(nil)
	person := dialVerb(t, sp)
	result(t, callP(person, t, "read-agent-messages", map[string]any{"session": "a", "to": recipient}))
	for name, id := range map[string]string{"a": recipient, "b": other} {
		if _, err := d.manager.GetSession(name).CloseDaemonWindow(id, "test"); err != nil {
			t.Fatal(err)
		}
	}
	eventually(t, "the sender receives a notice", 3*time.Second, func() bool {
		for _, msg := range readAll(t, person, "a") {
			if msg["from"] == taskByDaemon {
				return true
			}
		}
		return false
	})
	box := result(t, callP(person, t, "read-agent-messages", map[string]any{"session": "a", "to": sender, "unread": true}))
	msgs, _ := box["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("want one notice for unread mail, got %v", box)
	}
	msg := msgs[0].(map[string]any)
	body, _ := msg["text"].(string)
	if msg["from"] != taskByDaemon || !strings.Contains(body, shortWindowID(other)) || !strings.Contains(body, "closed") || strings.Contains(body, "private message") {
		t.Fatalf("notice: %v", msg)
	}
}

func TestMailOnRecipientClose(t *testing.T) {
	for _, mode := range []string{"unread", "read", "gone", "claimed", "link", "localHuman", "remoteHuman"} {
		t.Run(mode, func(t *testing.T) {
			d, sp, sender, target, _ := mailFixture(t, "read", "write", "mail")
			s := d.manager.GetSession("a")
			d.setApprovalPeer(nil)
			c := dialVerb(t, sp)
			send := func(peer *verbConn, from, nonce string) any {
				p := map[string]any{"session": "a", "to": target, "text": "private body", "subject": "private subject"}
				if from != "" {
					p["from"] = from
				}
				if nonce != "" {
					p["human_nonce"] = nonce
				}
				r := result(t, callP(peer, t, "send-agent-message", p))
				if nonce != "" && r["verified_human"] != true {
					t.Fatal("fixture is not verified")
				}
				return r["message_id"]
			}
			closePane := func(id string) {
				if _, err := s.CloseDaemonWindow(id, "fixture"); err != nil {
					t.Fatal(err)
				}
			}
			want := 0
			dest := sender
			var ids []any
			switch mode {
			case "localHuman", "remoteHuman":
				sock := sp
				if mode == "remoteHuman" {
					sock = LinkHumanSocketPath(sp)
				} else {
					want = 1
				}
				peer := dialVerb(t, sock)
				tui := attachTUI(t, sock, "a")
				dest = AgentInboxHuman
				ids = append(ids, send(peer, dest, tui.HumanNonce()))
			case "claimed":
				send(c, sender, "")
			case "link":
				send(dialLink(t, sp), sender, "")
			default:
				d.setApprovalPeer(func(*connState) (bool, string) { return true, sender })
				pane := dialVerb(t, sp)
				ids = append(ids, send(pane, "", ""), send(pane, "", ""))
				d.setApprovalPeer(nil)
				msgs := readAll(t, c, "a")
				if len(msgs) != 2 || msgs[0]["from_proven"] != true || msgs[1]["from_proven"] != true {
					t.Fatalf("expected two proven messages: %v", msgs)
				}

				switch mode {
				case "read":
					result(t, callP(c, t, "read-agent-messages", map[string]any{"session": "a", "to": target}))
				case "gone":
					closePane(sender)
				default:
					want = 1
				}
			}
			closePane(target)
			s.stateMu.Lock()
			s.emit(SessionEvent{Type: EventWindowClosed, Window: target})
			s.unlockState()
			if _, ok := d.agents.send(s.ID, AgentMessage{Kind: agentMsgDirect, To: target, Text: "late"}); ok {
				t.Error("late mail accepted")
			}
			if want > 0 {
				eventually(t, "the sender receives a notice", 3*time.Second, func() bool {
					for _, msg := range readAll(t, c, "a") {
						if msg["from"] == taskByDaemon {
							return true
						}
					}
					return false
				})
			}
			n := 0
			for _, m := range readAll(t, c, "a") {
				if m["from"] != taskByDaemon {
					continue
				}
				n++
				body := fmt.Sprint(m["text"])
				if m["to"] != dest || strings.Contains(body, "private") || !strings.Contains(body, shortWindowID(target)) {
					t.Errorf("unexpected notice: %v", m)
				}
				for _, id := range ids {
					if !strings.Contains(body, fmt.Sprint("#", id)) {
						t.Errorf("missing id %v: %v", id, m)
					}
				}
			}
			if n != want {
				t.Errorf("got %d notices, want %d", n, want)
			}
		})
	}
}

func TestPartialReadUpdatesHumanThread(t *testing.T) {
	for _, sleeping := range []bool{false, true} {
		t.Run(fmt.Sprintf("snoozed=%t", sleeping), func(t *testing.T) {
			d, sp := startTestDaemon(t)
			_, pane, _ := twoWindowSession(t, d, "work")
			c := dialVerb(t, sp)
			first := result(t, sendJSON(t, c, 1, map[string]any{"session": "work", "from": pane, "to": AgentInboxHuman, "text": "First"}))
			result(t, sendJSON(t, c, 2, map[string]any{"session": "work", "from": pane, "to": AgentInboxHuman, "text": "Second", "reply_to": first["message_id"]}))
			params := map[string]any{"session": "work", "to": AgentInboxHuman, "peek": true}
			peek := result(t, callVerb(t, c, "read-agent-messages", params))
			if peek["marked_seen"] != float64(2) {
				t.Fatalf("Expected two seen messages. Got %v", peek)
			}
			id := openItems(t, d.attention)[0].ID
			if sleeping {
				if err := snooze(t, d.attention, id, SnoozeUntilChange); err != nil {
					t.Fatal(err)
				}
			}
			params["peek"], params["unread"], params["limit"] = false, true, 1
			read := result(t, callVerb(t, c, "read-agent-messages", params))
			if read["marked_read"] != float64(1) {
				t.Fatalf("Expected one read message. Got %v", read)
			}
			it, ok := d.attentionItemAnywhere(id)
			if !ok || it.Count != 1 || it.Seen != 1 || it.Summary != "First" || (it.SnoozedUntil != 0) != sleeping {
				t.Fatalf("Expected only the first message. Got %v", it)
			}
			result(t, callVerb(t, c, "read-agent-messages", params))
			if _, ok := d.attentionItemAnywhere(id); ok {
				t.Fatal("The Inbox still lists a fully read thread")
			}
		})
	}
}

func TestReleaseAdvancesToOtherHeldMail(t *testing.T) {
	d, sp := startTestDaemon(t)
	_, pane, _ := twoWindowSession(t, d, "work")
	d.SetLinkPolicies(holdAll())
	link := dialLink(t, sp)
	p := map[string]any{"session": "work", "to": pane, "from": "planner", "from_host": "laptop", "text": "First"}
	first := result(t, sendJSON(t, link, 1, p))
	p["reply_to"], p["text"] = first["message_id"], "Second"
	second := result(t, sendJSON(t, link, 2, p))
	c := dialVerb(t, sp)
	tui := attachTUI(t, sp, "work")
	params := map[string]any{"session": "work", "id": second["message_id"], "human_nonce": tui.HumanNonce()}
	result(t, callVerb(t, c, "release-agent-message", params))
	items := openItems(t, d.attention)
	if len(items) != 1 || float64(items[0].HeldID) != first["message_id"] || items[0].Count != 1 || items[0].Summary != "First" {
		t.Fatalf("Expected the first message on hold. Got %v", items)
	}
	params["id"] = items[0].HeldID
	result(t, callVerb(t, c, "release-agent-message", params))
	if items := openItems(t, d.attention); len(items) != 0 {
		t.Fatalf("The Inbox still lists released mail. Got %v", items)
	}
}
