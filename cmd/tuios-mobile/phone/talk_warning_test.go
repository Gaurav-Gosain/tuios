package phone

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// A worker finishes after the promotion write returns and offers Undo
// while step is still running the older callbacks.
func TestTalkSaveUndo(t *testing.T) {
	for _, tc := range []struct {
		name   string
		old    int
		expire bool
	}{
		{"promotion", 3, false},
		{"expiry", 3, true},
		{"full", 64, false},
		{"full expiry", 64, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newSendRig(t, nil).a
				posted := make(chan func(), 8)
				post := func(fn func()) { posted <- fn }
				a.post.Store(&post)
				var notices []string
				a.after = func(wait time.Duration, fn func()) func() {
					notices = append(notices, a.note.Peek().text)
					timer := time.AfterFunc(wait, func() { a.soon(fn) })
					return func() { timer.Stop() }
				}
				a.savedTalks = []savedTalk{{Machine: "other"}, {Machine: "devbox", Session: "web", Window: "w1"}}
				var writes, ran, undone int
				a.Hooks.Keep = func(key string, _ []byte) error {
					if key != keptTalks {
						return nil
					}
					if cap(a.pending) != 64 || len(a.pending) != tc.old || ran != 0 || a.savedTalks[0].Machine != "devbox" {
						t.Fatal("expected a promotion before the drain")
					}
					writes++
					return errors.New("no space")
				}
				a.talkOf(sendTo)
				a.Toast("Earlier notice")
				for i := 1; i < tc.old; i++ {
					a.later(func() {
						ran++
						if writes != 1 || ran != i || a.note.Peek().text != "Earlier notice" {
							t.Fatalf("old callback %d ran at %d after %d writes with %q", i, ran, writes, a.note.Peek().text)
						}
						if i == 1 {
							offered := make(chan struct{})
							go func() {
								a.offer("Deleted entry", func() error { undone++; return nil })
								close(offered)
							}()
							<-offered
						}
					})
				}
				(<-posted)()
				if ran != tc.old-1 || len(a.pending) != 0 || a.reads != 1 {
					t.Fatalf("one drain ran %d numbered callbacks, %d remain, %d reads", ran, len(a.pending), a.reads)
				}
				want := []string{"Earlier notice", saveWarning, "Deleted entry"}
				if !slices.Equal(notices, want) {
					t.Errorf("notices %q, want %q", notices, want)
				}
				n := a.note.Peek()
				if n.text != "Deleted entry" || n.act != "Undo" || a.noteUndo == nil {
					t.Errorf("after the drain, got %+v, want actionable Undo", n)
				}
				advance := func(d time.Duration) {
					time.Sleep(d)
					synctest.Wait()
					for len(posted) > 0 {
						(<-posted)()
					}
				}
				advance(10*time.Second - time.Nanosecond)
				if got := a.note.Peek(); got != n || got.act != "Undo" {
					t.Errorf("just before ten seconds, got %+v, want Undo", got)
				}
				if tc.expire {
					advance(time.Nanosecond)
					if got := a.note.Peek(); got != (notice{}) || undone != 0 {
						t.Errorf("at ten seconds, got %+v, Undo ran %d times", got, undone)
					}
					return
				}
				a.runUndo(n.n)
				synctest.Wait()
				if undone != 1 {
					t.Fatalf("Undo ran %d times", undone)
				}
				(<-posted)()
				if got := a.note.Peek().text; got != "Undone." {
					t.Errorf("after Undo: %q", got)
				}
			})
		})
	}
}

// Two failures before the drain share a warning. A later save failure
// during pairing must show after the success message in the same callback.
func TestTalkSaveRepeat(t *testing.T) {
	r := newSendRig(t, nil)
	a := r.a
	a.savedTalks = []savedTalk{{Machine: "other"}, {Machine: "devbox", Session: "web", Window: "w1"}}
	writes := 0
	a.Hooks.Keep = func(name string, _ []byte) error {
		if name != keptTalks {
			return nil
		}
		writes++
		return errors.New("no space")
	}
	a.talkOf(sendTo)
	r.b.set(func(m *Machine) { m.State.Agents[0].Session = "moved" })
	a.Toast("Older")
	a.step()
	if writes != 2 || a.noteN != 2 || a.note.Peek().text != saveWarning {
		t.Fatalf("promotion and session move: %d writes, %d notices, last %q", writes, a.noteN, a.note.Peek().text)
	}
	a.later(func() {
		a.paired(a.pair.gen, "", Paired{Was: "devbox", Name: "studio"}, nil)
		if writes != 3 || a.note.Peek().text != "studio is saved." {
			t.Fatalf("pair callback: %d writes, got %q", writes, a.note.Peek().text)
		}
	})
	a.step()
	if a.noteN != 4 || a.note.Peek().text != saveWarning {
		t.Fatalf("after pairing: %d notices, last %q", a.noteN, a.note.Peek().text)
	}
	a.later(func() { a.forgetTalks("other") })
	a.later(func() {
		a.offer("Newer", func() error { return nil })
		a.forgetTalks("studio")
	})
	a.step()
	if writes != 5 || a.noteN != 6 || a.note.Peek().text != "Newer" || a.noteUndo == nil {
		t.Fatalf("a repeat moved the pending warning: %d writes, last %+v", writes, a.note.Peek())
	}
}

func TestTalkSaveForgetPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newSendRig(t, nil).a
		a.B = &artBackend{}
		a.savedTalks = []savedTalk{{Machine: "devbox", Session: "web", Window: "w1"}}
		posted := make(chan func(), 2)
		post := func(fn func()) { posted <- fn }
		a.post.Store(&post)
		entered, filled := make(chan struct{}), make(chan struct{})
		a.Hooks.Keep = func(name string, data []byte) error {
			if name != keptTalks {
				return nil
			}
			close(entered)
			<-filled
			if string(data) != "[]" || len(a.pending) != 64 {
				t.Fatalf("Forget wrote %s with %d pending", data, len(a.pending))
			}
			return errors.New("no space")
		}
		a.askForget("devbox")
		a.dialog.Peek().run("")
		ran := 0
		for range 63 {
			a.later(func() { ran++ })
		}
		go func() {
			<-entered
			a.Toast("Queued during Forget")
			close(filled)
		}()
		(<-posted)()
		if ran != 63 || len(a.pending) != 0 || len(posted) != 1 || a.noteN != 2 || a.note.Peek().text != saveWarning {
			t.Fatalf("after Forget: %d ran, %d pending, %d posted, notice %+v", ran, len(a.pending), len(posted), a.note.Peek())
		}
		(<-posted)()
		if a.reads != 2 || len(posted) != 0 || a.noteN != 2 || a.note.Peek().text != saveWarning {
			t.Fatalf("extra step: %d reads, %d posted, notice %+v", a.reads, len(posted), a.note.Peek())
		}
	})
}
