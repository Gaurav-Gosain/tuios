package phone

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"reflect"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestHomeOutboxAfterPaneCloses(t *testing.T) {
	const text = "Check the violet branch 6241."
	r := newSendRig(t, nil)
	r.b.set(func(m *Machine) { m.Status.State = dc.TransportDown })
	id := r.add(text)
	r.a.step()
	if r.b.tries() != 0 {
		t.Fatal("sent offline")
	}
	var copied string
	h := Hooks{Kept: func(key string) []byte {
		if key == keptUnsent {
			return r.kept
		}
		return nil
	}, Copy: func(s string) { copied = s }}
	app := newTalk(t, 0, 402, 874, h, func(b *talkBack) {
		b.m.State.Agents = b.m.State.Agents[1:]
		b.m.State.Agents[0].Name = sendTo.Title
		b.noSend = &dc.VerbCallError{Code: "window_not_found"}
	})
	app.until("the machine refuses the closed pane", func() bool {
		list := app.a.out.all()
		return len(list) == 1 && list[0].ID == id && list[0].State == sendRefused && list[0].Text == text
	})
	app.settle()
	t.Logf("kept %s for %s after restart, Home shows %q", id, sendTo.Window, app.Texts())
	app.localTap("Outbox, 1 message")
	if _, ok := app.AccessNamed("Open conversation: " + text); ok {
		t.Fatal("opened a namesake")
	}
	app.localTap("Copy: " + text)
	if copied != text {
		t.Fatalf("copied %q", copied)
	}
}

func localMessage(id string) Unsent {
	return Unsent{ID: id, Text: id, Machine: readerAt.Machine, Session: readerAt.Session, Window: readerAt.Window, Title: readerAt.Title, Harness: readerAt.Harness, State: sendRefused}
}

func (r *talkRig) localTap(name string) {
	r.t.Helper()
	check := func() {
		r.b.mu.Lock()
		defer r.b.mu.Unlock()
		sends := 0
		for _, call := range r.b.calls {
			if strings.HasPrefix(call, "queue ") || strings.HasPrefix(call, "send-now ") || strings.HasPrefix(call, "mail ") {
				sends++
			}
		}
		if sends != 0 {
			r.t.Fatalf("%s: %d sends", name, sends)
		}
	}
	check()
	if item, ok := r.AccessNamed(name); ok && (item.Bounds.H < 44 || item.Bounds.W < 44) {
		r.t.Fatalf("%s at %v", name, item.Bounds)
	}
	if name == "Back" {
		if !r.Back() {
			r.t.Fatal("Back did nothing")
		}
		r.settle()
	} else {
		r.tap(name)
	}
	check()
}

func TestHomeOutboxEditAndBack(t *testing.T) {
	for _, width := range []float32{402, 1376} {
		r := newTalk(t, 2, width, 874, Hooks{})
		for _, id := range []string{"one", "two"} {
			if err := r.a.out.add(localMessage(id)); err != nil {
				t.Fatal(err)
			}
		}
		d := r.a.draft(talkDraft + readerAt.key())
		d.Set("draft")
		r.a.Redraw()
		r.settle()
		r.localTap("Outbox, 2 messages")
		r.localTap("Open conversation: one")
		if !r.talk().waits.Peek() {
			t.Fatal("the list did not open")
		}
		r.localTap("Back")
		if r.talk().waits.Peek() {
			t.Fatal("Back left the list open")
		}
		r.localTap("Back")
		r.localTap("Open conversation: two")
		r.localTap("Edit: two")
		if d.Peek() != "two\ndraft" || !r.a.out.has("one") || r.a.out.has("two") {
			t.Fatalf("draft %q, messages %v", d.Peek(), r.a.out.all())
		}
		r.localTap("Back")
		r.localTap("Back")
		if _, ok := r.AccessNamed("Outbox, 1 message"); !ok {
			t.Fatalf("Home: %q", r.Texts())
		}
	}
}

func TestHomeOutboxKeepsAttachments(t *testing.T) {
	h := new(keptFiles).hooks()
	var copied string
	h.Copy = func(s string) { copied = s }
	a := New(&talkBack{}, h, Settings{})
	u := localMessage("file")
	u.State = sendGoing
	u.Text = strings.Repeat("The next line.\n", 200) + "End."
	u.Files = []sentFile{{Name: "report.md", Path: "report.md"}, {Name: "index.txt", Path: "index.txt"}}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	u.Images = [][]byte{picture.Bytes()}
	other := localMessage("other")
	other.Machine = "lab"
	other.State = sendWaits
	draft := localMessage("draft")
	draft.State = sendDraft
	for _, v := range []Unsent{u, other, draft} {
		if err := a.out.add(v); err != nil {
			t.Fatal(err)
		}
	}
	down := func(b *talkBack) { b.m.Status.State = dc.TransportDown; b.m.State.Up = false }
	r := newTalk(t, 0, 402, 874, h, down)
	r.localTap("Outbox, 2 messages")
	r.lacks("draft", "Open conversation: other")
	for _, s := range []string{"report.md\nindex.txt", "1 picture", "web · lab", "web · devbox", "Delivery unconfirmed. Check before you send it again.", "Not sent. lab is not paired with this device."} {
		if !r.HasText(s) {
			t.Fatalf("missing %s in %q", s, r.Texts())
		}
	}
	r.localTap("Copy: " + oneLine(u.Text, 80))
	if copied != u.Text {
		t.Fatal("the copy differs")
	}
	r.localTap("Read more")
	if !r.HasText(u.Text) {
		t.Fatal("cannot read the full text")
	}
	r.localTap("Back")
	u.State = sendUnsure
	if !reflect.DeepEqual(r.a.out.records(), []Unsent{u, other, draft}) {
		t.Fatal("navigation changed the saved records")
	}
	r.localTap("Outbox, 2 messages")
	drop := "Delete: " + oneLine(u.Text, 80)
	r.localTap(drop)
	if r.a.out.has(u.ID) || !r.a.out.has(other.ID) {
		t.Fatal("wrong message deleted")
	}
	r.localTap("Undo")
	r.until("undo", func() bool { return r.a.out.has(u.ID) })
	if !reflect.DeepEqual(r.a.out.records(), []Unsent{other, draft, u}) {
		t.Fatal("Undo changed an attachment or draft")
	}
	r.settle()
	r.localTap(drop)
	again := newTalk(t, 0, 402, 874, h, down)
	if !reflect.DeepEqual(again.a.out.records(), []Unsent{other, draft}) {
		t.Fatal("restart restored a deleted message or lost a draft")
	}
}

func TestHomeOutboxStorageFailure(t *testing.T) {
	r := newTalk(t, 0, 402, 874, Hooks{})
	if err := r.a.out.add(localMessage("keep")); err != nil {
		t.Fatal(err)
	}
	r.a.out.keep = func([]byte) error { return errors.New("full") }
	r.a.Redraw()
	r.settle()
	r.localTap("Outbox, 1 message")
	r.localTap("Delete: keep")
	if !r.a.out.has("keep") || !r.HasText(notKept) {
		t.Fatalf("failed delete: %q", r.Texts())
	}
	r.lacks("Undo")
}

func TestHomeOutboxChangesDuringTap(t *testing.T) {
	for _, action := range []string{"Open conversation", "Copy", "Delete", "replace agent"} {
		t.Run(action, func(t *testing.T) {
			copied := ""
			r := newTalk(t, 0, 402, 874, Hooks{Copy: func(s string) { copied = s }}, func(b *talkBack) { b.m.State.Agents[0].AgentSessionID = "original" })
			u := localMessage("first")
			u.Talk = "original"
			if err := r.a.out.add(u); err != nil {
				t.Fatal(err)
			}
			if err := r.a.out.add(localMessage("second")); err != nil {
				t.Fatal(err)
			}
			r.a.Redraw()
			r.settle()
			r.localTap("Outbox, 2 messages")
			label := action + ": first"
			if action == "replace agent" {
				label = "Open conversation: first"
			}
			el, ok := r.AccessNamed(label)
			if !ok {
				t.Fatal(label)
			}
			p := ui.Point{X: el.Bounds.X + el.Bounds.W/2, Y: el.Bounds.Y + el.Bounds.H/2}
			r.FingerDown(p)
			if action == "replace agent" {
				r.b.set(func(m *Machine) {
					m.State.Agents = append([]dc.Agent(nil), m.State.Agents...)
					m.State.Agents[0].AgentSessionID = "different"
				})
			} else {
				r.a.out.sent(u.ID)
			}
			r.FingerUp(p)
			r.a.Redraw()
			r.settle()
			r.lacks("Undo", "Open conversation: first")
			if top, _ := r.a.peekTop(); top.Kind != routeOutbox || copied != "" || !r.a.out.has("second") || r.a.out.has("first") != (action == "replace agent") {
				t.Fatalf("stale action: %q", r.Texts())
			}
		})
	}
}

func TestHomeOutboxNamesakes(t *testing.T) {
	r := newTalk(t, 0, 402, 874, Hooks{}, func(b *talkBack) { b.m.State.Agents[1].Name = readerAt.Title })
	for _, id := range []string{"w1", "w2"} {
		u := localMessage(id)
		u.Window = id
		if err := r.a.out.add(u); err != nil {
			t.Fatal(err)
		}
	}
	r.a.Redraw()
	r.settle()
	r.localTap("Outbox, 2 messages")
	if !r.HasText("web · devbox · w1") || !r.HasText("web · devbox · w2") {
		t.Fatalf("destinations: %q", r.Texts())
	}
	r.localTap("Open conversation: w2")
	if top, _ := r.a.peekTop(); top.Window != "w2" || !r.HasText("w2") {
		t.Fatalf("wrong conversation: %q", r.Texts())
	}
}
