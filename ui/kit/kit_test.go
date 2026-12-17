package kit

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

func frame(t testing.TB, w, h int, d token.Depth) *ui.Frame {
	t.Helper()
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#000000"), Ink: token.Hex("#fffaf1"), Accent: token.Hex("#6b50ff")})
	f := ui.NewFrame(w, h, th.Fit(d))
	f.Begin(time.Unix(1000, 0))
	return f
}

func TestHintsDropLowPriorityFirst(t *testing.T) {
	f := frame(t, 40, 1, token.TrueColor)
	hints := []Hint{{"↑↓", "move", 3}, {"↵", "run", 3}, {"tab", "actions", 1}, {"esc", "close", 2}}
	n := Hints(f, cell.Rect{W: 32, H: 1}, hints, 2)
	got := f.Buf.String()
	if n != 3 || strings.Contains(got, "actions") || !strings.Contains(got, "close") {
		t.Fatalf("drew %d: %q, want the tab hint dropped", n, got)
	}
}

func TestBadgeAndButtonWidths(t *testing.T) {
	for _, d := range []token.Depth{token.TrueColor, token.Color16} {
		f := frame(t, 40, 1, d)
		if w := Badge(f, 0, 0, "done", ui.Success); w != BadgeWidth(f, "done") {
			t.Fatalf("%v: Badge drew %d, BadgeWidth says %d", d, w, BadgeWidth(f, "done"))
		}
		if w := Button(f, 0, 0, "Start", Primary, 0); w != ButtonWidth("Start") {
			t.Fatalf("%v: Button drew %d, ButtonWidth says %d", d, w, ButtonWidth("Start"))
		}
	}
}

type row struct {
	name    string
	section bool
}

func newList() *List[row] {
	rows := []row{{"Working", true}, {"build", false}, {"review", false}, {"Done", true}, {"docs", false}, {"triage", false}, {"fonts", false}}
	l := &List[row]{
		Items:   func(i int) row { return rows[i] },
		Len:     func() int { return len(rows) },
		Section: func(i int) (string, bool) { return rows[i].name, rows[i].section },
		ID:      hit.Key("test.list"),
		Focused: true,
		Sticky:  true,
	}
	return l
}

func drawRow(f *ui.Frame, r cell.Rect, it row, st token.State) {
	Dot(f, r.X+2, r.Y, ui.Info)
	f.Text(r.X+4, r.Y, it.name, f.Style(ui.TextInk, 0), r.W-6)
	Badge(f, r.X+14, r.Y, "working", ui.Info)
}

func TestListDraw(t *testing.T) {
	f := frame(t, 30, 4, token.TrueColor)
	l := newList()
	l.Jump(0)
	l.Draw(f, cell.Rect{W: 30, H: 4}, drawRow)
	lines := strings.Split(f.Buf.String(), "\n")
	if !strings.Contains(lines[0], "Working") || !strings.Contains(lines[1], "build") {
		t.Fatalf("frame:\n%s", f.Buf.String())
	}
	if c := f.Buf.At(0, 1); c.Rune != uint32(f.Glyph.Bar) {
		t.Fatalf("no focus bar on the cursor row: %q", rune(c.Rune))
	}
	if r, ok := f.Hits.At(5, 2); !ok || r.Index != 2 || r.Kind != hit.Row {
		t.Fatalf("hit at row 2 = %+v %v", r, ok)
	}
	l.Update(ui.Key("end"))
	f.Begin(time.Unix(1000, 0))
	l.Draw(f, cell.Rect{W: 30, H: 4}, drawRow)
	if lines := strings.Split(f.Buf.String(), "\n"); !strings.Contains(lines[0], "Done") || !strings.Contains(lines[3], "fonts") {
		t.Fatalf("after end, want the sticky Done header and fonts:\n%s", f.Buf.String())
	}
}

func TestListBarGlides(t *testing.T) {
	f := frame(t, 30, 6, token.TrueColor)
	l := newList()
	l.Jump(1)
	l.Draw(f, cell.Rect{W: 30, H: 6}, drawRow)
	l.Update(ui.Key("end"))
	start := f.Now
	f.Begin(start.Add(16 * time.Millisecond))
	l.Draw(f, cell.Rect{W: 30, H: 6}, drawRow)
	if _, _, ok := f.End(); !ok {
		t.Fatal("a moving focus bar asked for no frame")
	}
	f.Begin(start.Add(2 * time.Second))
	l.Draw(f, cell.Rect{W: 30, H: 6}, drawRow)
	f.Begin(start.Add(2*time.Second + 16*time.Millisecond))
	l.Draw(f, cell.Rect{W: 30, H: 6}, drawRow)
	if _, _, ok := f.End(); ok {
		t.Fatal("a settled focus bar still asks for frames")
	}
}

// Every part draws without allocating once its styles are warm.
func TestWarmPartsDoNotAllocate(t *testing.T) {
	for _, d := range []token.Depth{token.TrueColor, token.Color256, token.Color16} {
		f := frame(t, 100, 20, d)
		l := newList()
		spark := []float64{1, 3, 2, 5, 4, 6, 8, 7}
		start := f.Now
		hints := []Hint{{"↑↓", "move", 2}, {"esc", "close", 1}}
		draw := func() {
			f.Begin(start.Add(time.Second))
			p := Card(f, cell.Rect{X: 1, Y: 1, W: 60, H: 16}, token.Surface)
			Badge(f, 2, 2, "needs you", ui.Warning)
			Dot(f, 14, 2, ui.Danger)
			Kbd(f, 16, 2, "ctrl b")
			Hints(f, cell.Rect{X: 2, Y: 3, W: 40, H: 1}, hints, 2)
			Button(f, 2, 4, "Start agent", Primary, token.Focused)
			Button(f, 18, 4, "Cancel", Secondary, token.Hover)
			Checkbox(f, 2, 5, "Start in a new worktree", true, 0)
			Switch(f, 2, 6, "Follow the theme", false, 0)
			Separator(f, cell.Rect{X: 2, Y: 7, W: 40, H: 1})
			Progress(f, 2, 8, 30, 0.62, ui.Accent)
			Indeterminate(f, 2, 9, 30, start, ui.Info)
			Spinner(f, 2, 10, start, ui.Accent)
			Sparkline(f, 4, 10, 8, spark, ui.Info)
			l.Draw(f, cell.Rect{X: 62, Y: 1, W: 30, H: 6}, drawRow)
			Empty{Icon: 'x', Title: "No messages", Body: "Agents write here.", Hint: Hint{Key: "n", Label: "new"}}.Draw(f, cell.Rect{X: 62, Y: 8, W: 30, H: 8})
			f.Restore(p)
			f.End()
		}
		draw()
		if n := testing.AllocsPerRun(50, draw); n != 0 {
			t.Fatalf("%v: warm parts allocate %v times", d, n)
		}
	}
}

func BenchmarkParts(b *testing.B) {
	f := frame(b, 132, 40, token.TrueColor)
	start := f.Now
	spark := []float64{1, 3, 2, 5, 4, 6, 8, 7, 5, 6, 7, 8, 9, 7, 6, 5}
	l := newList()
	parts := []struct {
		name string
		draw func()
	}{
		{"Card", func() { Card(f, cell.Rect{X: 2, Y: 2, W: 40, H: 30}, token.Surface) }},
		{"Badge", func() { Badge(f, 2, 2, "needs you", ui.Warning) }},
		{"Kbd", func() { Kbd(f, 2, 2, "ctrl b") }},
		{"Hints", func() {
			Hints(f, cell.Rect{X: 2, Y: 3, W: 60, H: 1}, []Hint{{"↑↓", "move", 2}, {"↵", "run", 2}, {"esc", "close", 1}}, 2)
		}},
		{"Button", func() { Button(f, 2, 4, "Start agent", Primary, 0) }},
		{"Checkbox", func() { Checkbox(f, 2, 5, "Start in a new worktree", true, 0) }},
		{"Progress", func() { Progress(f, 2, 8, 40, 0.62, ui.Accent) }},
		{"Spinner", func() { Spinner(f, 2, 10, start, ui.Accent) }},
		{"Sparkline", func() { Sparkline(f, 4, 10, 16, spark, ui.Info) }},
		{"List", func() { f.Begin(start); l.Draw(f, cell.Rect{X: 62, Y: 1, W: 40, H: 7}, drawRow) }},
	}
	for _, p := range parts {
		b.Run(p.name, func(b *testing.B) {
			b.ReportAllocs()
			p.draw()
			for b.Loop() {
				p.draw()
			}
		})
	}
}
