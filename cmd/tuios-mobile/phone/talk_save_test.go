package phone

import (
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

const saveWarning = "The device cannot save conversations. Free some space and try again."

// A promotion and a session move write before the first callback. Forget
// writes inside a callback, so another producer can refill the freed slot
// while the store is busy. The test bubble detects a blocked send without
// a wall-clock timeout.
func TestTalkSaveFullQueue(t *testing.T) {
	for _, path := range []string{"promotion", "session move", "forget"} {
		t.Run(path, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newSendRig(t, nil)
				a := r.a
				posted := make(chan func(), 2)
				post := func(fn func()) { posted <- fn }
				a.post.Store(&post)
				a.Hooks.Kept = func(string) []byte {
					return []byte(`[
						{"Machine":"other","Session":"docs","Window":"w2","Lines":[{"ID":"1","Role":"user","Text":"docs"}]},
						{"Machine":"devbox","Session":"web","Window":"w1","Lines":[{"ID":"2","Role":"user","Text":"web"}]}
					]`)
				}
				a.loadTalks()
				var ran, writes int
				check := func(i int) func() {
					return func() {
						if ran != i {
							t.Errorf("callback %d ran at %d", i, ran)
						}
						ran++
					}
				}
				entered, filled := make(chan struct{}), make(chan struct{})
				a.Hooks.Keep = func(name string, data []byte) error {
					if name != keptTalks {
						return nil
					}
					writes++
					if path == "forget" {
						close(entered)
						<-filled
					}
					if len(a.pending) != 64 || cap(a.pending) != 64 || ran != 0 {
						t.Fatalf("save with %d of %d slots full and %d callbacks complete", len(a.pending), cap(a.pending), ran)
					}
					var got []savedTalk
					if err := json.Unmarshal(data, &got); err != nil {
						t.Fatal(err)
					}
					switch path {
					case "promotion":
						if len(got) != 2 || got[0].Window != sendTo.Window {
							t.Fatalf("promoted conversations: %+v", got)
						}
					case "session move":
						if len(got) != 2 || got[1].Session != "moved" {
							t.Fatalf("moved conversations: %+v", got)
						}
					case "forget":
						if len(got) != 1 || got[0].Machine != sendTo.Machine {
							t.Fatalf("remaining conversations: %+v", got)
						}
					}
					return errors.New("no space")
				}
				switch path {
				case "promotion":
					a.talkOf(sendTo)
				case "session move":
					r.b.set(func(m *Machine) { m.State.Agents[0].Session = "moved" })
				case "forget":
					a.later(func() { a.forgetTalks("other") })
					go func() {
						<-entered
						a.later(check(63))
						close(filled)
					}()
				}
				for i := range 64 - len(a.pending) {
					a.later(check(i))
				}
				(<-posted)()
				if writes != 1 || ran != 64 || len(a.pending) != 0 || a.reads != 1 {
					t.Fatalf("after one step: %d writes, %d callbacks ran, %d waiting, %d reads", writes, ran, len(a.pending), a.reads)
				}
				if got := a.note.Peek().text; got != saveWarning || a.noteN != 1 {
					t.Fatalf("got %d notices, last %q", a.noteN, got)
				}
			})
		})
	}
}

// Pairing reports success after it moves the conversations. The save
// warning must still show when the callback returns.
func TestTalkSaveNotice(t *testing.T) {
	r := newSendRig(t, nil)
	a := r.a
	disk := &keptFiles{}
	a.Hooks = disk.hooks()
	a.later(func() {
		a.takeTalk(a.talkOf(sendTo), appui.Page{Entries: []appui.Entry{{ID: "1", Role: "user", Kind: "text", Text: "hello"}}}, "", "")
	})
	a.step()
	again := New(r.b, a.Hooks, Settings{})
	if lines := again.talkOf(sendTo).conv.Entries; len(lines) != 1 || lines[0].Text != "hello" || a.noteN != 0 {
		t.Fatalf("saved lines %+v, notice %q", lines, a.note.Peek().text)
	}
	a.Hooks.Keep = func(name string, _ []byte) error {
		if name == keptTalks {
			return errors.New("no space")
		}
		return nil
	}
	a.later(func() { a.paired(a.pair.gen, "", Paired{Was: "devbox", Name: "studio"}, nil) })
	a.step()
	if a.savedTalks[0].Machine != "studio" || a.note.Peek().text != saveWarning {
		t.Fatalf("after pairing: %+v, notice %q", a.savedTalks, a.note.Peek().text)
	}
	n := a.noteN
	a.step()
	if a.noteN != n {
		t.Error("the warning repeated on the next step")
	}
}
