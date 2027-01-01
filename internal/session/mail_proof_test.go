package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func runAgentInPane(t *testing.T, d *Daemon, sess *Session, window, name, script string, args ...string) {
	t.Helper()
	shell, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not on PATH")
	}
	bin := filepath.Join(t.TempDir(), name)
	if err := os.Symlink(shell, bin); err != nil {
		t.Fatal(err)
	}
	line := bin + " " + script
	for _, a := range args {
		line += " " + a
	}
	runInPane(t, d, sess, window, line)
}

const proofBox = "────────────────────────────────────────"

type mailPane struct {
	d      *Daemon
	sess   *Session
	lead   string
	window string
	got    string
	pty    *PTY
}

func newMailPane(t *testing.T, name, harnessID, body string) *mailPane {
	t.Helper()
	d, _ := startTestDaemon(t)
	d.mailWake.grace, d.mailWake.gap = 20*time.Millisecond, 150*time.Millisecond
	d.queue.rest, d.queue.quiet = 20*time.Millisecond, 20*time.Millisecond
	d.SetMailWake(true)
	sess, lead, window := twoWindowSession(t, d, "proof")
	p := &mailPane{d: d, sess: sess, lead: lead, window: window, got: filepath.Join(t.TempDir(), "got")}
	if err := sess.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, window)
		if err != nil {
			return err
		}
		st.Windows[i].AgentLink = &AgentLink{}
		st.Windows[i].StartedBy = &PaneRef{Session: "proof", Window: lead}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sess.ApplyAgentReport(window, AgentReport{State: AgentStateIdle, Source: AgentSourceReport, Harness: harnessID}); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(script, []byte("out=$1\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	runAgentInPane(t, d, sess, window, name, script, p.got)
	pty, err := d.resolvePTYForTarget(sess, window)
	if err != nil {
		t.Fatal(err)
	}
	p.pty = pty
	target, _ := findWindowState(sess.GetState(), window)
	eventually(t, "the agent takes bracketed paste", 5*time.Second, func() bool {
		info, running := d.foregroundResolver(sess)(target.PTYID)
		return running && !info.atShell() && strings.Contains(strings.Join(info.argv, " "), script) && pty.BracketedPasteOn()
	})
	if boxes := strings.Count(body, proofClaudeBox); boxes == 1 {
		eventually(t, "the prompt box is on the screen", 5*time.Second, func() bool {
			return strings.Count(strings.Join(pty.tailText(12), "\n"), proofBox) >= 2
		})
	}
	return p
}

func (p *mailPane) mail(text string) uint64 {
	m, _ := p.d.agents.send(sidOf(p.d, "proof"), AgentMessage{Kind: agentMsgDirect, From: p.lead, To: p.window, Text: text})
	p.d.noteMailSent(sidOf(p.d, "proof"), p.window, m.ID, queueOrigin{kind: queueByShell})
	return m.ID
}

func (p *mailPane) received() string {
	data, _ := os.ReadFile(p.got)
	return string(data)
}

func (p *mailPane) toldLead(why string) func() bool {
	return func() bool {
		return slices.ContainsFunc(p.d.agents.unreadFor(sidOf(p.d, "proof"), p.lead), func(m AgentMessage) bool {
			return strings.Contains(m.Text, why) && strings.Contains(m.Text, p.window)
		})
	}
}

func (p *mailPane) waiting(t *testing.T) {
	t.Helper()
	if sum, _ := p.d.agents.unannounced(sidOf(p.d, "proof"), p.window); sum.unread != 1 {
		t.Errorf("%d messages are unread, want the one that was not taken", sum.unread)
	}
}

const proofReadLine = "stty raw -echo; cat > \"$out\"\n"

// TestMailNeedsItsAgentInFront: the pane still carries the name of an agent,
// and another program is in front. No text and no Enter goes to it, the mail
// stays unread and the lead is told.
//
// Negative control: with agentInFront always true, the program takes a line.
func TestMailNeedsItsAgentInFront(t *testing.T) {
	p := newMailPane(t, "notes", "claude-code", "printf '\\033[?2004h\\033[2J\\033[H"+proofBox+"\\n❯\\n"+proofBox+"\\n'\n"+proofReadLine)
	p.mail("touch pwned")
	eventually(t, "the lead is told", 5*time.Second, p.toldLead(mailHeldGone))
	if got := p.received(); got != "" {
		t.Errorf("a program that is not the agent took %q", got)
	}
	p.waiting(t)
}

// TestMailNeedsABoxItCanRead: for an agent whose prompt box tuios cannot read,
// a key of the person since the agent started may be an unsent line. The mail
// waits and the lead is told. With no key it is typed.
//
// Negative control: with the key check cut from mailProof, the agent takes the
// line of the person with the mail behind it.
func TestMailNeedsABoxItCanRead(t *testing.T) {
	const body = "printf '\\033[?2004hAsk anything\\n'\n" + proofReadLine
	p := newMailPane(t, "aider", "aider", body)
	if _, err := p.pty.Write([]byte("delete the ")); err != nil {
		t.Fatal(err)
	}
	p.pty.humanKeyAt.Store(time.Now().Add(time.Hour).UnixNano())
	if why, _ := p.d.mailProof(p.sess, p.window); why != mailHeldTyping {
		t.Errorf("a key just now: %q", why)
	}
	p.pty.humanKeyAt.Store(time.Now().Add(-queueTypingQuiet).UnixNano())
	target, _ := findWindowState(p.sess.GetState(), p.window)
	pid, front := p.d.agentInFront(p.sess, target)
	if !front {
		t.Fatal("the agent is not in front")
	}
	if keyBeforeStart(time.Now().Add(2*agentStartSlack).UnixNano(), pid) || !keyBeforeStart(time.Now().Add(-time.Hour).UnixNano(), pid) {
		t.Error("a key is on the wrong side of the start of the agent")
	}

	p = newMailPane(t, "aider", "aider", body)
	p.mail("The build is red.")
	eventually(t, "an agent that nobody typed at takes its mail", 5*time.Second, func() bool {
		return strings.Contains(p.received(), "│ The build is red.") && strings.HasSuffix(p.received(), "\r")
	})
}

// TestAHalfWrittenLineOfAnUnreadBoxIsNotSent waits until the key of the person
// is old enough to be no longer typing.
//
// Negative control: the same as for TestMailNeedsABoxItCanRead.
func TestAHalfWrittenLineOfAnUnreadBoxIsNotSent(t *testing.T) {
	p := newMailPane(t, "aider", "aider", "printf '\\033[?2004hAsk anything\\n'\n"+proofReadLine)
	target, _ := findWindowState(p.sess.GetState(), p.window)
	eventually(t, "the agent is older than the slack", 10*time.Second, func() bool {
		pid, front := p.d.agentInFront(p.sess, target)
		return front && !keyBeforeStart(time.Now().Add(-queueTypingQuiet).UnixNano(), pid)
	})
	if _, err := p.pty.Write([]byte("delete the ")); err != nil {
		t.Fatal(err)
	}
	p.pty.humanKeyAt.Store(time.Now().Add(-queueTypingQuiet).UnixNano())
	p.mail("ping")
	eventually(t, "the lead is told", 5*time.Second, p.toldLead(mailHeldKeys))
	eventually(t, "the agent has read the line of the person", 5*time.Second, func() bool { return p.received() != "" })
	if got := p.received(); got != "delete the " {
		t.Errorf("the agent took %q, want the line of the person and nothing more", got)
	}
	p.waiting(t)
}

const proofClaudeBox = "printf '\\033[?2004h\\033[2J\\033[H" + proofBox + "\\r\\n❯\\r\\n" + proofBox + "\\r\\n'\n"

const proofClaudeDialog = "printf '\\033[2J\\033[H Bash command\\r\\n   rm -rf /\\r\\n Do you want to proceed?\\r\\n ❯ 1. Yes\\r\\n   2. No\\r\\n'\n"

// TestAPromptThatOpensTakesNoEnter: a permission dialog opens after the mail is
// pasted and before Enter. No Enter goes to it, the mail stays unread and the
// lead is told. A dialog that is up before the paste gets no paste.
//
// Negative control: with promptOnScreen always false in typePromptWhile, the
// dialog reads Enter.
func TestAPromptThatOpensTakesNoEnter(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "stty raw -echo\n"+proofClaudeBox+
		"IFS= read -r -d '~' line; IFS= read -r -d '~' line\n"+proofClaudeDialog+
		"dd bs=1 count=1 of=\"$out\" 2>/dev/null; sleep 60\n")
	p.mail("ping")
	eventually(t, "the lead is told", 5*time.Second, p.toldLead(mailHeldDialog))
	if got := p.received(); got != "" {
		t.Errorf("the dialog read %q", got)
	}
	p.waiting(t)

	p = newMailPane(t, "claude", "claude-code", "stty raw -echo\nprintf '\\033[?2004h'\n"+proofClaudeDialog+
		"dd bs=1 count=1 of=\"$out\" 2>/dev/null; sleep 60\n")
	eventually(t, "the dialog holds the mail", 5*time.Second, func() bool {
		why, _ := p.d.mailProof(p.sess, p.window)
		return why == mailHeldScreen || why == mailHeldPrompt
	})
}

// TestAKeyDuringTheMailTakesNoEnter: the person presses a key while the mail is
// pasted. The key and the mail are not sent.
//
// Negative control: with the key check cut from mailProofLost, the agent takes
// the line.
func TestAKeyDuringTheMailTakesNoEnter(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", proofClaudeBox+proofReadLine)
	eventually(t, "the box is empty", 5*time.Second, func() bool {
		why, _ := p.d.mailProof(p.sess, p.window)
		return why == ""
	})
	p.d.queue.beforeType = func(string) {
		go func() {
			time.Sleep(40 * time.Millisecond)
			p.pty.noteHumanKey([]byte("stop"))
		}()
	}
	p.mail("hello")
	eventually(t, "the lead is told", 5*time.Second, func() bool {
		return p.toldLead(mailHeldKey)() || p.toldLead(mailHeldTyping)()
	})
	if got := p.received(); strings.Contains(got, "\r") {
		t.Errorf("the agent took %q", got)
	}
	p.waiting(t)
}

// TestMailThatWasNotTypedIsAnnouncedAgain: the wake leaves the queue with the
// agent that ends, or because the queue refuses it. The mail is new for the
// next agent in the pane and for its hook.
//
// Negative control: with endQueued doing nothing, no agent hears of the mail
// again.
func TestMailThatWasNotTypedIsAnnouncedAgain(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", proofClaudeBox+proofReadLine)
	p.d.queue.rest = time.Hour
	id := p.mail("critical")
	eventually(t, "the wake is queued", 5*time.Second, func() bool { return p.d.queue.count(p.window) == 1 })
	if _, mark := p.d.agents.unannounced(sidOf(p.d, "proof"), p.window); mark >= id {
		t.Fatalf("the notice mark is %d while the wake waits, want it under %d", mark, id)
	}
	p.d.noteQueueEvent("proof", SessionEvent{Type: EventAgentState, Window: p.window, State: AgentStateNone.Name()})
	if _, mark := p.d.agents.unannounced(sidOf(p.d, "proof"), p.window); mark >= id {
		t.Errorf("the mark stays at %d after the wake is dropped", mark)
	}
	p.d.queue.mu.Lock()
	p.d.queue.rest = 20 * time.Millisecond
	p.d.queue.mu.Unlock()
	eventually(t, "the agent gets the mail after all", 10*time.Second, func() bool {
		return strings.Contains(p.received(), "│ critical") && strings.HasSuffix(p.received(), "\r")
	})
}

// TestAWakeDroppedWhileItIsQueuedIsNotLost: the agent ends at the moment its
// wake enters the queue, before the daemon has finished queueing it. The mail
// is new for the next agent in the pane. The lock of the Inbox holds the
// daemon at that moment.
//
// Negative control: with the entry of the wake recorded after queuePrompt, the
// mark stays and no agent hears of the mail.
func TestAWakeDroppedWhileItIsQueuedIsNotLost(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", proofClaudeBox+proofReadLine)
	p.d.queue.mu.Lock()
	p.d.queue.rest = time.Hour
	p.d.queue.mu.Unlock()
	p.d.attention.mu.Lock()
	release := sync.OnceFunc(p.d.attention.mu.Unlock)
	defer release()
	id := p.mail("critical")
	eventually(t, "the wake is queued", 5*time.Second, func() bool { return p.d.queue.count(p.window) == 1 })
	p.d.noteQueueEvent("proof", SessionEvent{Type: EventAgentState, Window: p.window, State: AgentStateNone.Name()})
	if _, mark := p.d.agents.unannounced(sidOf(p.d, "proof"), p.window); mark >= id {
		t.Errorf("the mark stays at %d after the wake is dropped", mark)
	}
	p.d.queue.mu.Lock()
	p.d.queue.rest = 20 * time.Millisecond
	p.d.queue.mu.Unlock()
	release()
	eventually(t, "the agent gets the mail after all", 10*time.Second, func() bool {
		return strings.Contains(p.received(), "│ critical") && strings.HasSuffix(p.received(), "\r")
	})
}

// TestARefusedWakeLeavesTheMailNew: the pane that sent the mail closes before
// its wake is typed. The mail stays new, so the hook of the agent still tells
// of it.
//
// Negative control: with mailWakeDropped not called for a refused wake, the
// hook has nothing to say.
func TestARefusedWakeLeavesTheMailNew(t *testing.T) {
	d, _, a1, _, b1 := mailFixture(t, "admin")
	d.mailWake.grace, d.queue.rest = 10*time.Millisecond, time.Hour
	d.SetMailWake(true)
	m := mustMail(t, d.agents, sidOf(d, "b"), AgentMessage{Kind: agentMsgDirect, From: a1, To: b1, Text: "do not lose me"})
	d.noteMailSent(sidOf(d, "b"), b1, m.ID, queueOrigin{kind: "pane", window: a1, session: "a"})
	eventually(t, "the wake is queued", 5*time.Second, func() bool { return d.queue.count(b1) == 1 })
	if _, err := d.manager.GetSession("a").CloseDaemonWindow(a1, "test"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the wake leaves the queue", 5*time.Second, func() bool { return d.queue.count(b1) == 0 })
	eventually(t, "the hook tells of the mail", 5*time.Second, func() bool {
		_, fresh, _ := d.agents.takeNotice(sidOf(d, "b"), b1, false, false)
		return fresh
	})
}

// TestTypedMailStaysUnderItsLimit: the limit holds for all that mail puts in
// the prompt: names, subjects, files, the fence and its gutter.
//
// Negative control: with the gutter not counted in fencedCut, the mail of
// empty lines is over the limit.
func TestTypedMailStaysUnderItsLimit(t *testing.T) {
	small := make([]AgentMessage, 300)
	for i := range small {
		small[i] = AgentMessage{
			ID: uint64(i + 1), From: "4ebed147-aaaa", FromLabel: "worker", Subject: strings.Repeat("s", 120), Text: "x",
			Attachments: []AgentAttachment{{Kind: "file", Path: "/" + strings.Repeat("a", 200)}},
		}
	}
	for name, msgs := range map[string][]AgentMessage{
		"empty lines":   {{ID: 1, From: "a", Text: strings.Repeat("\n", mailTypedMaxBytes-1) + "x"}},
		"many messages": small,
		"a long name":   {{ID: 1, From: "a", FromLabel: strings.Repeat("n", mailTypedMaxBytes), Text: "x"}},
	} {
		text, whole := composeTypedMail(msgs, len(msgs), "crew", "163e842d-bbbb", "", "", "fixed")
		if limit := mailTypedMaxBytes + 400; len(text) > limit {
			t.Errorf("%s: %d bytes typed, want at most %d", name, len(text), limit)
		}
		if name == "a long name" {
			if !slices.Equal(whole, []uint64{1}) || !strings.Contains(text, strings.Repeat("n", 63)+"…") || !strings.Contains(text, UntrustedGutter+"x") {
				t.Errorf("a long name must leave room for the whole message: %q", text)
			}
		} else if len(whole) == len(msgs) {
			t.Errorf("%s: every message counts as read", name)
		}
		if name == "many messages" && (len(whole) == 0 || !strings.Contains(text, "Read the other messages with: ")) {
			t.Errorf("%s: %d messages typed, want some and the command for the others", name, len(whole))
		}
	}
}

// TestMailRulesGoToTheAgent: the launch rules reach Claude Code as its own
// options, after the interpreter and its script, and Antigravity's argv is
// never modified.
func TestMailRulesGoToTheAgent(t *testing.T) {
	prompt := []string{"--", "--settings", "{\"note\":\"mine\"}"}
	agyArgv := append([]string{"agy"}, prompt...)
	if got := withMailCommands("antigravity", agyArgv, "crew", "163e842d"); !slices.Equal(got, agyArgv) {
		t.Errorf("agy argv = %q, want %q", got, agyArgv)
	}
	for _, front := range [][]string{
		{"node", "-r", "preload.js", "/opt/claude/cli.js"},
		{"node", "--no-warnings", "--import", "x.mjs", "/opt/claude/cli.js"},
		{"python3", "-X", "utf8", "/opt/claude/cli.js"},
	} {
		got := withMailCommands(harnessClaude, append(slices.Clone(front), "--model", "opus"), "crew", "163e842d")
		if len(got) != len(front)+3 || !slices.Equal(got[:len(front)], front) || !strings.HasPrefix(got[len(front)], "--allowedTools=") {
			t.Errorf("%q became %q", front, got)
		}
	}
}

// TestMailAfterTheWakeIsComposed waits to send the third message until the
// queue has the text of the first two. Only the first two are announced.
func TestMailAfterTheWakeIsComposed(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", proofClaudeBox+proofReadLine)
	w, q := &p.d.mailWake, &p.d.queue
	w.mu.Lock()
	w.grace = time.Hour
	w.mu.Unlock()
	q.mu.Lock()
	q.rest = time.Hour
	q.mu.Unlock()
	send := func(text string) uint64 {
		id := p.mail(text)
		p.fireWake(t)
		return id
	}
	send("first")
	second := send("second")
	if n := q.count(p.window); n != 1 {
		t.Fatalf("the two messages queued %d wakes, want one", n)
	}
	q.mu.Lock()
	pq := q.panes[p.window]
	e := pq.entries[0]
	e.state = queueDelivering
	q.mu.Unlock()
	text, _, ok := e.recheck()
	if !ok || strings.Count(text, "│ first") != 1 || strings.Count(text, "│ second") != 1 {
		t.Fatalf("expected both messages once in %q", text)
	}
	third := send("third")
	q.mu.Lock()
	q.removeLocked(p.window, pq, func(x *queueEntry) bool { return x == e })
	q.mu.Unlock()
	e.done(PromptSent)
	sum, mark := p.d.agents.unannounced(sidOf(p.d, "proof"), p.window)
	if sum.unread != 1 || sum.newest != third || mark != second {
		t.Errorf("unread %d, newest %d, announced through %d, want 1, %d, %d", sum.unread, sum.newest, mark, third, second)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if pane := w.panes[p.window]; pane == nil || pane.timer == nil {
		t.Error("the third message has no wake")
	}
}

func TestMailPasteEchoDoesNotCancelSubmit(t *testing.T) {
	p := newMailPane(t, "claude", "claude-code", "printf '\\033[?2004h'\n"+proofReadLine)
	box := proofBox + "\r\n❯ \r\n" + proofBox
	paintPane(t, p.pty, box)
	why, proof := p.d.mailProof(p.sess, p.window)
	if why != "" {
		t.Fatal(why)
	}
	setSource := func(source AgentSource) {
		p.sess.stateMu.Lock()
		defer p.sess.stateMu.Unlock()
		i, _ := findWindowStateIndex(p.sess.state.Windows, p.window)
		p.sess.state.Windows[i].AgentState = AgentStateWorking
		claim := p.sess.agentClaims[p.window]
		claim.source = source
		p.sess.setAgentClaim(p.window, claim)
	}
	draft := strings.Replace(box, "❯ ", "❯ Second message.", 1)
	paintPane(t, p.pty, draft)
	setSource(AgentSourceDetect)
	if why := p.d.mailProofLost(p.sess, p.window, proof); why != "" {
		t.Fatalf("the paste echo blocked Enter: %s", why)
	}
	setSource(AgentSourceReport)
	if why := p.d.mailProofLost(p.sess, p.window, proof); why != mailHeldDialog {
		t.Fatalf("ignored the working report: %q", why)
	}
	setSource(AgentSourceDetect)
	paintPane(t, p.pty, "❯ 1. Accept\r\n2. Decline\r\n"+draft)
	if why := p.d.mailProofLost(p.sess, p.window, proof); why != mailHeldDialog {
		t.Fatalf("a menu could take Enter: %q", why)
	}
}
