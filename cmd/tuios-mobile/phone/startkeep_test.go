package phone

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestCardStartsOnItsMachine: the agent of a card starts on the machine of the
// card, or not at all.
func TestCardStartsOnItsMachine(t *testing.T) {
	r := newSendRig(t, nil)
	a := r.a
	ready := appui.StartChoices{Folders: []string{"/lab/web"}, Agents: []appui.AgentProgram{{Harness: "codex", Command: "codex", SignedIn: "yes", Installed: true}}}
	a.snap.Machines = append(a.snap.Machines, Machine{Name: "lab", Status: dc.TransportStatus{State: dc.TransportUp}, State: appui.State{Sessions: []dc.SessionRow{{Name: "web", Cwd: "/lab/web"}}}})
	a.form.offers["lab"], a.form.offers["devbox"] = &offer{at: r.now, StartChoices: ready}, &offer{at: r.now, StartChoices: ready}
	a.form.card = &appui.Card{Machine: "devbox", Task: dc.Task{Session: "web", ID: "t1", Title: "devbox work"}}
	for _, at := range []place{{"devbox", "/devbox/web"}, {"devbox", ""}, {"lab", "/lab/web"}} {
		for _, st := range []dc.TransportState{dc.TransportDown, dc.TransportConnecting, dc.TransportUp} {
			a.snap.Machines[0].Status.State, a.form.at = st, at
			v := a.newViewNow()
			if machine, _, _ := a.chosen(); machine != "devbox" || v.ready != (st == dc.TransportUp) {
				t.Errorf("%+v while devbox is %s: starts on %s, ready %v", at, st, machine, v.ready)
			}
			if len(v.others) > 0 {
				t.Errorf("a card of devbox offers %+v", v.others)
			}
		}
	}
}

// TestFailedUndoKeepsTheMessage: an undo that cannot stop the agent leaves the
// first message as it was, and one that works takes it back.
func TestFailedUndoKeepsTheMessage(t *testing.T) {
	r := newSendRig(t, nil)
	to := sendTo
	to.Window = "w9"
	log := &startLog{place: place{Machine: to.Machine}, started: appui.StartedAgent{Session: to.Session, Window: to.Window}}
	id, err := r.a.send(to, message{Text: "work", Starts: true})
	if err != nil {
		t.Fatal(err)
	}
	r.b.call = func(string, any) error {
		if !r.a.out.has(id) {
			t.Error("the message left the device before the agent stopped")
		}
		return errors.New("offline")
	}
	if r.a.undoStart(to, log, appui.NewAgent{Text: "work"}, id) == nil {
		t.Fatal("the undo worked")
	}
	if u := r.a.out.all(); len(u) != 1 || u[0].Text != "work" || r.a.out.held(id) {
		t.Fatalf("after the failed undo the device has %+v", u)
	}
	r.b.call = func(string, any) error { return nil }
	if err := r.a.undoStart(to, log, appui.NewAgent{Text: "work"}, id); err != nil {
		t.Fatal(err)
	}
	r.until("the text is back in New", func() bool { return r.a.form.text.Peek() == "work" })
	if r.a.out.has(id) {
		t.Error("the message still waits")
	}
}

// TestUndoHoldsTheMessage: while an undo runs, the first message stays on the
// device also when the agent shows.
func TestUndoHoldsTheMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sent := make(chan string, 1)
		r := newSendRig(t, func(q dc.QueuedPrompt) (string, error) { sent <- q.Text; return "q1", nil })
		id, err := r.a.send(sendTo, message{Text: "work", Starts: true})
		if err != nil || !r.a.out.hold(id) {
			t.Fatal(err)
		}
		for range 5 {
			r.a.step()
			synctest.Wait()
		}
		if len(sent) > 0 {
			t.Fatal("the held message went")
		}
		r.a.out.letGo(id)
		r.until("the message goes", func() bool { return len(sent) == 1 })
	})
}

// TestDeletedMessageIsNotGiven: a first message that the person deletes or edits
// did not reach the agent.
func TestDeletedMessageIsNotGiven(t *testing.T) {
	for name, drop := range map[string]func(a *App, to Route, id string){
		"delete": func(a *App, _ Route, id string) { a.dropUnsent(id) },
		"edit":   func(a *App, to Route, id string) { a.editUnsent(a.talkOf(to), id) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newSendRig(t, func(dc.QueuedPrompt) (string, error) { return "q1", nil })
			to := sendTo
			to.Window = "w9"
			steps := func() string {
				var out []string
				for _, s := range r.a.firstSteps(to) {
					out = append(out, s.words)
				}
				return strings.Join(out, ", ")
			}
			r.a.form.logs[to.key()] = &startLog{place: place{Machine: to.Machine}, started: appui.StartedAgent{Session: to.Session, Window: to.Window}, agent: "Claude", message: "work", begun: r.now}
			id, err := r.a.send(to, message{Text: "work", Starts: true})
			if err != nil {
				t.Fatal(err)
			}
			drop(r.a, to, id)
			r.b.m.State.Agents = append(r.b.m.State.Agents, dc.Agent{Session: "web", Window: "w9", Harness: "claude-code"})
			for range 5 {
				r.a.step()
			}
			if got := steps(); got != "Started Claude" {
				t.Fatalf("after the message is gone: %q", got)
			}
			if name == "edit" {
				return
			}
			r.a.runUndo(r.a.noteN)
			r.until("the message goes", func() bool { return strings.Contains(steps(), "Gave it your message") })
		})
	}
}

// TestEditKeepsACopy: Edit puts a message into the box, and the box is on the
// device before the message leaves the list. When the device cannot save, the
// message stays where it is.
func TestEditKeepsACopy(t *testing.T) {
	r := openTalk(t, 5, 393, 852)
	disk, full := map[string]string{}, false
	keep := func(name string, data []byte) error {
		if full && name == keptDrafts {
			return errors.New("no space")
		}
		if name == keptUnsent && !strings.Contains(string(data), "the only copy") && !strings.Contains(disk[keptDrafts], "the only copy") {
			t.Error("the message left the list before the box was on the device")
		}
		disk[name] = string(data)
		return nil
	}
	disk[keptDrafts] = "the only copy"
	r.a.Hooks.Keep = keep
	r.a.out.keep = func(data []byte) error { return keep(keptUnsent, data) }
	u := Unsent{ID: "u1", Machine: "devbox", Session: "web", Window: "w1", Title: "reader", Harness: "claude-code", Text: "the only copy", State: sendRefused}
	if err := r.a.out.add(u); err != nil {
		t.Fatal(err)
	}
	disk[keptDrafts] = ""
	box := r.a.draft(talkDraft + readerAt.key())
	full = true
	r.a.change(func() { r.a.editUnsent(r.talk(), "u1") })
	if !r.a.out.has("u1") || box.Peek() != "" {
		t.Fatalf("with a full device the box has %q", box.Peek())
	}
	full = false
	r.a.change(func() { r.a.editUnsent(r.talk(), "u1") })
	if r.a.out.has("u1") || box.Peek() != "the only copy" || !strings.Contains(disk[keptDrafts], "the only copy") {
		t.Fatalf("the box has %q and the device %q", box.Peek(), disk[keptDrafts])
	}
}

// TestTakeBackNeedsADevice: a message stays in the queue of the machine when the
// device cannot keep its text.
func TestTakeBackNeedsADevice(t *testing.T) {
	r := openTalk(t, 5, 393, 852, atWork, func(b *talkBack) {
		b.queue = []Queued{{ID: "q7", Preview: "then the docs", State: "waiting"}}
	})
	r.until("the queue", func() bool { return r.HasText("1 message waits") })
	r.openQueue()
	r.a.change(func() { r.a.keepText(readerAt, "", "q7", "then the docs, please") })
	r.settle()
	r.a.Hooks.Keep = func(string, []byte) error { return errors.New("no space") }
	r.tap("Edit: then the docs, please")
	r.until("the reason", func() bool { return r.HasText(notKept) })
	if r.b.called("unqueue q7") {
		t.Error("the message left the queue")
	}
}
