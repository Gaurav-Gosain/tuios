package kit

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var t0 = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func overlayFrame(d token.Depth) *ui.Frame {
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7")})
	f := ui.NewFrame(100, 30, th.Fit(d))
	f.Begin(t0.Add(time.Second))
	return f
}

func press(x, y int) ui.Event {
	return ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Left, Action: ui.Press}}
}

func screen(f *ui.Frame) string { return f.Buf.String() }

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func newDialog() *Dialog {
	d := &Dialog{ID: 10, Title: "Delete the run?", Text: "This removes the run and its logs.", Fields: 1,
		Actions: []DialogButton{{Label: "Cancel"}, {Label: "Delete", Kind: Danger}}, Default: 1, Dismissable: true}
	d.Open(t0)
	return d
}

// TestDialogFocusCycles moves focus through the field and both buttons with
// tab, and back with shift+tab.
func TestDialogFocusCycles(t *testing.T) {
	d := newDialog()
	for i, want := range []int{1, 2, 0} {
		if a := d.Update(ui.Key("tab")); a.Kind != ui.Handled || d.Focus != want {
			t.Fatalf("tab %d: focus %d, action %v", i, d.Focus, a.Kind)
		}
	}
	d.Update(ui.Key("shift+tab"))
	if d.Focus != 2 {
		t.Fatalf("shift+tab: focus %d, want 2", d.Focus)
	}
}

// TestDialogEnterAndEsc runs the default button from a field, the focused
// button from a button, and dismisses on esc.
func TestDialogEnterAndEsc(t *testing.T) {
	d := newDialog()
	if a := d.Update(ui.Key("enter")); a.Kind != ui.Activate || a.Index != 1 {
		t.Fatalf("enter in field: %+v", a)
	}
	d.Focus = 1
	if a := d.Update(ui.Key("enter")); a.Kind != ui.Activate || a.Index != 0 || a.Text != "Cancel" {
		t.Fatalf("enter on Cancel: %+v", a)
	}
	if a := d.Update(ui.Key("esc")); a.Kind != ui.Dismiss {
		t.Fatalf("esc: %+v", a)
	}
}

// TestDialogClicks runs a button by click, and dismisses on a click on the
// scrim.
func TestDialogClicks(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	d := newDialog()
	d.Draw(f, f.Rect())
	s := screen(f)
	if !contains(s, "Delete the run?") || !contains(s, "This removes the run") || !contains(s, "Cancel") {
		t.Fatalf("dialog text missing:\n%s", s)
	}
	b := d.btns[1]
	if a := d.Update(press(b.X+2, b.Y)); a.Kind != ui.Activate || a.Index != 1 {
		t.Fatalf("click on Delete: %+v", a)
	}
	if a := d.Update(press(0, 0)); a.Kind != ui.Dismiss {
		t.Fatalf("click on scrim: %+v", a)
	}
	d.Dismissable = false
	if a := d.Update(press(0, 0)); a.Kind != ui.Handled {
		t.Fatalf("click on scrim, not dismissable: %+v", a)
	}
}

// TestDialogCloseWaitsForExit keeps the dialog drawn during its exit motion
// and stops taking input at once.
func TestDialogCloseWaitsForExit(t *testing.T) {
	d := newDialog()
	c := t0.Add(time.Second)
	d.Close(c)
	if d.IsOpen() || !d.Visible(c.Add(time.Millisecond)) || d.Visible(c.Add(time.Second)) {
		t.Fatal("exit motion: open or visible at the wrong time")
	}
	if a := d.Update(ui.Key("enter")); a.Used() {
		t.Fatalf("closed dialog took a key: %+v", a)
	}
}

// TestDialogExitAfterIdle closes the dialog with the clock of the last
// frame, drawn long ago, as an app that saves f.Now does. The exit still
// runs over the frames after the close.
func TestDialogExitAfterIdle(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Full
	d := newDialog()
	drawn := t0.Add(time.Second)
	f.Begin(drawn)
	d.Draw(f, f.Rect())
	f.End()
	d.Close(drawn)
	late := drawn.Add(10 * time.Second)
	for i, want := range []bool{true, true, false} {
		now := late.Add(time.Duration(i) * motion.DialogSpan.Out / 2)
		if got := d.Visible(now); got != want {
			t.Fatalf("frame %d of the exit: visible %v, want %v", i, got, want)
		}
		f.Begin(now)
		d.Draw(f, f.Rect())
		f.End()
	}
}

func newMenu() *Menu {
	sub := &Menu{Items: []MenuItem{{Label: "Copy the name"}, {Label: "Copy the path"}}}
	m := &Menu{ID: 20, Anchor: cell.Rect{X: 10, Y: 5, W: 1, H: 1}, Items: []MenuItem{
		{Label: "Open", Key: "o"}, {Label: "Copy", Sub: sub}, {Separator: true},
		{Label: "Merge", Disabled: true}, {Label: "Delete", Danger: true, Value: "delete"},
	}}
	m.Open(t0)
	m.Cursor = 0
	return m
}

// TestMenuSkipsSeparatorsAndDisabled moves the cursor over rows that can be
// chosen only, and wraps.
func TestMenuSkipsSeparatorsAndDisabled(t *testing.T) {
	m := newMenu()
	for _, want := range []int{1, 4, 0} {
		m.Update(ui.Key("down"))
		if m.Cursor != want {
			t.Fatalf("cursor %d, want %d", m.Cursor, want)
		}
	}
	m.Update(ui.Key("up"))
	if m.Cursor != 4 {
		t.Fatalf("up wraps to %d, want 4", m.Cursor)
	}
}

// TestMenuChoose returns the row and its value, by enter and by key.
func TestMenuChoose(t *testing.T) {
	m := newMenu()
	m.Cursor = 4
	if a := m.Update(ui.Key("enter")); a.Kind != ui.Activate || a.Index != 4 || a.Text != "delete" {
		t.Fatalf("enter: %+v", a)
	}
	if a := m.Update(ui.Key("o")); a.Kind != ui.Activate || a.Index != 0 || a.Text != "Open" {
		t.Fatalf("key o: %+v", a)
	}
	if a := m.Update(ui.Key("esc")); a.Kind != ui.Dismiss {
		t.Fatalf("esc: %+v", a)
	}
}

// TestMenuSubmenu opens a submenu with right, routes keys to it, chooses
// from it, and closes it with left.
func TestMenuSubmenu(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	m := newMenu()
	m.Cursor = 1
	m.Update(ui.Key("right"))
	s := m.SubOpen()
	if s == nil || s.Cursor != 0 {
		t.Fatal("right did not open the submenu on its first row")
	}
	m.Draw(f, f.Rect())
	if !contains(screen(f), "Copy the path") {
		t.Fatalf("submenu not drawn %+v %+v\n%s", s.Rect(), m.Rect(), screen(f))
	}
	if sr, mr := s.Rect(), m.Rect(); !sr.Intersect(mr).Empty() {
		t.Fatalf("submenu %+v covers its parent %+v", sr, mr)
	}
	m.Update(ui.Key("down"))
	if a := m.Update(ui.Key("enter")); a.Kind != ui.Activate || a.Text != "Copy the path" {
		t.Fatalf("enter in submenu: %+v", a)
	}
	m.Update(ui.Key("left"))
	if m.SubOpen() != nil {
		t.Fatal("left did not close the submenu")
	}
}

// TestMenuPointer moves the cursor with the pointer, chooses on release and
// dismisses on a press outside.
func TestMenuPointer(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	m := newMenu()
	m.Draw(f, f.Rect())
	r := m.Rect()
	m.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: r.X + 2, Y: r.Y + 4, Action: ui.Motion}})
	if m.Cursor != 4 {
		t.Fatalf("hover: cursor %d, want 4", m.Cursor)
	}
	m.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: r.X + 2, Y: r.Y + 3, Action: ui.Motion}})
	if m.Cursor != 4 {
		t.Fatal("hover on a disabled row moved the cursor")
	}
	if a := m.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: r.X + 2, Y: r.Y + 4, Button: ui.Left, Action: ui.Release}}); a.Kind != ui.Activate || a.Index != 4 {
		t.Fatalf("release: %+v", a)
	}
	if a := m.Update(press(0, 0)); a.Kind != ui.Dismiss {
		t.Fatalf("press outside: %+v", a)
	}
}

func newPalette() *Palette {
	p := &Palette{ID: 30, Groups: []string{"View", "Window"}, Items: []PaletteItem{
		{Label: "Pick a theme", Group: 0, Keys: []string{"prefix", "t"}},
		{Label: "New window", Group: 1},
		{Label: "Reset the theme of this window", Group: 1},
		{Label: "Open the settings", Group: 0},
	}}
	p.Open(t0)
	return p
}

func typeText(p *Palette, s string) {
	for _, r := range s {
		p.Update(ui.Event{Kind: ui.KeyEvent, Key: string(r), Text: string(r)})
	}
}

// TestPaletteFilters ranks by words, groups the matches, and runs the row
// under the cursor.
func TestPaletteFilters(t *testing.T) {
	p := newPalette()
	typeText(p, "theme")
	if p.Query() != "theme" {
		t.Fatalf("query %q", p.Query())
	}
	if shown, total := p.Count(); shown != 2 || total != 4 {
		t.Fatalf("count %d of %d, want 2 of 4", shown, total)
	}
	if a := p.Update(ui.Key("enter")); a.Kind != ui.Activate || a.Index != 0 {
		t.Fatalf("enter: %+v", a)
	}
	p.Update(ui.Key("down"))
	if p.Current() != 2 {
		t.Fatalf("down: current %d, want 2 (it skips the Window header)", p.Current())
	}
	if a := p.Update(ui.Key("tab")); a.Kind != ui.Select || a.Index != 2 {
		t.Fatalf("tab: %+v", a)
	}
	p.Update(ui.Key("backspace"))
	if p.Query() != "them" {
		t.Fatalf("backspace: %q", p.Query())
	}
	p.Update(ui.Key("ctrl+u"))
	if shown, _ := p.Count(); shown != 4 {
		t.Fatalf("cleared query shows %d", shown)
	}
}

// TestPaletteMatch ranks with the host's matcher, so a word that is not in
// a label finds the item, and marks the letters the matcher names.
func TestPaletteMatch(t *testing.T) {
	p := newPalette()
	p.Match = func(q string, i int, pos []int) (int, []int, bool) {
		if q == "new pane" && p.Items[i].Label == "New window" {
			return 1, append(pos, 0, 1, 2), true
		}
		return 0, pos, false
	}
	typeText(p, "new pane")
	if shown, _ := p.Count(); shown != 1 || p.Current() != 1 {
		t.Fatalf("count %d, current %d, want New window alone", shown, p.Current())
	}
	if a := p.Update(ui.Key("enter")); a.Kind != ui.Activate || a.Index != 1 {
		t.Fatalf("enter: %+v", a)
	}
	p.Update(ui.Key("ctrl+u"))
	if shown, _ := p.Count(); shown != 4 {
		t.Fatalf("cleared query shows %d", shown)
	}
}

// TestPaletteHostPlaced draws a placed, titled palette with the host's
// count, sigil and empty message, and maps screen rows back to items.
func TestPaletteHostPlaced(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	p := newPalette()
	p.Title, p.Sigil, p.Empty = "Command Palette", '›', "No matching commands"
	p.At = cell.Rect{X: 4, Y: 2, W: 60, H: 16}
	p.Counter = func(b []byte, shown, total int) []byte { return append(b, "all"...) }
	p.Items[1].Label = "● New window"
	p.Items[1].Tint = PaletteTint{At: 0, Len: len("●"), Tone: ui.Success}
	p.Select(1)
	p.Draw(f, f.Rect())
	s := screen(f)
	for _, want := range []string{"Command Palette", "› ● New window", "all", "esc  close"} {
		if !contains(s, want) {
			t.Fatalf("%q missing:\n%s", want, s)
		}
	}
	if p.Current() != 1 {
		t.Fatalf("current %d, want 1", p.Current())
	}
	found := false
	for y := range f.Buf.H {
		if p.ItemAt(y) == 1 {
			found = true
			if !contains(f.Buf.String(), "› ● New window") {
				t.Fatal("row of item 1 not drawn")
			}
		}
	}
	if !found || p.ItemAt(0) != -1 {
		t.Fatal("ItemAt does not map the rows")
	}
	typeText(p, "zzz")
	f.Begin(t0.Add(2 * time.Second))
	p.Draw(f, f.Rect())
	if !contains(screen(f), "No matching commands") {
		t.Fatalf("empty message missing:\n%s", screen(f))
	}
}

// TestPaletteRefreshKeepsCursor keeps the cursor on its row when the host
// refreshes the items with the same query.
func TestPaletteRefreshKeepsCursor(t *testing.T) {
	p := newPalette()
	p.Select(3)
	p.Refresh()
	if p.Current() != 3 {
		t.Fatalf("current %d after a refresh, want 3", p.Current())
	}
	typeText(p, "n")
	if p.Current() == 3 && p.Items[3].Label != "New window" {
		t.Fatalf("a new query kept the old cursor")
	}
}

// TestPaletteRecent shows recent items first while the query is empty, and
// not again in their own group.
func TestPaletteRecent(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	p := newPalette()
	p.Recent = []int{3}
	p.Refresh()
	if p.Current() != 3 {
		t.Fatalf("current %d, want the recent item 3", p.Current())
	}
	if shown, _ := p.Count(); shown != 4 {
		t.Fatalf("shown %d, want 4 (no item twice)", shown)
	}
	p.Draw(f, f.Rect())
	s := screen(f)
	if !contains(s, "Recent") || !contains(s, "View") || !contains(s, "4 of 4") {
		t.Fatalf("headers or count missing:\n%s", s)
	}
}

func TestPaletteSetRows(t *testing.T) {
	p := newPalette()
	p.SetRows([]PaletteRow{{Item: 3}, {Item: -1, Header: "Group"}, {Item: 1}})
	if shown, _ := p.Count(); shown != 2 || p.Current() != 3 || len(p.rows) != 4 {
		t.Fatalf("ordered rows: %v", p.rows)
	}
	p.Refresh()
	if shown, _ := p.Count(); shown != 4 {
		t.Fatalf("refresh shows %d items", shown)
	}
}

// TestPaletteMarksMatches draws the matched letters in the match style.
func TestPaletteMarksMatches(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	p := newPalette()
	p.SetQuery("win")
	p.Draw(f, f.Rect())
	want := f.Buf.Tab.StyleOf(f.StyleOn(paletteMatch, token.Overlay, token.Selected|token.Focused))
	found := 0
	for y := range f.Buf.H {
		for x := range f.Buf.W {
			c := f.Buf.At(x, y)
			if f.Buf.Tab.StyleOf(c.Style) == want {
				found++
			}
		}
	}
	if found != 3 {
		t.Fatalf("%d marked cells, want 3 for w, i, n", found)
	}
}

// TestPaletteEmpty says so when nothing matches, and enter does nothing.
func TestPaletteEmpty(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	p := newPalette()
	p.SetQuery("zebra")
	p.Draw(f, f.Rect())
	if !contains(screen(f), "No commands match.") {
		t.Fatal("empty state missing")
	}
	if a := p.Update(ui.Key("enter")); a.Kind != ui.Handled {
		t.Fatalf("enter on nothing: %+v", a)
	}
}

// TestSelect opens with enter, moves, and reports the change; a letter
// jumps while closed.
func TestSelect(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	s := &Select{ID: 40, Options: []string{"opus", "sonnet", "haiku"}}
	s.Draw(f, cell.Rect{X: 2, Y: 2, W: 30, H: 1})
	s.Update(ui.Key("enter"))
	if !s.IsOpen() {
		t.Fatal("enter did not open")
	}
	s.DrawMenu(f, f.Rect())
	f.Begin(t0.Add(2 * time.Second))
	s.DrawMenu(f, f.Rect())
	if !contains(screen(f), "sonnet") {
		t.Fatal("menu not drawn")
	}
	s.Update(ui.Key("down"))
	if a := s.Update(ui.Key("enter")); a.Kind != ui.Change || a.Index != 1 || s.Value != 1 || s.IsOpen() {
		t.Fatalf("choose: %+v, value %d", a, s.Value)
	}
	if a := s.Update(ui.Event{Kind: ui.KeyEvent, Key: "h", Text: "h"}); a.Kind != ui.Change || s.Value != 2 {
		t.Fatalf("type h: %+v", a)
	}
	s.Update(press(3, 2))
	if !s.IsOpen() {
		t.Fatal("click did not open")
	}
}

// TestToastsQueue shows three at most, starts the fourth when one leaves,
// and holds the timer while the pointer rests on a toast.
func TestToastsQueue(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	var ts Toasts
	for i := range 4 {
		ts.Push(t0, Toast{Title: "note", ID: i, For: 2 * time.Second})
	}
	ts.Draw(f, f.Rect())
	live := 0
	for _, s := range ts.list {
		if !s.until.IsZero() {
			live++
		}
	}
	if live != MaxToasts {
		t.Fatalf("%d toasts show, want %d", live, MaxToasts)
	}
	ts.Dismiss(f.Now.Add(time.Millisecond), 0)
	if ts.list[3].until.IsZero() {
		t.Fatal("the fourth toast did not start when one left")
	}
	r := ts.list[1].rect
	ts.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: r.X + 1, Y: r.Y, Action: ui.Motion}})
	f.Begin(t0.Add(10 * time.Second))
	ts.Draw(f, f.Rect())
	held := false
	for _, s := range ts.list {
		if s.ID == 1 {
			held = true
		}
	}
	if !held {
		t.Fatal("a held toast left")
	}
	if ts.Len() != 1 {
		t.Fatalf("%d toasts left, want only the held one", ts.Len())
	}
}

// TestToastsAction runs the action by its key and by a click.
func TestToastsAction(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	var ts Toasts
	ts.Push(t0, Toast{Title: "review needs you", Action: "Open", ActionKey: "o", ID: 7})
	ts.Push(t0, Toast{Title: "done", ID: 8})
	ts.Draw(f, f.Rect())
	if a := ts.Update(ui.Key("o")); a.Kind != ui.Activate || a.Index != 7 {
		t.Fatalf("key o: %+v", a)
	}
	r := ts.list[1].rect
	if a := ts.Update(press(r.X+r.W-3, r.Y)); a.Kind != ui.Dismiss || a.Index != 8 {
		t.Fatalf("click on close: %+v", a)
	}
}

// TestToastsIdleWakesNothing asks for no frame once every toast is gone.
func TestToastsIdleWakesNothing(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	var ts Toasts
	ts.Push(t0, Toast{Title: "x", For: time.Second})
	f.Begin(t0.Add(time.Minute))
	ts.Draw(f, f.Rect())
	if _, _, ok := f.End(); ok || ts.Len() != 0 {
		t.Fatalf("idle toasts: wake %v, len %d", ok, ts.Len())
	}
}

// TestTipDelay shows nothing before the delay, asks to wake at it, and shows
// after.
func TestTipDelay(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Begin(t0)
	var tip Tip
	tip.Point(t0, 5, 20, 10)
	at := cell.Rect{X: 18, Y: 10, W: 6, H: 1}
	tip.Draw(f, at, "Close the window")
	if contains(screen(f), "Close the window") {
		t.Fatal("tooltip shown before the delay")
	}
	if when, _, ok := f.End(); !ok || when.Before(t0.Add(TipDelay)) {
		t.Fatalf("wake %v %v, want at the delay", when, ok)
	}
	f.Begin(t0.Add(time.Second))
	tip.Draw(f, at, "Close the window")
	f.End()
	f.Begin(t0.Add(time.Second + motion.Fast))
	tip.Draw(f, at, "Close the window")
	if !contains(screen(f), "Close the window") {
		t.Fatal("tooltip not shown after the delay")
	}
}

// TestTooltipNotOverPointer keeps the note off the pointer cell.
func TestTooltipNotOverPointer(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	ptr := cell.Rect{X: 20, Y: 9, W: 1, H: 1}
	r := Tooltip(f, cell.Rect{X: 18, Y: 10, W: 6, H: 1}, "Close the window", ptr)
	if !r.Intersect(ptr).Empty() {
		t.Fatalf("tooltip %+v covers the pointer", r)
	}
}

// TestFlatDepths draws every overlay at 16 colours and with no colour, with
// frames and without panics.
func TestFlatDepths(t *testing.T) {
	for _, d := range []token.Depth{token.Color16, token.NoColor, token.Color256} {
		f := overlayFrame(d)
		newDialog().Draw(f, f.Rect())
		m := newMenu()
		m.Draw(f, f.Rect())
		p := newPalette()
		p.Draw(f, f.Rect())
		var ts Toasts
		ts.Push(t0, Toast{Title: "x"})
		ts.Draw(f, f.Rect())
		if d != token.Color256 && !contains(screen(f), "╭") {
			t.Fatalf("depth %v: no frame drawn", d)
		}
	}
}

// TestToastsGlide closes the middle toast of three. The toast above glides
// down one row at a time into the room it leaves, no two toasts overlap on
// the way, and the settled stack asks for no frame.
func TestToastsGlide(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Motion = motion.Full
	var ts Toasts
	for i := range 3 {
		ts.Push(t0, Toast{Title: "note", Body: "body", ID: i, For: -1})
	}
	at := t0.Add(time.Second)
	f.Begin(at)
	ts.Draw(f, f.Rect())
	if _, _, ok := f.End(); ok {
		t.Fatal("a settled stack asked for a frame")
	}
	start, below := ts.list[0].rect.Y, ts.list[2].rect.Y
	ts.Dismiss(at, 1)
	last := start
	for ms := 0; ms <= 600; ms += 10 {
		f.Begin(at.Add(time.Duration(ms) * time.Millisecond))
		ts.Draw(f, f.Rect())
		f.End()
		var shown []cell.Rect
		for _, s := range ts.list {
			if !s.rect.Empty() {
				shown = append(shown, s.rect)
			}
		}
		for i := range shown {
			for j := i + 1; j < len(shown); j++ {
				if !shown[i].Intersect(shown[j]).Empty() {
					t.Fatalf("at %dms toasts overlap: %v %v", ms, shown[i], shown[j])
				}
			}
		}
		y := ts.list[0].rect.Y
		if y < last || y > last+1 {
			t.Fatalf("at %dms the top toast went from row %d to %d", ms, last, y)
		}
		last = y
	}
	if ts.Len() != 2 {
		t.Fatalf("%d toasts left, want 2", ts.Len())
	}
	if gap := ts.list[1].rect.Y - (ts.list[0].rect.Y + ts.list[0].rect.H); gap != 2 || ts.list[1].rect.Y != below {
		t.Fatalf("the stack left a gap of %d rows", gap)
	}
	f.Begin(at.Add(time.Second))
	ts.Draw(f, f.Rect())
	if _, _, ok := f.End(); ok {
		t.Fatal("the stack asked for a frame after it settled")
	}
}

// TestHostedDialogKeepsLipsClear leaves the lip under a hosted dialog on
// the default background, so the host can shade what is under it.
func TestHostedDialogKeepsLipsClear(t *testing.T) {
	for _, own := range []bool{true, false} {
		f := overlayFrame(token.TrueColor)
		d := newDialog()
		d.Hosted = !own
		d.Draw(f, f.Rect())
		r := d.Rect()
		c := f.Buf.At(r.X+r.W/2, r.Y+r.H)
		if c.Rune != uint32(f.Glyph.LipBottom) {
			t.Fatalf("own shadow %v: no lip under the dialog: %q", own, rune(c.Rune))
		}
		if clear := f.Buf.Tab.StyleOf(c.Style).Bg == cell.Default; clear == own {
			t.Fatalf("own shadow %v: lip background clear %v", own, clear)
		}
	}
}

// TestSolidButtonsReadAt16 draws a primary and a danger button in reverse
// video at 16 colours, in every state, so the label takes the terminal
// background on the family colour.
func TestSolidButtonsReadAt16(t *testing.T) {
	for _, kind := range []ButtonKind{Primary, Danger} {
		for _, st := range []token.State{0, token.Focused, token.Hover, token.Pressed, token.Focused | token.Hover} {
			f := overlayFrame(token.Color16)
			Button(f, 0, 0, "Go", kind, st)
			s := f.Buf.Tab.StyleOf(f.Buf.At(2, 0).Style)
			if s.Attrs&cell.Reverse == 0 || s.Bg != cell.Default || s.Fg == cell.Default {
				t.Fatalf("kind %v state %v: label style %+v, want reverse video on the family colour", kind, st, s)
			}
		}
	}
}

// TestPaletteHidesThePage opens the palette over a page of text. From the
// first frame of the enter, no page glyph shows ink inside the palette box.
func TestPaletteHidesThePage(t *testing.T) {
	p := newPalette()
	for ms := 16; ms <= 200; ms += 16 {
		f := overlayFrame(token.TrueColor)
		f.Begin(t0.Add(time.Duration(ms) * time.Millisecond))
		for y := range f.Buf.H {
			f.Text(0, y, strings.Repeat("#", f.Buf.W), f.Style(ui.TextStrong, 0), f.Buf.W)
		}
		p.Draw(f, f.Rect())
		r := p.rect
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				c := f.Buf.At(x, y)
				st := f.Buf.Tab.StyleOf(c.Style)
				if c.Rune == '#' && st.Fg != st.Bg {
					t.Fatalf("%d ms: page glyph shows at %d,%d inside the palette", ms, x, y)
				}
			}
		}
	}
}

func TestPaletteCard(t *testing.T) {
	f := overlayFrame(token.TrueColor)
	f.Look = token.LookCard
	p := newPalette()
	p.Title = "Commands"
	p.At = cell.Rect{W: 60, H: 16}
	p.Draw(f, f.Rect())
	r := p.rect
	want := f.StyleOn(paletteTab, token.Overlay, 0)
	if f.Buf.Tab.StyleOf(want).Bg == f.Buf.Tab.StyleOf(f.Buf.At(r.X+1, r.Y+1).Style).Bg {
		t.Fatal("title tab blends into the panel")
	}
	for x := r.X + 2; x <= r.X+3+len(p.Title); x++ {
		if f.Buf.At(x, r.Y+1).Style != want {
			t.Error("missing title tab")
			break
		}
	}
	if !strings.Contains(screen(f), "prefix t") {
		t.Errorf("expected text shortcuts:\n%s", screen(f))
	}
}
