package phone

import (
	"errors"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// The first save stops before replacing the file. Each synctest.Wait lets
// any later write finish, so independent writers finish in reverse order.
type formStore struct {
	release  chan struct{}
	firstErr error
	calls    int
	saved    []byte
}

func blockForm(a *App) *formStore {
	s := &formStore{release: make(chan struct{})}
	a.Hooks.Keep = func(name string, data []byte) error {
		if name != keptNew {
			return nil
		}
		s.calls++
		if s.calls == 1 {
			<-s.release
			if s.firstErr != nil {
				return s.firstErr
			}
		}
		s.saved = data
		return nil
	}
	a.Hooks.Kept = func(string) []byte { return s.saved }
	return s
}

func (s *formStore) finish(t *testing.T, a *App, text, machine string, copy bool) {
	t.Helper()
	synctest.Wait()
	if s.calls != 1 {
		t.Errorf("%d saves entered the store before release, saved %s", s.calls, s.saved)
	}
	close(s.release)
	synctest.Wait()
	got := newFormOf(a.Hooks)
	if s.calls != 2 || got.text.Peek() != text || got.kept.Machine != machine || got.copy.Peek() != copy {
		t.Fatalf("after %d saves, reopened %+v, want text %q on %s, copy %v", s.calls, got.kept, text, machine, copy)
	}
}

func startWithDraft(a *App) {
	n := appui.NewAgent{Text: a.form.text.Peek(), Harness: "claude-code", Folder: "/src/web", Worktree: true}
	log := &startLog{place: place{"devbox", n.Folder}, started: appui.StartedAgent{Session: "web", Window: "w9", Harness: n.Harness}}
	a.started(log, n, nil)
}

func TestNewSavesInOrder(t *testing.T) {
	for name, text := range map[string]string{"edit": "second draft", "clear": "", "start": ""} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newSendRig(t, nil).a
				s := blockForm(a)
				a.form.kept.started(startOn{"laptop", lastStart{Harness: "codex", Folder: "/src/app"}})
				a.form.text.Set("first draft")
				a.keepFormNow()
				synctest.Wait()
				if name == "start" {
					startWithDraft(a)
					if got := a.out.all(); len(got) != 1 || got[0].Text != "first draft" {
						t.Errorf("outbox after start: %+v", got)
					}
					s.finish(t, a, "", "devbox", true)
					return
				}
				a.form.text.Set(text)
				a.keepFormNow()
				s.finish(t, a, text, "laptop", false)
			})
		})
	}
}

func TestNewSavesUndo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSendRig(t, nil)
		r.b.call = func(string, any) error { return nil }
		a := r.a
		s := blockForm(a)
		var due func()
		a.after = func(d time.Duration, fn func()) func() {
			if d == keepAfter {
				due = fn
				return func() { due = nil }
			}
			return func() {}
		}
		a.form.text.Set("write the tests")
		a.keepForm()
		startWithDraft(a)
		synctest.Wait()
		if due != nil || a.form.text.Peek() != "" {
			t.Error("Start did not replace the pending save with a clear")
		}
		a.runUndo(a.noteN)
		synctest.Wait()
		a.step()
		if due == nil || a.form.text.Peek() != "write the tests" || len(a.out.all()) != 0 {
			close(s.release)
			t.Fatal("Undo did not return the message to New")
		}
		due()
		s.finish(t, a, "write the tests", "devbox", true)
	})
}

func TestNewSavesWhileAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newSendRig(t, nil)
		r.b.call = func(string, any) error { return nil }
		a := r.a
		s := blockForm(a)
		s.firstErr = errors.New("no space")
		a.form.kept.started(startOn{"devbox", lastStart{Harness: "codex", Folder: "/src/app"}})
		for i := range 20 {
			a.form.text.Set(strconv.Itoa(i))
			a.keepFormNow()
			synctest.Wait()
		}
		a.form.text.Set("revised draft")
		a.newFor(appui.Card{Machine: "laptop", Task: dc.Task{ID: "t1", Session: "web", Title: "card title"}})
		synctest.Wait()
		a.step()
		a.keepFormNow()
		a.SetAway(true)
		a.step()
		if !a.away.Peek() || a.form.text.Peek() != "card title" {
			t.Error("the app did not go away with the card open")
		}
		s.finish(t, a, "revised draft", "devbox", false)
		a.SetAway(false)
		a.step()
		a.newOpen.Set(false)
		a.endNew()
		a.keepFormNow()
		synctest.Wait()
		if s.calls != 3 || a.form.text.Peek() != "revised draft" || newFormOf(a.Hooks).text.Peek() != "revised draft" {
			t.Fatalf("after closing the card, %d saves, text %q, saved %s", s.calls, a.form.text.Peek(), s.saved)
		}
	})
}
