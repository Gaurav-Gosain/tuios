package term

import (
	"os"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/transfer"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// The find bar takes the text typed, counts the matches in the pane, and
// gives the terminal the keys again as Escape closes it.
//
// Ways it can go wrong: the field not taking the focus, so the query types
// into the pane; no count; Escape leaving the keys nowhere.
func TestFindBar(t *testing.T) {
	k := newCopyRig(t)
	k.r.Do("gui_find", "")
	k.tt.Frame()
	k.tt.Type("docs")
	k.tt.Frame()
	if !settle(k.tt, func() bool { return k.p.found.Peek().Total == 1 }) {
		t.Fatalf("the find bar found %+v for %q", k.p.found.Peek(), k.p.findQuery.Peek())
	}
	k.tt.Frame()
	if !k.tt.HasText("1 of 1") {
		t.Errorf("the find bar does not show the count: %q", k.tt.Texts())
	}
	if k.l.sent() != "" {
		t.Errorf("the query typed into the pane: %q", k.l.sent())
	}
	k.tt.Key(0, ui.KeyEscape)
	k.tt.Frame()
	if k.p.finding.Peek() {
		t.Fatal("Escape did not close the find bar")
	}
	k.tt.Type("z")
	settle(k.tt, func() bool { return k.l.sent() == "z" })
	if got := k.l.sent(); got != "z" {
		t.Errorf("after the find bar the pane got %q, want z", got)
	}
}

// An image on the clipboard pastes as the path of a file that holds it.
func TestPasteImage(t *testing.T) {
	k := newCopyRig(t)
	dir := t.TempDir()
	was := pasteDir
	pasteDir = func() string { return dir }
	t.Cleanup(func() { pasteDir = was })
	png := []byte("\x89PNG\r\n\x1a\nfake")
	k.tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, png))))
	k.r.Do("paste_image", "")
	if !settle(k.tt, func() bool { return strings.Contains(k.l.sent(), ".png") }) {
		t.Fatalf("the pane got %q, want a path to a .png", k.l.sent())
	}
	sent := k.l.sent()
	i := strings.Index(sent, dir)
	if i < 0 {
		t.Fatalf("the pasted path %q is not in %s", sent, dir)
	}
	path := sent[i : strings.Index(sent, ".png")+4]
	if b, err := os.ReadFile(path); err != nil || string(b) != string(png) {
		t.Errorf("the file %s holds %q, %v", path, b, err)
	}
}
