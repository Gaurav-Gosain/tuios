package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// TestKeyboardStaysWithTheChatMenu: a finger opens the menu of a conversation
// while a person writes. The message box keeps the keyboard, and the text after
// the menu goes into it.
func TestKeyboardStaysWithTheChatMenu(t *testing.T) {
	r := openTalk(t, 2, 393, 852)
	touch := func(name string) {
		t.Helper()
		i, ok := r.AccessNamed(name)
		if !ok {
			t.Fatalf("no %s: %q", name, r.Texts())
		}
		at := ui.Point{X: i.Bounds.X + i.Bounds.W/2, Y: i.Bounds.Y + i.Bounds.H/2}
		r.FingerDown(at)
		r.Advance(50 * time.Millisecond)
		r.FingerUp(at)
	}
	writes := func() bool { on, _ := r.TextInputActive(); return on }
	touch("Message reader")
	r.settle()
	r.Type("one")
	if !writes() {
		t.Fatal("a touch on the box does not open the keyboard")
	}
	touch("Conversation menu")
	for i := range 40 {
		if !writes() {
			t.Fatalf("the keyboard goes in frame %d of the menu", i)
		}
		r.Advance(16 * time.Millisecond)
	}
	if !r.HasText("Checkpoints") {
		t.Fatalf("no menu: %q", r.Texts())
	}
	r.a.say("reader still works. Press Stop again, or open its terminal.", nil)
	r.settle()
	note, ok := r.AccessByRole(ui.RoleStatus, "")
	last, _ := r.AccessNamed("Messages")
	if !ok || note.Bounds.Y < last.Bounds.Y+last.Bounds.H || note.Bounds.Y+note.Bounds.H > 852 {
		t.Errorf("the notice at %v (%v) is on the menu, whose Messages is at %v", note.Bounds, ok, last.Bounds)
	}
	r.Back()
	r.settle()
	r.Type(" two")
	if r.HasText("Checkpoints") || !r.HasText("one two") {
		t.Fatalf("after the menu: %q", r.Texts())
	}
}
