package session

import (
	"reflect"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

func upgradeWindowRecords(t *testing.T, d *Daemon) {
	t.Helper()
	var out, in handoffDaemon
	d.handoffWindowRecords(&out)
	roundTripJSON(t, out, &in)
	d.childWaits.mu.Lock()
	d.childWaits.waits = nil
	d.childWaits.count.Store(0)
	d.childWaits.mu.Unlock()
	d.protoTurns.mu.Lock()
	d.protoTurns.panes = nil
	d.protoTurns.mu.Unlock()
	d.leadMailMu.Lock()
	d.leadMail = nil
	d.leadMailMu.Unlock()
	d.replyHistory.mu.Lock()
	d.replyHistory.targets, d.replyHistory.order, d.replyHistory.bytes = nil, nil, 0
	d.replyHistory.mu.Unlock()
	d.restoreWindowRecords(in)
}

// TestAnUpgradeDoesNotTellTheLeadTwice: a child waits on a prompt while the
// daemon is upgraded. The lead has the message already, so a look at the same
// prompt sends no second one, and the wait still ends with the prompt.
func TestAnUpgradeDoesNotTellTheLeadTwice(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "two")
	f.let("tools")
	f.d.childWaitLook(f.window)
	f.mailOf(1)
	upgradeWindowRecords(t, f.d)
	if !f.d.childWaits.holds(f.window) {
		t.Error("the wait of the child is gone after the upgrade")
	}
	f.d.childWaitLook(f.window)
	if got := f.leadMail(); len(got) != 1 {
		t.Errorf("%d messages for one prompt: %+v", len(got), got)
	}
}

// TestAnUpgradeEndsAPausedWait: the child went on just before the upgrade, so
// its wait is in the pause before its end. The new daemon ends the wait, and
// the next prompt with the same words reaches the lead.
func TestAnUpgradeEndsAPausedWait(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "two")
	clock := newStepClock(f.d, f.sess)
	f.let("tools")
	f.d.childWaitLook(f.window)
	f.mailOf(1)
	f.d.childWaits.pauseWait(f.window, func(*childPause) {})
	upgradeWindowRecords(t, f.d)
	if f.d.childWaits.holds(f.window) || f.d.childWaits.count.Load() != 1 {
		t.Fatal("the paused wait did not come back paused")
	}
	clock.step(childEndSettle - 3*time.Second)
	time.Sleep(100 * time.Millisecond)
	if f.d.childWaits.count.Load() != 1 {
		t.Fatal("the paused wait ended before its time")
	}
	clock.step(3 * time.Second)
	eventually(t, "the paused wait ends after the upgrade", childEndSettle/2, func() bool { return f.d.childWaits.count.Load() == 0 })
}

// TestAnUpgradeKeepsTheMailThreadOfALead: the messages about the answers of
// one lead stay one thread for the person.
func TestAnUpgradeKeepsTheMailThreadOfALead(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "two")
	f.let("tools")
	result(t, f.answer(f.lead, "approve", f.promptID()))
	f.d.leadMailMu.Lock()
	want := f.d.leadMail[leadThreadKey(f.lead, f.sess.ID)]
	f.d.leadMailMu.Unlock()
	upgradeWindowRecords(t, f.d)
	if got := f.d.leadMail[leadThreadKey(f.lead, f.sess.ID)]; got != want || want == 0 {
		t.Errorf("the thread is %d after the upgrade, want %d", got, want)
	}
}

// TestAnUpgradeKeepsTheAnswersOfAProtocolAgent: an agent that speaks a
// protocol has no file with its conversation, so the daemon holds its answers.
func TestAnUpgradeKeepsTheAnswersOfAProtocolAgent(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "s")
	w := sess.GetState().Windows[0]
	d.markProtocolPane(w.ID, "acp")
	turn := agentproto.TurnRecord{Conversation: "garden", Key: "a", Question: "What blooms?"}
	d.noteProtocolTurn(w.ID, &turn, 0)
	turn.Stop, turn.Answer = agentproto.StopFinished, "Roses."
	d.noteProtocolTurn(w.ID, &turn, 0)
	d.noteProtocolTurn(w.ID, &agentproto.TurnRecord{Conversation: "garden", Key: "b", Question: "What bakes?"}, 0)
	before, now := d.protoTurns.read(w.ID)
	upgradeWindowRecords(t, d)
	if after, then := d.protoTurns.read(w.ID); then != now || !reflect.DeepEqual(after, before) {
		t.Errorf("the turns are %+v in %q after the upgrade, want %+v in %q", after, then, before, now)
	}
	got := readTurns(t, callP(dialVerb(t, sp), t, "read-agent", map[string]any{"session": "s", "window": w.ID, "turn": "a"}))
	if len(got) != 1 || got[0]["answer"] != "Roses." {
		t.Errorf("read-agent gives %v", got)
	}
}

// TestAnUpgradeKeepsTheControlsOfARunningTurn: a protocol turn that runs during
// an upgrade can still be stopped and corrected by its own process after it.
func TestAnUpgradeKeepsTheControlsOfARunningTurn(t *testing.T) {
	d, _ := startTestDaemon(t)
	id := makeSessionWithWindow(t, d, "s").GetState().Windows[0].ID
	d.markProtocolPane(id, "codex")
	d.noteProtocolTurn(id, &agentproto.TurnRecord{Key: "done", Stop: agentproto.StopFinished, Answer: "Yes."}, 41)
	d.noteProtocolTurn(id, &agentproto.TurnRecord{Key: "active", Controls: []string{"stop-turn", "steer-agent"}}, 42)
	upgradeWindowRecords(t, d)
	for _, verb := range []string{"stop-turn", "steer-agent"} {
		if got := d.protoTurns.controlKey(id, 42, verb); got != "active" {
			t.Errorf("%s selects turn %q after the upgrade, want active", verb, got)
		}
	}
	if got := d.protoTurns.controlKey(id, 43, "stop-turn"); got != "" {
		t.Errorf("another process may stop turn %q", got)
	}
}

// TestAnUpgradeKeepsTheRepliesOfThePerson: the person steps back through the
// messages they sent to an agent, with the pictures in them, also after an
// upgrade. The target that was used last is still the last to be dropped.
func TestAnUpgradeKeepsTheRepliesOfThePerson(t *testing.T) {
	d := &Daemon{}
	d.replyHistory.add("a", replyHistoryEntry{At: 1, Parts: []queuePart{{Kind: queuePartText, Text: "fix the header"}, {Kind: queuePartImage, Text: "shot.png", N: 1, Data: []byte{0, 255, 7}}}})
	d.replyHistory.add("a", replyHistoryEntry{At: 2, Parts: []queuePart{{Kind: queuePartText, Text: "now the footer"}}, Dropped: []string{"big.png"}})
	d.replyHistory.add("b", replyHistoryEntry{At: 3, Parts: []queuePart{{Kind: queuePartText, Text: "run the tests"}}})
	d.replyHistory.list("a")
	targets, order, bytes := d.replyHistory.targets, d.replyHistory.order, d.replyHistory.bytes
	upgradeWindowRecords(t, d)
	if h := &d.replyHistory; !reflect.DeepEqual(h.targets, targets) || !reflect.DeepEqual(h.order, order) || h.bytes != bytes {
		t.Errorf("the replies are %+v in order %v with %d bytes after the upgrade, want %+v in order %v with %d", h.targets, h.order, h.bytes, targets, order, bytes)
	}
}

func TestLeadAnswersStayInTheirSessionThread(t *testing.T) {
	d, _ := startTestDaemon(t)
	work, lead, worker := twoWindowSession(t, d, "work")
	review := makeSessionWithWindow(t, d, "review")
	child, ok := findWindowState(work.GetState(), worker)
	if !ok {
		t.Fatal("the child pane is missing")
	}
	record := func(id string) {
		d.recordLeadAnswer(work, &child, lead, harness.Prompt{Message: "Continue?"}, id, "deny", harness.Reply{}, false)
	}
	record("first")
	first := d.agents.unreadFor(work.ID, AgentInboxHuman)
	if len(first) != 1 || first[0].From != lead {
		t.Fatalf("the lead must have one message in work: %+v", first)
	}
	d.leadMailMu.Lock()
	d.leadMail = map[string]uint64{lead: first[0].ID}
	d.leadMailMu.Unlock()
	if _, err := d.moveWindowToSession(work, review, lead, 1, false); err != nil {
		t.Fatal(err)
	}
	record("second")
	if _, err := d.moveWindowToSession(review, work, lead, 1, false); err != nil {
		t.Fatal(err)
	}
	record("third")
	if _, err := d.moveWindowToSession(work, review, lead, 1, false); err != nil {
		t.Fatal(err)
	}
	record("fourth")
	messages := func(sess *Session) []AgentMessage {
		var out []AgentMessage
		for _, m := range d.agents.unreadFor(sess.ID, AgentInboxHuman) {
			if m.From == lead {
				out = append(out, m)
			}
		}
		return out
	}
	if got := messages(review); len(got) != 2 || got[0].ReplyToMissing || got[0].ReplyTo != 0 || got[0].ThreadID != got[0].ID ||
		got[1].ReplyToMissing || got[1].ReplyTo != got[0].ID || got[1].ThreadID != got[0].ThreadID {
		t.Errorf("the answer in review must start a thread: %+v", got)
	}
	if got := messages(work); len(got) != 2 || got[1].ReplyToMissing || got[1].ReplyTo != got[0].ID || got[1].ThreadID != got[0].ThreadID {
		t.Errorf("the third answer must continue the first thread in work: %+v", got)
	}
}
