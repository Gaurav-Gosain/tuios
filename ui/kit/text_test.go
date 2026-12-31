package kit

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/token"
)

func textFrame(w, h int, d token.Depth) *ui.Frame {
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7")})
	f := ui.NewFrame(w, h, th.Fit(d))
	f.Begin(time.Unix(0, 0))
	return f
}

func typeKeys(u interface{ Update(ui.Event) ui.Action }, keys ...string) ui.Action {
	var a ui.Action
	for _, k := range keys {
		a = u.Update(ui.Key(k))
	}
	return a
}

func textRow(f *ui.Frame, y int) string {
	var b strings.Builder
	for x := range f.Buf.W {
		c := f.Buf.At(x, y)
		switch {
		case c.Continuation():
		case c.Flags&cell.FlagCluster != 0:
			b.WriteString(f.Buf.Tab.ClusterOf(c.Rune))
		case c.Rune == 0:
			b.WriteByte(' ')
		default:
			b.WriteRune(rune(c.Rune))
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func TestInputActions(t *testing.T) {
	var in Input
	if a := typeKeys(&in, "h", "i"); a.Kind != ui.Change || a.Text != "hi" {
		t.Fatalf("typing: %+v", a)
	}
	if a := typeKeys(&in, "left"); a.Kind != ui.Handled {
		t.Fatalf("a move: %+v", a)
	}
	if a := typeKeys(&in, "tab"); a.Kind != ui.None {
		t.Fatalf("tab belongs to the host: %+v", a)
	}
	if a := typeKeys(&in, "esc"); a.Kind != ui.Dismiss {
		t.Fatalf("esc: %+v", a)
	}
	if a := typeKeys(&in, "enter"); a.Kind != ui.Activate || a.Text != "hi" {
		t.Fatalf("enter: %+v", a)
	}
	if a := in.Update(ui.Event{Kind: ui.PasteEvent, Text: "a\nb"}); a.Kind != ui.Change || in.Value() != "ha bi" {
		t.Fatalf("paste in a one-line field: %+v %q", a, in.Value())
	}
	if a := typeKeys(&in, "super+a", "ctrl+c"); a.Kind != ui.Copy || a.Text != "ha bi" {
		t.Fatalf("copy: %+v", a)
	}
	in.Disabled = true
	if a := typeKeys(&in, "x"); a.Kind != ui.None {
		t.Fatal("a disabled field took a key")
	}
}

func TestInputValidate(t *testing.T) {
	in := Input{Validate: func(s string) string {
		if len(s) < 3 {
			return "Type three letters or more."
		}
		return ""
	}}
	if in.Message() != "" {
		t.Fatal("a field nobody touched shows a message")
	}
	typeKeys(&in, "a")
	if in.Message() == "" || in.Height() != 3 {
		t.Fatal("no message after an invalid change")
	}
	if a := typeKeys(&in, "enter"); a.Kind == ui.Activate {
		t.Fatal("enter activated an invalid field")
	}
	typeKeys(&in, "b", "c")
	if in.Message() != "" {
		t.Fatal("the message stays after the value is valid")
	}
	if a := typeKeys(&in, "enter"); a.Kind != ui.Activate {
		t.Fatalf("enter on a valid field: %+v", a)
	}
}

func TestInputHistory(t *testing.T) {
	h := &behavior.History{}
	in := Input{History: h}
	typeKeys(&in, "o", "n", "e", "enter")
	in.Reset()
	typeKeys(&in, "t", "w", "o", "enter")
	in.Reset()
	typeKeys(&in, "d")
	typeKeys(&in, "up")
	if in.Value() != "two" {
		t.Fatalf("up: %q", in.Value())
	}
	typeKeys(&in, "up", "down", "down")
	if in.Value() != "d" {
		t.Fatalf("down past the newest gives the draft back: %q", in.Value())
	}
}

func TestInputDraw(t *testing.T) {
	f := textFrame(30, 5, token.TrueColor)
	in := Input{Icon: '>', Placeholder: "Search"}
	in.Draw(f, cell.Rect{X: 1, Y: 1, W: 20, H: 1}, 0)
	if got := textRow(f, 1); got != "  > Search" {
		t.Fatalf("placeholder row %q", got)
	}
	in.SetValue("a long value that does not fit")
	in.Draw(f, cell.Rect{X: 1, Y: 1, W: 20, H: 1}, token.Focused)
	got := textRow(f, 1)
	if !strings.HasPrefix(got, "  > …") || !strings.Contains(got, "not fit") {
		t.Fatalf("scrolled row %q", got)
	}
	in.Cursor = ui.CursorTerminal
	in.Draw(f, cell.Rect{X: 1, Y: 1, W: 20, H: 1}, token.Focused)
	cx, cy, ok := f.CursorAt()
	if !ok || cy != 1 || cx != 19 {
		t.Fatalf("hardware cursor at %d,%d %v", cx, cy, ok)
	}
	m := Input{Mask: '*'}
	m.Secret = true
	m.SetValue("pw")
	m.Draw(f, cell.Rect{X: 1, Y: 3, W: 20, H: 1}, 0)
	if got := textRow(f, 3); strings.Contains(got, "pw") || !strings.Contains(got, "**") {
		t.Fatalf("mask row %q", got)
	}
}

func TestInputClick(t *testing.T) {
	f := textFrame(30, 3, token.TrueColor)
	in := Input{Icon: '>'}
	in.SetValue("hello world")
	r := cell.Rect{X: 0, Y: 1, W: 25, H: 1}
	in.Draw(f, r, token.Focused)
	x0 := 3
	in.Update(ui.Click(x0+6, 1))
	if in.Caret() != 6 {
		t.Fatalf("click put the caret at %d", in.Caret())
	}
	in.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x0 + 9, Y: 1, Action: ui.Motion}})
	in.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x0 + 9, Y: 1, Action: ui.Release}})
	if in.SelectedText() != "wor" {
		t.Fatalf("drag selected %q", in.SelectedText())
	}
	in.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x0 + 1, Y: 1, Button: ui.Left, Action: ui.Press, Count: 2}})
	if in.SelectedText() != "hello" {
		t.Fatalf("double click selected %q", in.SelectedText())
	}
	if a := in.Update(ui.Click(28, 2)); a.Kind != ui.None {
		t.Fatal("a click outside the field was used")
	}
}

func TestTextareaKeys(t *testing.T) {
	ta := NewTextarea()
	typeKeys(ta, "a", "shift+enter", "b")
	if ta.Value() != "a\nb" {
		t.Fatalf("shift+enter: %q", ta.Value())
	}
	typeKeys(ta, "\\")
	if a := typeKeys(ta, "enter"); a.Kind != ui.Change || ta.Value() != "a\nb\n" {
		t.Fatalf("backslash enter: %+v %q", a, ta.Value())
	}
	if a := typeKeys(ta, "enter"); a.Kind != ui.Activate || a.Text != "a\nb\n" {
		t.Fatalf("enter sends: %+v", a)
	}
	tb := NewTextarea()
	tb.SubmitKey = "ctrl+enter"
	typeKeys(tb, "x", "enter", "y")
	if tb.Value() != "x\ny" {
		t.Fatalf("enter with another submit key: %q", tb.Value())
	}
	if a := typeKeys(tb, "ctrl+enter"); a.Kind != ui.Activate {
		t.Fatalf("the submit key: %+v", a)
	}
	big := strings.Repeat("line\n", 10)
	tb.Update(ui.Event{Kind: ui.PasteEvent, Text: big})
	if tb.Chips() != 1 || !strings.HasSuffix(tb.Value(), big) {
		t.Fatalf("a large paste is a chip: %d", tb.Chips())
	}
}

func TestTextareaStripsInvisible(t *testing.T) {
	ta := NewTextarea()
	ta.Insert("rm" + string(rune(0x200b)) + " -rf")
	ta.Paste(strings.Repeat("x"+string(rune(0x202e))+"\n", 5))
	if a := typeKeys(ta, "enter"); a.Kind == ui.Activate {
		t.Fatal("a draft with invisible characters was sent")
	}
	if !strings.Contains(ta.Notice(), "6 invisible") || strings.ContainsFunc(ta.Value(), behavior.Invisible) {
		t.Fatalf("notice %q value %q", ta.Notice(), ta.Value())
	}
	if a := typeKeys(ta, "enter"); a.Kind != ui.Activate {
		t.Fatalf("the second enter sends: %+v", a)
	}
}

func TestTextareaScroll(t *testing.T) {
	f := textFrame(40, 12, token.TrueColor)
	ta := NewTextarea()
	var lines []string
	for i := range 20 {
		lines = append(lines, "row "+string(rune('a'+i)))
	}
	ta.SetValue(strings.Join(lines, "\n"))
	r := cell.Rect{X: 1, Y: 1, W: 30, H: 4}
	ta.Draw(f, r, token.Focused)
	if got := textRow(f, 4); !strings.Contains(got, "row t") {
		t.Fatalf("the caret row is not in view: %q", got)
	}
	ta.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 5, Y: 2, Button: ui.WheelUp, Action: ui.Wheel}})
	ta.Draw(f, r, token.Focused)
	if got := textRow(f, 4); !strings.Contains(got, "row q") {
		t.Fatalf("wheel up did not scroll: %q", got)
	}
	ta.Update(ui.Click(4, 1))
	if v := ta.Value()[ta.Caret():]; !strings.HasPrefix(v, "w n") && !strings.HasPrefix(v, "ow n") {
		t.Fatalf("a click on a scrolled view lands on %q", v[:min(len(v), 6)])
	}
	if ta.Rows(30) != DefaultMaxRows {
		t.Fatalf("Rows %d", ta.Rows(30))
	}
	ta.MaxRows = 3
	if ta.Rows(30) != 3 {
		t.Fatal("MaxRows")
	}
}

func TestTextDrawDepths(t *testing.T) {
	for _, d := range []token.Depth{token.TrueColor, token.Color256, token.Color16, token.NoColor} {
		f := textFrame(40, 12, d)
		ta := NewTextarea()
		ta.Insert("see ")
		ta.Paste(strings.Repeat("x\n", 9))
		ta.Insert(" done")
		ta.Draw(f, cell.Rect{X: 2, Y: 2, W: 30, H: 3}, token.Focused)
		if got := textRow(f, 2) + textRow(f, 3); !strings.Contains(got, "Pasted text #1") {
			t.Fatalf("%v: chip rows %q", d, got)
		}
	}
}

func BenchmarkInputDraw(b *testing.B) {
	f := textFrame(80, 4, token.TrueColor)
	in := Input{Icon: '>'}
	in.SetValue("a field with some text in it and 日本語")
	r := cell.Rect{X: 1, Y: 1, W: 50, H: 1}
	in.Draw(f, r, token.Focused)
	b.ReportAllocs()
	for b.Loop() {
		in.Draw(f, r, token.Focused)
	}
}

func BenchmarkTextareaDraw(b *testing.B) {
	f := textFrame(100, 30, token.TrueColor)
	ta := NewTextarea()
	ta.Insert(strings.Repeat("A paragraph of prose that wraps over several rows of the field. ", 12))
	ta.Paste(strings.Repeat("pasted\n", 20))
	ta.Insert(" and the end.")
	r := cell.Rect{X: 1, Y: 1, W: 80, H: 20}
	ta.Draw(f, r, token.Focused)
	b.ReportAllocs()
	for b.Loop() {
		ta.Draw(f, r, token.Focused)
	}
}

func BenchmarkTextareaType(b *testing.B) {
	f := textFrame(100, 30, token.TrueColor)
	ta := NewTextarea()
	ta.Insert(strings.Repeat("Some text to edit. ", 50))
	r := cell.Rect{X: 1, Y: 1, W: 80, H: 10}
	b.ReportAllocs()
	for b.Loop() {
		ta.Update(ui.Key("x"))
		ta.Draw(f, r, token.Focused)
	}
}

func TestDrawDoesNotAllocateWhenWarm(t *testing.T) {
	f := textFrame(100, 30, token.TrueColor)
	in := Input{Icon: '>'}
	in.SetValue("text 日本語 👍🏽")
	ta := NewTextarea()
	ta.Insert(strings.Repeat("prose that wraps ", 30))
	ta.Paste(strings.Repeat("p\n", 9))
	ta.Select(3, 40)
	ri := cell.Rect{X: 1, Y: 1, W: 40, H: 1}
	rt := cell.Rect{X: 1, Y: 4, W: 60, H: 8}
	in.Draw(f, ri, token.Focused)
	ta.Draw(f, rt, token.Focused)
	n := testing.AllocsPerRun(50, func() {
		in.Draw(f, ri, token.Focused)
		ta.Draw(f, rt, token.Focused)
	})
	if n != 0 {
		t.Fatalf("%v allocations per warm draw", n)
	}
}

func TestEditingHistoryWithPasteOrCut(t *testing.T) {
	for _, multiline := range []bool{false, true} {
		for _, paste := range []bool{false, true} {
			h := &behavior.History{}
			h.AddText("older")
			in := &Input{History: h}
			update, edit := in.Update, &in.TextEdit
			if multiline {
				area := NewTextarea()
				area.History = h
				update, edit = area.Update, &area.TextEdit
			}
			edit.SetWidth(40)
			edit.SetValue("draft")
			update(ui.Key("up"))
			if edit.Value() != "older" || !h.Walking() {
				t.Fatal("could not recall the previous draft")
			}
			want := "olde"
			if paste {
				update(ui.Event{Kind: ui.PasteEvent, Text: "!"})
				want = "older!"
			} else {
				update(ui.Key("shift+left"))
				update(ui.Key("ctrl+x"))
			}
			update(ui.Key("down"))
			if got := edit.Value(); got != want {
				t.Errorf("multiline=%v paste=%v: got %q, want %q", multiline, paste, got, want)
			}
		}
	}
}
