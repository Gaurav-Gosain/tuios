package phone

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

// TestDragSelectionAndPaste: a long press chooses a word, the two handles
// choose more over a wrapped line, Copy copies it and Paste types it.
func TestDragSelectionAndPaste(t *testing.T) {
	p := &typedPane{artPane: artPane{termview.New(40, 24, TermPalette(true), nil)}}
	_, _ = p.t.Write([]byte("\x1b[?2004h" + strings.Repeat("x", 32) + "abc def ghi\r\nmore"))
	f := fingerApp(t, p)
	v := f.a.viewOf(t, onePane("one"))
	cell := func(col, row int) (float32, float32) {
		b := v.box.Bounds()
		return b.X + v.ps.offX + (float32(col)+0.5)*v.ps.cellW, b.Y + v.ps.offY + (float32(row)+0.5)*v.ps.cellH
	}
	f.x, f.y = cell(37, 0)
	f.down()
	f.tt.Advance(time.Second)
	f.up()
	frames(f.tt)
	if got := p.t.SelectedText(); got != "def" {
		t.Fatalf("a long press chose %q", got)
	}
	for _, d := range []struct {
		name     string
		col, row float32
	}{{"Selection start", -4, 0}, {"Selection end", -36, 1}} {
		n, ok := f.tt.AccessNamed(d.name)
		if !ok {
			t.Fatalf("no %s: %q", d.name, f.tt.Texts())
		}
		f.x, f.y = n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2
		f.down()
		f.drag(d.col*v.ps.cellW, d.row*v.ps.cellH, 4)
		f.up()
		frames(f.tt)
	}
	copied := p.t.SelectedText()
	press(t, f.tt, "Copy")
	if f.tt.Clipboard() != copied || copied != "abc def ghi" {
		t.Fatalf("chose %q, copied %q", copied, f.tt.Clipboard())
	}
	p.t.SelectWord(p.t.PointAt(0, 2))
	f.a.openOf(onePane("one")).repaint()
	frames(f.tt)
	press(t, f.tt, "Paste")
	if p.got != "\x1b[200~abc def ghi\x1b[201~" {
		t.Fatalf("got %q", p.got)
	}
}

// TestOffShortcutsGoToThePane: the keys of each shortcut that the person
// turned off go to the program in the pane.
func TestOffShortcutsGoToThePane(t *testing.T) {
	p := &typedPane{artPane: artPane{termview.New(40, 24, TermPalette(true), nil)}}
	f := fingerApp(t, p)
	off := map[string]bool{}
	for _, keys := range appui.DefaultChords {
		for _, key := range keys {
			off[key] = true
		}
	}
	f.a.setSettings(func(s *Settings) { s.DisabledShortcuts = off })
	tapAt(f.tt, 120, 300)
	for id, keys := range appui.DefaultChords {
		for _, key := range keys {
			mods, k, ok := parseChord(key)
			ev, enc := keyEvent(ui.KeyEvent{Key: k, Mods: mods})
			want := string(p.t.Key(ev))
			p.got = ""
			f.tt.Key(mods, k)
			frames(f.tt)
			if !ok || !enc || want == "" || p.got != want {
				t.Errorf("%s sent %q, want %q", id, p.got, want)
			}
		}
	}
}
