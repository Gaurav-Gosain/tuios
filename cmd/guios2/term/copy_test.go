package term

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

type copyRig struct {
	r     *keys.Router
	ps    *Panes
	tt    *ui.Tester
	p     *Pane
	l     *fakeLink
	shown []string
}

func newCopyRig(t *testing.T, before ...func(*copyRig)) *copyRig {
	t.Helper()
	loadLib(t)
	k := &copyRig{l: newFakeLink()}
	r := keys.New(nil, keys.Options{Send: func(_ string, b []byte) { k.p.Terminal().Send(b) }})
	k.r = r
	ps := NewPanes(client.Local{NoStart: true}, settings.Default(), r)
	k.ps = ps
	ps.Hooks.Notify = func(s string) { k.shown = append(k.shown, s) }
	ps.Actions(r, func() string { return "p1" })
	k.p = ps.Pane("p1")
	k.p.open = func() (link, error) { return k.l, nil }
	for _, fn := range before {
		fn(k)
	}
	k.tt = ui.NewTester(func() { k.p.View() }, 600, 300)
	k.tt.Frame()
	if !settle(k.tt, func() bool { return k.p.State.Peek() == Live }) {
		t.Fatal("the pane did not attach")
	}
	go k.l.out.Write([]byte("one two three\r\nsee https://tuios.dev/docs now\r\n"))
	if !settle(k.tt, func() bool { return strings.Contains(k.p.Terminal().Text(), "docs now") }) {
		t.Fatal("the pane shows no output")
	}
	t.Cleanup(k.p.Close)
	return k
}

func (k *copyRig) prefix(c string) {
	k.tt.Key(ui.Ctrl, ui.KeyB)
	k.tt.Type(c)
	k.tt.Frame()
}

// The leader and [ start copy mode on the pane. Keys move and select in
// it, y copies the selection, q ends it, and typing goes to the pane
// again.
//
// Ways it can go wrong: copy mode not starting, its keys typed into the
// pane, the copy not on the clipboard, the terminal not taking the keys
// back after q.
func TestCopyModeYanksAndCloses(t *testing.T) {
	k := newCopyRig(t)
	k.prefix("[")
	if !k.p.Copying() {
		t.Fatal("the leader and [ did not start copy mode")
	}
	k.tt.Type("0v$y")
	k.tt.Frame()
	if got := k.tt.Clipboard(); got != "see https://tuios.dev/docs now" {
		t.Errorf("the clipboard has %q", got)
	}
	k.tt.Type("q")
	k.tt.Frame()
	if k.p.Copying() {
		t.Fatal("q did not end copy mode")
	}
	k.tt.Type("z")
	settle(k.tt, func() bool { return k.l.sent() == "z" })
	if got := k.l.sent(); got != "z" {
		t.Errorf("the pane got %q, want only the z typed after copy mode", got)
	}
}

// The leader and F label the link on the pane, and its label copies the
// link. A pane with nothing to label says so and stays as it is.
func TestHintsCopyALink(t *testing.T) {
	k := newCopyRig(t)
	k.prefix("F")
	if !k.p.Copying() {
		t.Fatal("the hints key did not label the pane")
	}
	k.tt.Type("a")
	k.tt.Frame()
	if got := k.tt.Clipboard(); got != "https://tuios.dev/docs" {
		t.Errorf("the label copied %q", got)
	}
	if k.p.Copying() {
		t.Error("hints stayed after the label")
	}
	if k.l.sent() != "" {
		t.Errorf("the pane got %q", k.l.sent())
	}
}
