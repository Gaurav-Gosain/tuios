package tea

import (
	"strings"
	"testing"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

func theme() *token.Fitted {
	return token.MustDerive(token.Seeds{Ground: token.Hex("#000"), Accent: token.Hex("#6b50ff")}).Fit(token.TrueColor)
}

func TestEncode(t *testing.T) {
	b := cell.NewBuffer(4, 2, nil)
	red := b.Tab.Style(cell.Style{Fg: cell.RGB(255, 0, 0), Attrs: cell.Bold})
	b.SetString(0, 0, "ab", red)
	b.SetString(0, 1, "日", 0)
	got := string(Encode(nil, b))
	want := "\x1b[0;1;38;2;255;0;0mab\x1b[0m  \x1b[0m\n\x1b[0m日  \x1b[0m"
	if got != want {
		t.Fatalf("Encode = %q, want %q", got, want)
	}
}

func TestEventsAndHover(t *testing.T) {
	h := NewHost(10, 3, theme())
	id := hit.Key("button")
	h.Draw(time.Now(), func(f *ui.Frame) {
		f.Region(hit.Region{Rect: cell.Rect{X: 2, Y: 1, W: 4, H: 1}, ID: id})
	})
	ev, ok := h.Event(bt.KeyPressMsg{Code: 'a', Text: "a"})
	if !ok || !ev.Is("a") || ev.Text != "a" {
		t.Fatalf("key event = %+v", ev)
	}
	ev, _ = h.Event(bt.MouseMotionMsg{X: 3, Y: 1})
	if ev.Mouse.Action != ui.Motion || !h.Frame.Hovered(id) {
		t.Fatalf("motion over the region: %+v, hover %v", ev, h.Frame.Hover)
	}
	h.Event(bt.MouseClickMsg{X: 3, Y: 1, Button: bt.MouseLeft})
	ev, _ = h.Event(bt.MouseClickMsg{X: 3, Y: 1, Button: bt.MouseLeft})
	if ev.Mouse.Count != 2 || ev.Mouse.Button != ui.Left {
		t.Fatalf("second click = %+v, want a double click", ev.Mouse)
	}
	if ev, ok := h.Event(bt.PasteMsg{Content: "x y"}); !ok || ev.Kind != ui.PasteEvent || ev.Text != "x y" {
		t.Fatalf("paste = %+v", ev)
	}
}

func TestDrawTicksOnlyWhileMoving(t *testing.T) {
	h := NewHost(10, 1, theme())
	now := time.Now()
	if cmd := h.Draw(now, func(f *ui.Frame) {}); cmd != nil {
		t.Fatal("a still frame asked for a tick")
	}
	cmd := h.Draw(now, func(f *ui.Frame) { f.Wake(now.Add(100 * time.Millisecond)) })
	if cmd == nil {
		t.Fatal("a moving frame asked for no tick")
	}
	if h.Tick(TickMsg{Gen: 1}) {
		t.Fatal("a stale tick is still wanted")
	}
	if !strings.Contains(h.View().Content, "\x1b[0") {
		t.Fatal("View has no content")
	}
}

// TestDrawSendsThePointerShape hovers a region that asks for a grab pointer
// and checks that the draw sends OSC 22 once, and the default on the way out.
func TestDrawSendsThePointerShape(t *testing.T) {
	h := NewHost(10, 3, theme())
	draw := func(f *ui.Frame) {
		f.Region(hit.Region{Rect: cell.Rect{X: 2, Y: 1, W: 4, H: 1}, ID: hit.Key("pic"), Cursor: hit.CursorGrab})
	}
	now := time.Now()
	h.Draw(now, draw)
	raw := func(cmd bt.Cmd) string {
		if cmd == nil {
			return ""
		}
		m, _ := cmd().(bt.RawMsg)
		s, _ := m.Msg.(string)
		return s
	}
	h.Event(bt.MouseMotionMsg{X: 3, Y: 1})
	if got := raw(h.Draw(now, draw)); got != "\x1b]22;grab\x1b\\" {
		t.Fatalf("ASSERTION: hover over a grab region sent %q, want OSC 22 grab", got)
	}
	if got := raw(h.Draw(now, draw)); got != "" {
		t.Fatalf("a second draw sent the shape again: %q", got)
	}
	h.Event(bt.MouseMotionMsg{X: 8, Y: 2})
	if got := raw(h.Draw(now, draw)); got != "\x1b]22;default\x1b\\" {
		t.Fatalf("leaving the region sent %q, want OSC 22 default", got)
	}
}
