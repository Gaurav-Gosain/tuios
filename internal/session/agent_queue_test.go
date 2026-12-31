package session

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func queueFixture(t *testing.T) (*Daemon, string, *Session, *verbConn, string, string) {
	t.Helper()
	d, sp := startTestDaemon(t)
	d.queue.rest = 50 * time.Millisecond
	sess, a, b := twoWindowSession(t, d, "work")
	return d, sp, sess, dialVerb(t, sp), a, b
}

func eventually(t *testing.T, what string, within time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within * time.Duration(testDeadlineScale))
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %s", what, within)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func paneShows(t *testing.T, d *Daemon, sess *Session, window, s string) bool {
	t.Helper()
	pty, err := d.resolvePTYForTarget(sess, window)
	if err != nil {
		t.Fatalf("resolvePTYForTarget: %v", err)
	}
	return strings.Contains(pty.CaptureContent(true, false), s)
}

func queuedEntries(t *testing.T, c *verbConn, window string) []map[string]any {
	t.Helper()
	res := result(t, callP(c, t, "list-queued", map[string]any{"session": "work", "window": window}))
	raw, _ := res["entries"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, e := range raw {
		out = append(out, e.(map[string]any))
	}
	return out
}

// TestQueuedPaneEntryIsCheckedAgainWhenTyped: an entry a pane queued is typed
// only if the pane may still type into the target, by its grants as they are
// when the agent comes to rest. A pane whose grants shrank loses its entry,
// and nothing is typed.
func TestQueuedPaneEntryIsCheckedAgainWhenTyped(t *testing.T) {
	d, sp, a1, a2, _ := scopeFixture(t)
	d.queue.rest = 50 * time.Millisecond
	sess := d.manager.GetSession("a")
	person := dialVerb(t, sp)
	result(t, callP(person, t, "set-pane-grants", map[string]any{"session": "a", "window": a1, "grants": []string{"read", "write"}}))
	result(t, callP(person, t, "set-pane-grants", map[string]any{"session": "a", "window": a2, "grants": []string{"read"}}))
	setAgentState(t, person, "a", a2, "working", "", "")

	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	pane := dialVerb(t, sp)
	result(t, callP(pane, t, "queue-prompt", map[string]any{"window": a2, "text": "echo from-a1"}))
	d.setApprovalPeer(nil)

	result(t, callP(person, t, "set-pane-grants", map[string]any{"session": "a", "window": a1, "grants": []string{"read"}}))
	setAgentState(t, person, "a", a2, "idle", "", "")
	eventually(t, "the entry is dropped at delivery", 3*time.Second, func() bool { return d.queue.count(a2) == 0 })
	time.Sleep(200 * time.Millisecond)
	if paneShows(t, d, sess, a2, "from-a1") {
		t.Fatal("an entry was typed for a pane that no longer holds write")
	}

	result(t, callP(person, t, "set-pane-grants", map[string]any{"session": "a", "window": a1, "grants": []string{"read", "write"}}))
	setAgentState(t, person, "a", a2, "working", "", "")
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a1 })
	pane2 := dialVerb(t, sp)
	result(t, callP(pane2, t, "queue-prompt", map[string]any{"window": a2, "text": "echo again-a1"}))
	d.setApprovalPeer(nil)
	setAgentState(t, person, "a", a2, "idle", "", "")
	eventually(t, "the entry is typed", 5*time.Second, func() bool { return paneShows(t, d, sess, a2, "again-a1") })
}

// TestQueueOriginRefusalForALink: an entry a linked machine queued is typed
// only while that machine's policy still allows write.
func TestQueueOriginRefusalForALink(t *testing.T) {
	d, _, sess, _, _, b := queueFixture(t)
	target, _ := findWindowStatePtr(sess.GetState(), b)
	e := &queueEntry{origin: queueOrigin{kind: "link", peer: "laptop"}}
	if why := d.queueOriginRefusal(e, sess, target); why != "" {
		t.Fatalf("the default policy, which allows write, refused: %s", why)
	}
	d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{"list"}}})
	if why := d.queueOriginRefusal(e, sess, target); why == "" || !strings.Contains(why, "laptop") {
		t.Fatalf("a link that may only list was not refused: %q", why)
	}
}

// TestQueueOriginRefusalForAProcessOutsidePanes: a process the daemon starts
// outside every pane, such as an after-agent-state hook, holds the default
// grants in no session. Its mail wake or queued prompt is typed while that
// default holds admin, and refused once it does not. A caller whose process
// went away holds the strict default and lends a wake nothing.
func TestQueueOriginRefusalForAProcessOutsidePanes(t *testing.T) {
	d, _, sess, _, _, b := queueFixture(t)
	target, _ := findWindowStatePtr(sess.GetState(), b)
	hook := &paneAuth{window: unplacedWindow, via: "pid", grants: d.manager.grants.defaults()}
	if !hook.outsideWithAdmin() {
		t.Fatalf("a hook under the open default (%s) is not outside with admin", hook.grants.String())
	}
	e := &queueEntry{origin: queueOrigin{kind: "pane", window: hook.window, outside: hook.outsideWithAdmin()}}
	if why := d.queueOriginRefusal(e, sess, target); why != "" {
		t.Fatalf("a hook under the open default was refused: %s", why)
	}
	gone := &paneAuth{window: unplacedWindow, via: "pid", grants: d.manager.grants.strictDefaults()}
	if gone.outsideWithAdmin() {
		t.Fatal("a caller held to the strict default counts as outside with admin")
	}
	d.onConfigReload(&config.UserConfig{Agents: config.AgentsConfig{Permissions: config.PermissionsConfig{Mode: "strict", Grants: []string{"read", "write"}}}}, nil)
	if why := d.queueOriginRefusal(e, sess, target); why == "" || !strings.Contains(why, "outside every pane") {
		t.Fatalf("a hook whose default lost admin was not refused: %q", why)
	}
}

// TestCancelQueuedOwnership: the person drops anything, a pane only what it
// queued, a shell anything but the person's.
func TestCancelQueuedOwnership(t *testing.T) {
	d, sp, _, c, a, b := queueFixture(t)
	setAgentState(t, c, "work", b, "working", "", "")
	tui := attachTUI(t, sp, "work")

	byPerson := result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "from the person", "human_nonce": tui.HumanNonce()}))
	byShell := result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "from a shell"}))
	d.setApprovalPeer(func(*connState) (bool, string) { return true, a })
	pane := dialVerb(t, sp)
	byPane := result(t, callP(pane, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "from pane a"}))

	entries := queuedEntries(t, c, b)
	if len(entries) != 3 || entries[0]["by"] != queueByHuman || entries[1]["by"] != queueByShell || entries[2]["by"] != a {
		t.Fatalf("list-queued = %v, want by human, shell and pane a", entries)
	}
	wantForbidden(t, "a pane dropping the person's entry", callP(pane, t, "cancel-queued", map[string]any{"session": "work", "id": byPerson["id"]}))
	wantForbidden(t, "a pane dropping the shell's entry", callP(pane, t, "cancel-queued", map[string]any{"session": "work", "id": byShell["id"]}))
	got := result(t, callP(pane, t, "cancel-queued", map[string]any{"session": "work", "window": b, "all": true}))
	if ids, _ := got["cancelled"].([]any); len(ids) != 1 || ids[0] != byPane["id"] || got["queued"] != float64(2) {
		t.Fatalf("a pane's cancel all = %v, want only its own entry dropped", got)
	}
	wantForbidden(t, "a pane queueing as another window", callP(pane, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "x", "from": b}))
	d.setApprovalPeer(nil)

	mustRefuse(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "x", "human_nonce": "0123456789abcdef0123456789abcdef"}), ErrVerbNotHuman, "a nonce that does not verify")

	wantForbidden(t, "a shell dropping the person's entry", callP(c, t, "cancel-queued", map[string]any{"session": "work", "id": byPerson["id"]}))
	result(t, callP(c, t, "cancel-queued", map[string]any{"session": "work", "id": byShell["id"]}))
	got = result(t, callP(c, t, "cancel-queued", map[string]any{"session": "work", "window": b, "all": true, "human_nonce": tui.HumanNonce()}))
	if ids, _ := got["cancelled"].([]any); len(ids) != 1 || ids[0] != byPerson["id"] || got["queued"] != float64(0) {
		t.Fatalf("the person's cancel all = %v, want their entry dropped and the queue empty", got)
	}
	mustRefuse(t, callP(c, t, "cancel-queued", map[string]any{"session": "work", "id": "q999"}), ErrVerbInvalidParams, "an id that is not queued")
}

// TestQueueStampOutlivesTheQueue: an entry queued just after the queue
// emptied still waits for a rest reached after the last entry was typed,
// rather than being typed at once into an agent still on that entry.
func TestQueueStampOutlivesTheQueue(t *testing.T) {
	d, _, sess, c, _, b := queueFixture(t)
	d.queue.quiet = 1500 * time.Millisecond
	if _, _, err := sess.ApplyAgentReport(b, AgentReport{State: AgentStateUnknown}); err != nil {
		t.Fatal(err)
	}
	result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "echo stamp-$((10+1))"}))
	eventually(t, "the first entry is typed and the queue empties", 5*time.Second, func() bool {
		return paneShows(t, d, sess, b, "stamp-11") && d.queue.count(b) == 0
	})
	second := result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "echo stamp-$((10+2))"}))
	if second["delivering"] != false {
		t.Errorf("an entry queued while the agent is still on the last one reports delivering %v, want false", second["delivering"])
	}
	time.Sleep(300 * time.Millisecond)
	if paneShows(t, d, sess, b, "stamp-$((10+2))") {
		t.Fatal("the entry was typed without a new rest after the last one")
	}
	eventually(t, "the entry is typed at the next rest", 5*time.Second, func() bool { return paneShows(t, d, sess, b, "stamp-12") })

	d.queue.mu.Lock()
	_, stamped := d.queue.typed[b]
	d.queue.mu.Unlock()
	if !stamped {
		t.Fatal("no stamp was kept for the pane")
	}
	setAgentState(t, c, "work", b, "none", "", "")
	eventually(t, "the stamp goes when the agent leaves", 2*time.Second, func() bool {
		d.queue.mu.Lock()
		defer d.queue.mu.Unlock()
		_, ok := d.queue.typed[b]
		return !ok && d.queue.stamped.Load() == 0
	})
}

// TestQueueStampIsTheSubmitTime: an agent quick enough to go working and back
// to done before the prompt gate returns has reached a rest after the entry
// was typed, and the next entry is typed at it.
func TestQueueStampIsTheSubmitTime(t *testing.T) {
	d, _, sess, c, _, b := queueFixture(t)
	if reg := d.agentMatcher.registry; reg == nil || !reg.CanProveWorking("claude-code") {
		t.Skip("the registry has no claude-code rules that show working")
	}
	if _, _, err := sess.ApplyAgentReport(b, AgentReport{State: AgentStateIdle, Harness: "claude-code"}); err != nil {
		t.Fatal(err)
	}
	pty, err := d.resolvePTYForTarget(sess, b)
	if err != nil {
		t.Fatal(err)
	}
	agentInPane(t, d, sess, b, "claude", "printf '"+proofBox+"\\r\\n❯\\r\\n"+proofBox+"\\r\\n'\nfor n in 7 8; do read -r line; echo fast-$n; done\nsleep 30\n")
	turned := make(chan struct{})
	var workingAt int64
	go func() {
		defer close(turned)
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Contains(pty.CaptureContent(true, false), "fast-7") {
				_, _, _ = sess.ApplyAgentReport(b, AgentReport{State: AgentStateWorking, Harness: "claude-code"})
				w, _ := findWindowState(sess.GetState(), b)
				workingAt = w.AgentStateAt
				_, _, _ = sess.ApplyAgentReport(b, AgentReport{State: AgentStateDone, Harness: "claude-code"})
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "echo fast-$((3+4))"}))
	result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "echo fast-$((4+4))"}))
	<-turned
	if workingAt == 0 {
		t.Fatal("the first entry never ran")
	}
	eventually(t, "the first entry is stamped", 5*time.Second, func() bool {
		d.queue.mu.Lock()
		defer d.queue.mu.Unlock()
		return d.queue.typed[b].at != 0
	})
	d.queue.mu.Lock()
	stamp := d.queue.typed[b].at
	d.queue.mu.Unlock()
	if stamp >= workingAt {
		t.Fatalf("the stamp %d is not before the working report at %d: it is not the submit time", stamp, workingAt)
	}
	eventually(t, "the second entry is typed at the rest the fast turn reached", 5*time.Second, func() bool { return paneShows(t, d, sess, b, "fast-8") })
}

// TestQueueRechecksNeedsInputRightBeforeTyping: a pane that reaches
// needs_input after the look found it at rest, and before the entry is typed,
// is not typed into, and the entry waits.
func TestQueueRechecksNeedsInputRightBeforeTyping(t *testing.T) {
	d, _, sess, c, _, b := queueFixture(t)
	setAgentState(t, c, "work", b, "idle", "", "")
	var once sync.Once
	d.queue.beforeType = func(window string) {
		once.Do(func() {
			if _, _, err := sess.ApplyAgentReport(window, AgentReport{State: AgentStateNeedsInput, Kind: "question", Message: "pick one"}); err != nil {
				t.Error(err)
			}
		})
	}
	result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "echo blocked-entry"}))
	eventually(t, "the look reaches the pane", 3*time.Second, func() bool {
		w, _ := findWindowState(sess.GetState(), b)
		return w.AgentState == AgentStateNeedsInput
	})
	time.Sleep(400 * time.Millisecond)
	if paneShows(t, d, sess, b, "blocked-entry") {
		t.Fatal("a queued entry was typed into a pane on needs_input")
	}
	if got := queuedEntries(t, c, b); len(got) != 1 || got[0]["state"] != queueWaiting {
		t.Fatalf("list-queued = %v, want the entry waiting again", got)
	}
}

// TestCancelQueuedUnnamedLinks: two linked machines that gave no name share
// the empty peer, and neither may drop what the other queued. Each drops its
// own.
func TestCancelQueuedUnnamedLinks(t *testing.T) {
	d, _, _, c, _, b := queueFixture(t)
	setAgentState(t, c, "work", b, "working", "", "")
	one := &connState{clientID: "link-one", viaLink: true, done: make(chan struct{})}
	two := &connState{clientID: "link-two", viaLink: true, done: make(chan struct{})}
	queue := func(cs *connState, text string) string {
		res, verr := d.verbQueuePrompt(cs, mustJSON(map[string]any{"session": "work", "window": b, "text": text}))
		if verr != nil {
			t.Fatalf("queue-prompt over a link: %v", verr.Message)
		}
		return res.(map[string]any)["id"].(string)
	}
	idOne := queue(one, "from link one")
	idTwo := queue(two, "from link two")
	if _, verr := d.verbCancelQueued(two, mustJSON(map[string]any{"session": "work", "id": idOne})); verr == nil || verr.Code != ErrVerbForbidden {
		t.Fatalf("an unnamed link dropping another unnamed link's entry = %v, want forbidden", verr)
	}
	res, verr := d.verbCancelQueued(two, mustJSON(map[string]any{"session": "work", "window": b, "all": true}))
	if verr != nil {
		t.Fatal(verr.Message)
	}
	if ids := res.(map[string]any)["cancelled"].([]string); len(ids) != 1 || ids[0] != idTwo {
		t.Fatalf("an unnamed link's cancel all = %v, want only its own entry", ids)
	}
	if _, verr := d.verbCancelQueued(one, mustJSON(map[string]any{"session": "work", "id": idOne})); verr != nil {
		t.Fatalf("an unnamed link dropping its own entry: %v", verr.Message)
	}

	named := &connState{clientID: "link-three", viaLink: true, linkPeer: "laptop", done: make(chan struct{})}
	again := &connState{clientID: "link-four", viaLink: true, linkPeer: "laptop", done: make(chan struct{})}
	id := queue(named, "from laptop")
	if _, verr := d.verbCancelQueued(again, mustJSON(map[string]any{"session": "work", "id": id})); verr != nil {
		t.Fatalf("laptop dropping its own entry after reconnecting: %v", verr.Message)
	}
}

// TestQueueRefusesAForwardedPane: a call a pane on another machine forwards
// through its report channel is refused by both writing verbs, rather than
// passing for the person's shell.
func TestQueueRefusesAForwardedPane(t *testing.T) {
	d, _, _, c, _, b := queueFixture(t)
	setAgentState(t, c, "work", b, "working", "", "")
	byShell := result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "from a shell"}))
	hosted := &connState{clientID: "hosted:box", paneOnly: true, done: make(chan struct{})}
	if _, verr := d.verbQueuePrompt(hosted, mustJSON(map[string]any{"session": "work", "window": b, "text": "x"})); verr == nil || verr.Code != ErrVerbForbidden {
		t.Fatalf("queue-prompt from a forwarded pane = %v, want forbidden", verr)
	}
	if _, verr := d.verbCancelQueued(hosted, mustJSON(map[string]any{"session": "work", "id": byShell["id"]})); verr == nil || verr.Code != ErrVerbForbidden {
		t.Fatalf("cancel-queued from a forwarded pane = %v, want forbidden", verr)
	}
	if got := queuedEntries(t, c, b); len(got) != 1 {
		t.Fatalf("list-queued = %v, want the shell's entry still there", got)
	}
}

// TestQueueAgentLeavingMidTypeLeavesNoStamp: an agent that leaves the pane
// while an entry is being typed drops the queue, and the delivery that
// finishes afterwards records no stamp, as for a pane that closes or a
// session that ends while the gate waits.
func TestQueueAgentLeavingMidTypeLeavesNoStamp(t *testing.T) {
	d, _, sess, c, _, b := queueFixture(t)
	setAgentState(t, c, "work", b, "idle", "", "")
	var once sync.Once
	d.queue.beforeType = func(window string) {
		once.Do(func() {
			if _, _, err := sess.ApplyAgentReport(window, AgentReport{State: AgentStateNone}); err != nil {
				t.Error(err)
			}
		})
	}
	result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "echo left-$((20+1))"}))
	eventually(t, "the entry is typed", 5*time.Second, func() bool { return paneShows(t, d, sess, b, "left-21") })
	eventually(t, "the delivery finishes", 5*time.Second, func() bool {
		d.queue.mu.Lock()
		defer d.queue.mu.Unlock()
		pq := d.queue.panes[b]
		return pq == nil || !pq.delivering
	})
	d.queue.mu.Lock()
	_, stamped := d.queue.typed[b]
	d.queue.mu.Unlock()
	if stamped || d.queue.stamped.Load() != 0 {
		t.Fatal("a delivery that finished after the agent left stamped the pane")
	}
	if n := d.queue.count(b); n != 0 {
		t.Fatalf("the queue holds %d after the agent left", n)
	}
}

const queueClaudeModal = "printf '\\033[2J\\033[H Select model\\r\\n ❯ 1. Opus 5.5\\r\\n   2. Sonnet 5.5\\r\\n Enter to confirm · Esc to exit\\r\\n'\n"

func queueHeldBy(d *Daemon, sess *Session, window string) string {
	why, _ := d.agentInput(sess, window, inputQueued)
	return why
}

func startQueueClaudeStandIn(t *testing.T, body string) (*Daemon, *Session, *verbConn, string, *PTY, string) {
	t.Helper()
	d, _, sess, c, _, b := queueFixture(t)
	d.queue.quiet = 50 * time.Millisecond
	d.promptStallOverride = 200 * time.Millisecond
	d.queue.log = &messageLog{}
	got := filepath.Join(t.TempDir(), "got")
	script := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(script, []byte("out=$1\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sess.ApplyAgentReport(b, AgentReport{State: AgentStateDone, Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
		t.Fatal(err)
	}
	runAgentInPane(t, d, sess, b, "claude", script, got)
	pty, err := d.resolvePTYForTarget(sess, b)
	if err != nil {
		t.Fatal(err)
	}
	target, _ := findWindowState(sess.GetState(), b)
	eventually(t, "the stand-in takes bracketed paste", 5*time.Second, func() bool {
		info, running := d.foregroundResolver(sess)(target.PTYID)
		return running && !info.atShell() && strings.Contains(strings.Join(info.argv, " "), script) && pty.BracketedPasteOn()
	})
	return d, sess, c, b, pty, got
}

// TestQueueWaitsWhilePromptBoxIsMissing: once Claude Code's prompt box has
// appeared, a modal such as /model that replaces it makes readBox report
// Known=false. A queued prompt must wait without being pasted or sent Enter,
// must not mark draft_held, and must be typed once the empty prompt box
// returns.
//
// Negative control: with the Form and !box.Known cases cut from agentInput, the
// modal receives the pasted prompt.
func TestQueueWaitsWhilePromptBoxIsMissing(t *testing.T) {
	openModal := filepath.Join(t.TempDir(), "open-modal")
	closeModal := filepath.Join(t.TempDir(), "close-modal")
	body := "stty raw -echo\n" + proofClaudeBox +
		"(while [ ! -e " + openModal + " ]; do sleep 0.02; done\n" + queueClaudeModal +
		"while [ ! -e " + closeModal + " ]; do sleep 0.02; done\n" + proofClaudeBox + ") &\ncat > \"$out\"\n"
	d, sess, c, b, pty, got := startQueueClaudeStandIn(t, body)

	eventually(t, "the prompt box is seen first", 5*time.Second, func() bool {
		return queueHeldBy(d, sess, b) == "" && pty.hasSeenBox("claude-code")
	})

	if err := os.WriteFile(openModal, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the modal hides the prompt box", 5*time.Second, func() bool {
		return queueHeldBy(d, sess, b) != ""
	})

	result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "apply peek-prompt setting"}))
	time.Sleep(400 * time.Millisecond)

	if data, _ := os.ReadFile(got); len(data) != 0 {
		t.Fatalf("the modal received queued input: %q", string(data))
	}
	if entries := queuedEntries(t, c, b); len(entries) != 1 || entries[0]["state"] != queueWaiting {
		t.Fatalf("list-queued = %v, want 1 waiting entry", entries)
	}
	if st := result(t, callP(c, t, "get-agent-state", map[string]any{"session": "work", "window": b})); st["draft_held"] != false {
		t.Fatalf("draft_held = %v, want false while a modal hides the prompt box", st["draft_held"])
	}

	if err := os.WriteFile(closeModal, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the queued prompt is typed once the prompt box returns", 5*time.Second, func() bool {
		data, _ := os.ReadFile(got)
		s := string(data)
		return strings.Contains(s, "apply peek-prompt setting") && strings.HasSuffix(s, "\r")
	})
}

// TestQueueRechecksMissingBoxRightBeforeTyping: if a modal replaces the prompt
// box after the queue chose the entry and before typeQueued pastes, no
// bytes are typed and the entry waits until the empty prompt box returns.
//
// Negative control: with the Form and !box.Known cases cut from agentInput, the
// modal receives the pasted prompt.
func TestQueueRechecksMissingBoxRightBeforeTyping(t *testing.T) {
	openModal := filepath.Join(t.TempDir(), "open-modal")
	closeModal := filepath.Join(t.TempDir(), "close-modal")
	body := "stty raw -echo\n" + proofClaudeBox +
		"(while [ ! -e " + openModal + " ]; do sleep 0.02; done\n" + queueClaudeModal +
		"while [ ! -e " + closeModal + " ]; do sleep 0.02; done\n" + proofClaudeBox + ") &\ncat > \"$out\"\n"
	d, sess, c, b, _, got := startQueueClaudeStandIn(t, body)

	eventually(t, "the empty prompt box is visible", 5*time.Second, func() bool {
		return queueHeldBy(d, sess, b) == ""
	})

	var once sync.Once
	d.queue.beforeType = func(window string) {
		once.Do(func() {
			if err := os.WriteFile(openModal, nil, 0o600); err != nil {
				t.Error(err)
				return
			}
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if queueHeldBy(d, sess, window) != "" {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Error("the modal never hid the prompt box in beforeType")
		})
	}

	result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "recheck-modal-entry"}))
	eventually(t, "beforeType opened the modal", 5*time.Second, func() bool {
		_, err := os.Stat(openModal)
		return err == nil
	})
	time.Sleep(300 * time.Millisecond)
	if data, _ := os.ReadFile(got); len(data) != 0 {
		t.Fatalf("the modal received queued input: %q", string(data))
	}
	if entries := queuedEntries(t, c, b); len(entries) != 1 || entries[0]["state"] != queueWaiting {
		t.Fatalf("list-queued = %v, want 1 waiting entry", entries)
	}

	if err := os.WriteFile(closeModal, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the queued prompt is typed after the modal closes", 5*time.Second, func() bool {
		data, _ := os.ReadFile(got)
		s := string(data)
		return strings.Contains(s, "recheck-modal-entry") && strings.HasSuffix(s, "\r")
	})
}

// TestQueueWithholdsEnterWhenInterruptedDuringPaste: if the person presses a
// key or a modal hides the prompt box after the queued prompt is pasted and
// before Enter, Enter is withheld and the entry stalls instead of submitting
// into the modal or keystroke. Without interruption, an empty box takes the
// prompt and Enter.
//
// Negative control: with mailProofLost returning "", both interrupted subtests
// receive Enter.
func TestQueueWithholdsEnterWhenInterruptedDuringPaste(t *testing.T) {
	t.Run("human key during paste", func(t *testing.T) {
		d, sess, c, b, pty, got := startQueueClaudeStandIn(t, proofClaudeBox+proofReadLine)
		eventually(t, "the empty prompt box is visible", 5*time.Second, func() bool {
			return queueHeldBy(d, sess, b) == ""
		})
		var once sync.Once
		d.queue.beforeType = func(string) {
			once.Do(func() {
				go func() {
					time.Sleep(40 * time.Millisecond)
					pty.noteHumanKey([]byte("x"))
				}()
			})
		}
		result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "key-interrupted"}))
		eventually(t, "the entry stalls without Enter", 5*time.Second, func() bool {
			entries := queuedEntries(t, c, b)
			return len(entries) == 1 && entries[0]["state"] == queueStalled
		})
		if data, _ := os.ReadFile(got); strings.Contains(string(data), "\r") {
			t.Fatalf("Enter was sent after a human key during paste: %q", string(data))
		}
	})

	t.Run("modal opens during paste", func(t *testing.T) {
		body := "stty raw -echo\n" + proofClaudeBox +
			"IFS= read -r -d '~' line; IFS= read -r -d '~' line\n" + queueClaudeModal +
			"dd bs=1 count=1 of=\"$out\" 2>/dev/null; sleep 60\n"
		d, sess, c, b, _, got := startQueueClaudeStandIn(t, body)
		eventually(t, "the empty prompt box is visible", 5*time.Second, func() bool {
			return queueHeldBy(d, sess, b) == ""
		})
		result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "modal-interrupted"}))
		eventually(t, "the entry stalls without Enter", 5*time.Second, func() bool {
			entries := queuedEntries(t, c, b)
			return len(entries) == 1 && entries[0]["state"] == queueStalled
		})
		if data, _ := os.ReadFile(got); len(data) != 0 {
			t.Fatalf("the modal received Enter after opening during paste: %q", string(data))
		}
	})

	t.Run("empty box without interruption", func(t *testing.T) {
		d, sess, c, b, _, got := startQueueClaudeStandIn(t, proofClaudeBox+proofReadLine)
		eventually(t, "the empty prompt box is visible", 5*time.Second, func() bool {
			return queueHeldBy(d, sess, b) == ""
		})
		result(t, callP(c, t, "queue-prompt", map[string]any{"session": "work", "window": b, "text": "clean-queued"}))
		eventually(t, "the empty box takes the prompt and Enter", 5*time.Second, func() bool {
			data, _ := os.ReadFile(got)
			s := string(data)
			return strings.Contains(s, "clean-queued") && strings.HasSuffix(s, "\r")
		})
	})
}

func TestQueueKeepsAPromptFromAMovedSender(t *testing.T) {
	d, _, work, c, sender, worker := queueFixture(t)
	if _, err := work.AddDaemonWindow("spare", nil); err != nil {
		t.Fatal(err)
	}
	review := makeSessionWithWindow(t, d, "review")
	leads := makeSessionWithWindow(t, d, "leads")
	setAgentState(t, c, "work", worker, "working", "", "")
	target, ok := findWindowStatePtr(work.GetState(), worker)
	if !ok {
		t.Fatal("the worker is missing")
	}
	entry := &queueEntry{text: "check", by: sender, origin: queueOrigin{kind: "pane", window: sender, session: work.Name()}}
	ticket, verr := d.queuePrompt(work, target, entry)
	if verr != nil {
		t.Fatal(verr)
	}
	if _, err := d.moveWindowToSession(work, leads, sender, 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := d.moveWindowToSession(work, review, worker, 1, false); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		state, _ := d.queue.entryOf(worker, ticket.ID)
		if state != queueWaiting {
			t.Fatalf("the pending entry %s has state %q", ticket.ID, state)
		}
	}
	check()
	if err := d.manager.DeleteSession("work"); err != nil {
		t.Fatal(err)
	}
	check()
	makeSessionWithWindow(t, d, "work")
	check()
	if err := d.manager.DeleteSession("leads"); err != nil {
		t.Fatal(err)
	}
	if d.queue.count(worker) != 0 {
		t.Fatal("the prompt remains after its sender has gone")
	}
}
