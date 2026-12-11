package term

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const capturedTwo = `{"content":"$ make\nok build\n$ go test\nFAIL x\nFAIL y\n","command_marks":true,"commands":[
{"cmdline":"make","exit_code":0,"finished":true,"lines":2},
{"cmdline":"go test","exit_code":1,"finished":true,"lines":3}]}`

// The leader and s list the pane's commands, newest first. y copies what
// the selected one printed, Enter pastes the command into the pane, and
// the pane takes the keys again after it.
//
// Ways it can go wrong: the list in the old order, the keys typed into
// the pane behind the dialog, the copy of the wrong command, the pane
// left without the keys.
func TestScrollbackListsCommands(t *testing.T) {
	k := newCopyRig(t)
	k.ps.Hooks.Capture = func(_ string, done func([]byte, error)) { done([]byte(capturedTwo), nil) }
	k.prefix("s")
	if !k.tt.HasText("go test") || !k.tt.HasText("FAIL y") {
		t.Fatalf("the list does not show the newest command first: %q", k.tt.Texts())
	}
	k.tt.Type("y")
	k.tt.Frame()
	if got := k.tt.Clipboard(); got != "FAIL x\nFAIL y" {
		t.Errorf("y copied %q", got)
	}
	k.tt.Type("j")
	k.tt.Key(0, ui.KeyEnter)
	k.tt.Frame()
	if k.p.history.Peek() != nil {
		t.Fatal("Enter did not close the list")
	}
	if !settle(k.tt, func() bool { return strings.Contains(k.l.sent(), "make") }) {
		t.Fatalf("the pane got %q, want the command make pasted", k.l.sent())
	}
	if strings.ContainsAny(k.l.sent(), "yj") {
		t.Errorf("keys of the list typed into the pane: %q", k.l.sent())
	}
	before := k.l.sent()
	k.tt.Type("z")
	settle(k.tt, func() bool { return k.l.sent() == before+"z" })
	if got := k.l.sent(); got != before+"z" {
		t.Errorf("after the list the pane got %q", got)
	}
}
