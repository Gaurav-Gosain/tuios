package phone

import (
	"testing"
	"testing/synctest"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestConversationCanCloseWithAFullCallbackQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newSendRig(t, nil).a
		c := a.talkOf(sendTo)
		c.conv.Take(appui.Page{Cursor: "1", Entries: []appui.Entry{{ID: "1", Kind: "text", Role: "user", Text: "Make a list"}}})
		var posted []func()
		post := func(f func()) { posted = append(posted, f) }
		a.post.Store(&post)
		ran := 0
		for range cap(a.pending) {
			a.later(func() { ran++ })
		}
		returned := false
		go func() { a.readOn(c, talkNeed{gated: true}); returned = true }()
		synctest.Wait()
		if !returned {
			t.Error("The conversation waits for a free callback slot on the screen thread.")
			(<-a.pending)()
			synctest.Wait()
		}
		for _, fn := range posted {
			fn()
		}
		if c.conv.Loaded() || c.why == nil || ran != cap(a.pending) {
			t.Error("The app did not close the conversation and run all callbacks.")
		}
	})
}
func TestQuestionCleanupNeedsNoCallbackSlot(t *testing.T) {
	a := newSendRig(t, nil).a
	showing := ui.NewSignal(true)
	var posted []func()
	post := func(f func()) { posted = append(posted, f) }
	a.post.Store(&post)
	tt := ui.NewTester(func() {
		ui.Show(showing.Get, func() {
			q := a.asked(func() rowNow { return rowNow{} })
			q.arm = "first"
			a.risk = q.arm
			ui.Text("First")
		})
	}, 320, 568)
	defer tt.Close()
	tt.Frame()
	if a.risk != "first" {
		t.Fatal("The question did not open.")
	}
	showing.Set(false)
	tt.Frame()
	tt.Frame()
	n := len(a.pending)
	for _, fn := range posted {
		fn()
	}
	if n != 0 || a.risk != "" {
		t.Errorf("Closing one question left %d callbacks and confirmation %q.", n, a.risk)
	}
}
