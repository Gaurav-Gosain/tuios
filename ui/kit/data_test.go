package kit

import (
	"cmp"
	"image/color"
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func testFrame(w, h int, d token.Depth) *ui.Frame {
	t := token.MustDerive(token.Seeds{
		Ground: color.RGBA{0x1a, 0x1b, 0x26, 255},
		Ink:    color.RGBA{0xc0, 0xca, 0xf5, 255},
		Accent: color.RGBA{0xbb, 0x9a, 0xf7, 255},
	})
	f := ui.NewFrame(w, h, t.Fit(d))
	f.Motion = motion.Off
	f.Begin(time.Unix(1000, 0))
	return f
}

func rowText(f *ui.Frame, y int) string {
	var b strings.Builder
	for x := range f.Buf.W {
		c := f.Buf.At(x, y)
		if c.Width == 0 {
			continue
		}
		b.WriteRune(rune(c.Rune))
	}
	return strings.TrimRight(b.String(), " ")
}

type item struct {
	name string
	size int
	text string
}

var items = []item{{"alpha", 30, "30"}, {"beta", 5, "5"}, {"gamma", 120, "120"}, {"delta", 7, "7"}, {"epsilon", 64, "64"}, {"zeta", 1, "1"}}

func newTable() *Table[item] {
	return &Table[item]{
		ID: hit.Key("t"),
		Columns: []Column[item]{
			{Title: "Name", Text: func(it item) string { return it.name }, Compare: func(a, b item) int { return cmp.Compare(a.name, b.name) }},
			{Title: "Size", Width: 6, Text: func(it item) string { return it.text }, Compare: func(a, b item) int { return cmp.Compare(a.size, b.size) }},
		},
		Row: func(i int) item { return items[i] },
		Len: func() int { return len(items) },
	}
}

func TestTableDrawAndSort(t *testing.T) {
	f := testFrame(30, 5, token.TrueColor)
	tb := newTable()
	tb.Draw(f, cell.Rect{W: 30, H: 5})
	if got := rowText(f, 0); !strings.Contains(got, "Name") || !strings.HasSuffix(got, "Size") {
		t.Fatalf("head %q", got)
	}
	if got := strings.TrimRight(rowText(f, 1), " ┃"); !strings.HasPrefix(strings.TrimSpace(got), "alpha") || !strings.HasSuffix(got, "30") {
		t.Fatalf("first row %q: numbers go to the end", got)
	}
	tb.Update(ui.Key("l"))
	tb.Update(ui.Key("s"))
	f.Begin(f.Now)
	tb.Draw(f, cell.Rect{W: 30, H: 5})
	if tb.Index(0) != 5 {
		t.Fatalf("sorted by size: first row is model row %d", tb.Index(0))
	}
	if tb.Current() != 0 {
		t.Fatalf("cursor left alpha: model index %d", tb.Current())
	}
	tb.Update(ui.Key("s"))
	f.Begin(f.Now)
	tb.Draw(f, cell.Rect{W: 30, H: 5})
	if tb.Index(0) != 2 {
		t.Fatalf("sorted from the largest: first row is model row %d", tb.Index(0))
	}
	if a := tb.Update(ui.Key("enter")); a.Kind != ui.Activate || a.Index != 0 {
		t.Fatalf("enter: %+v, want activate alpha", a)
	}
}

func TestTableKeysAndPointer(t *testing.T) {
	f := testFrame(30, 4, token.TrueColor)
	tb := newTable()
	tb.Draw(f, cell.Rect{W: 30, H: 4})
	if a := tb.Update(ui.Key("end")); a.Kind != ui.Select || a.Index != 5 {
		t.Fatalf("end: %+v", a)
	}
	f.Begin(f.Now)
	tb.Draw(f, cell.Rect{W: 30, H: 4})
	if got := strings.TrimSpace(rowText(f, 3)); !strings.HasPrefix(got, "zeta") {
		t.Fatalf("the cursor row is not in view: %q", got)
	}
	tb.Update(ui.Key("home"))
	f.Begin(f.Now)
	tb.Draw(f, cell.Rect{W: 30, H: 4})
	click := ui.Click(5, 2)
	if a := tb.Update(click); a.Kind != ui.Select || a.Index != 1 {
		t.Fatalf("click on row 2: %+v", a)
	}
	click.Mouse.Count = 2
	if a := tb.Update(click); a.Kind != ui.Activate || a.Index != 1 {
		t.Fatalf("double click: %+v", a)
	}
	if a := tb.Update(ui.Click(3, 0)); !a.Used() || tb.Sort != 1 {
		t.Fatalf("click on a head did not sort: %+v sort %d", a, tb.Sort)
	}
}

func TestTableResize(t *testing.T) {
	f := testFrame(40, 4, token.TrueColor)
	tb := newTable()
	tb.Draw(f, cell.Rect{W: 40, H: 4})
	edge := tb.head.X + 2 + tb.xs[0] + tb.widths[0]
	if a := tb.Update(ui.Click(edge, 0)); !a.Used() || tb.resize != 1 {
		t.Fatalf("press on the edge did not grab it: %+v", a)
	}
	tb.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: edge - 6, Y: 0, Action: ui.Motion}})
	tb.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: edge - 6, Y: 0, Action: ui.Release}})
	if tb.resize != 0 || tb.Columns[0].Width != tb.widths[0]-6 {
		t.Fatalf("resize: width %d, was %d", tb.Columns[0].Width, tb.widths[0])
	}
}

func TestTableDropsColumns(t *testing.T) {
	f := testFrame(10, 3, token.TrueColor)
	tb := newTable()
	tb.Draw(f, cell.Rect{W: 10, H: 3})
	if tb.widths[1] != 0 {
		t.Fatalf("a column that cannot fit is drawn: widths %v", tb.widths)
	}
}

type fs map[string][]string

func (p fs) Roots(out []string) []string              { return append(out, p[""]...) }
func (p fs) Children(k string, out []string) []string { return append(out, p[k]...) }
func (p fs) Branch(k string) bool                     { _, ok := p[k]; return ok }

var tree = fs{"": {"src", "go.mod"}, "src": {"src/a.go", "src/b.go"}}

func newTree() *Tree[string] {
	return &Tree[string]{ID: hit.Key("tree"), Source: tree, Focused: true,
		Label: func(k string) string { return k[strings.LastIndexByte(k, '/')+1:] },
		Mark: func(k string) Mark {
			if k == "src/a.go" {
				return Mark{Text: "M", Tone: ui.Warning}
			}
			return Mark{}
		}}
}

func TestTreeFoldAndFade(t *testing.T) {
	f := testFrame(24, 5, token.TrueColor)
	f.Motion = motion.Full
	tr := newTree()
	tr.Draw(f, cell.Rect{W: 24, H: 5})
	if got := rowText(f, 0); !strings.Contains(got, "src") {
		t.Fatalf("row 0 %q", got)
	}
	tr.Update(ui.Key("right"))
	f.Begin(f.Now)
	tr.Draw(f, cell.Rect{W: 24, H: 5})
	if got := rowText(f, 1); !strings.Contains(got, "a.go") || !strings.HasSuffix(got, "M") {
		t.Fatalf("open: row 1 %q", got)
	}
	if _, _, ok := f.End(); !ok {
		t.Fatal("children fade in, but the frame asks for no tick")
	}
	f.Begin(f.Now.Add(time.Second))
	tr.Draw(f, cell.Rect{W: 24, H: 5})
	if _, _, ok := f.End(); ok {
		t.Fatal("a settled tree still asks for ticks")
	}
	if a := tr.Update(ui.Key("down")); a.Kind != ui.Select || a.Index != 1 {
		t.Fatalf("down: %+v", a)
	}
	if a := tr.Update(ui.Key("enter")); a.Kind != ui.Activate {
		t.Fatalf("enter on a leaf: %+v", a)
	}
	tr.Update(ui.Key("left"))
	tr.Update(ui.Key("left"))
	f.Begin(f.Now)
	tr.Draw(f, cell.Rect{W: 24, H: 5})
	if got := rowText(f, 1); !strings.Contains(got, "go.mod") {
		t.Fatalf("closed again: row 1 %q", got)
	}
	f.Begin(f.Now)
	tr.Draw(f, cell.Rect{W: 24, H: 5})
	if a := tr.Update(ui.Click(2, 0)); a.Kind != ui.Select || !tr.IsOpen("src") {
		t.Fatalf("click on the chevron: %+v open %v", a, tr.IsOpen("src"))
	}
}

func TestTabs(t *testing.T) {
	f := testFrame(40, 1, token.TrueColor)
	f.Motion = motion.Full
	tb := &Tabs{ID: hit.Key("tabs"), Items: []Tab{{Label: "One"}, {Label: "Two", Badge: "3"}, {Label: "Three"}}}
	tb.Draw(f, cell.Rect{W: 40, H: 1})
	if got := rowText(f, 0); !strings.Contains(got, "One") || !strings.Contains(got, "Two 3") {
		t.Fatalf("strip %q", got)
	}
	if a := tb.Update(ui.Key("right")); a.Kind != ui.Change || a.Index != 1 {
		t.Fatalf("right: %+v", a)
	}
	if a := tb.Update(ui.Key("3")); a.Kind != ui.Change || a.Index != 2 {
		t.Fatalf("3: %+v", a)
	}
	f.Begin(f.Now)
	tb.Draw(f, cell.Rect{W: 40, H: 1})
	if _, _, ok := f.End(); !ok {
		t.Fatal("the pill does not slide under full motion")
	}
	if a := tb.Update(ui.Click(tb.xs[0]+1, 0)); a.Kind != ui.Change || a.Index != 0 {
		t.Fatalf("click: %+v", a)
	}
}

func TestTabsOverflow(t *testing.T) {
	f := testFrame(20, 1, token.TrueColor)
	tb := &Tabs{ID: hit.Key("tabs"), Items: []Tab{{Label: "Alpha"}, {Label: "Bravo"}, {Label: "Charlie"}, {Label: "Delta"}}, Active: 3}
	tb.Draw(f, cell.Rect{W: 20, H: 1})
	got := rowText(f, 0)
	if !strings.Contains(got, "Delta") || strings.Contains(got, "Alpha") {
		t.Fatalf("the active tab is not in view: %q", got)
	}
	if tb.left.Empty() {
		t.Fatal("no arrow for the hidden tabs")
	}
	if a := tb.Update(ui.Click(tb.left.X, 0)); a.Kind != ui.Change {
		t.Fatalf("left arrow: %+v", a)
	}
}

func TestScrollArea(t *testing.T) {
	f := testFrame(20, 5, token.TrueColor)
	s := &Scroll{ID: hit.Key("s")}
	s.Content = 50
	var first int
	draw := func() {
		f.Begin(f.Now.Add(time.Second))
		s.Draw(f, cell.Rect{W: 20, H: 5}, func(f *ui.Frame, r cell.Rect, n int) { first = n })
	}
	draw()
	if s.track.Empty() {
		t.Fatal("no bar for long content")
	}
	s.Update(ui.Key("pgdown"))
	draw()
	if first != 3 {
		t.Fatalf("page down: first %d, want 3", first)
	}
	if c := f.Buf.At(0, 4); c.Rune == ' ' || c.Rune == 0 {
		t.Fatal("no edge rule on the last row while more content is below")
	}
	s.Update(ui.Click(19, 4))
	draw()
	if first <= 3 {
		t.Fatalf("click on the track below the thumb did not page: %d", first)
	}
	s.Update(ui.Key("home"))
	draw()
	s.Update(ui.Click(19, 0))
	s.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 19, Y: 4, Action: ui.Motion}})
	s.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 19, Y: 4, Action: ui.Release}})
	draw()
	if first != s.Max() {
		t.Fatalf("thumb drag to the end: first %d, max %d", first, s.Max())
	}
	if c := f.Buf.At(0, 4); c.Rune != ' ' && c.Rune != 0 {
		t.Fatalf("edge rule %q shows at the end", rune(c.Rune))
	}
	s.Content = 3
	draw()
	if !s.track.Empty() {
		t.Fatal("a bar shows for content that fits")
	}
}

func TestSplit(t *testing.T) {
	f := testFrame(41, 10, token.TrueColor)
	f.Motion = motion.Off
	s := &Split{ID: hit.Key("split")}
	a, b := s.Layout(f, cell.Rect{W: 41, H: 10})
	if a.W != 20 || b.X != 21 || b.W != 20 {
		t.Fatalf("half: %+v %+v", a, b)
	}
	s.Update(ui.Click(20, 3))
	s.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 10, Y: 3, Action: ui.Motion}})
	s.Update(ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 10, Y: 3, Action: ui.Release}})
	a, _ = s.Layout(f, cell.Rect{W: 41, H: 10})
	if a.W != 10 {
		t.Fatalf("drag: left width %d, want 10", a.W)
	}
	s.Focused = true
	s.Update(ui.Key("shift+right"))
	a, _ = s.Layout(f, cell.Rect{W: 41, H: 10})
	if a.W != 15 {
		t.Fatalf("shift+right: %d, want 15", a.W)
	}
	s.Update(ui.Key("home"))
	a, _ = s.Layout(f, cell.Rect{W: 41, H: 10})
	if a.W != 4 {
		t.Fatalf("home: %d, want the minimum 4", a.W)
	}
	dbl := ui.Click(a.W, 3)
	dbl.Mouse.Count = 2
	s.Update(dbl)
	a, _ = s.Layout(f, cell.Rect{W: 41, H: 10})
	if a.W != 20 {
		t.Fatalf("double click reset: %d", a.W)
	}
}

func TestStatusBarCollapse(t *testing.T) {
	bar := &StatusBar{ID: hit.Key("bar"),
		Left:  []StatusItem{{Text: "crew", Pill: true, Priority: 9, Click: true}, {Key: "?", Text: "help", Priority: 2}},
		Right: []StatusItem{{Text: "2 working", Short: "2", Dot: true, Tone: ui.Info, Priority: 5}, {Text: "12:40", Priority: 1}},
	}
	f := testFrame(60, 1, token.TrueColor)
	bar.Draw(f, cell.Rect{W: 60, H: 1})
	got := rowText(f, 0)
	for _, want := range []string{"crew", "help", "2 working", "12:40"} {
		if !strings.Contains(got, want) {
			t.Fatalf("wide bar %q lacks %q", got, want)
		}
	}
	f = testFrame(22, 1, token.TrueColor)
	bar.Draw(f, cell.Rect{W: 22, H: 1})
	got = rowText(f, 0)
	if strings.Contains(got, "12:40") || strings.Contains(got, "help") || !strings.Contains(got, "crew") {
		t.Fatalf("narrow bar %q: low priority items stay", got)
	}
	if a := bar.Update(ui.Click(bar.xs[0]+1, 0)); a.Kind != ui.Activate || a.Index != 0 {
		t.Fatalf("click on the pill: %+v", a)
	}
}

// Each Draw is held to no allocations once warm.
func TestDrawAllocs(t *testing.T) {
	for _, d := range []token.Depth{token.TrueColor, token.Color256, token.Color16} {
		f := testFrame(80, 24, d)
		tb, tr := newTable(), newTree()
		tr.SetOpen("src", true)
		tabs := &Tabs{ID: hit.Key("tabs"), Items: []Tab{{Label: "One"}, {Label: "Two", Badge: "3"}}}
		sc := &Scroll{ID: hit.Key("s")}
		sc.Content = 100
		sp := &Split{ID: hit.Key("sp")}
		bar := &StatusBar{ID: hit.Key("bar"), Left: []StatusItem{{Text: "crew", Pill: true}, {Key: "?", Text: "help"}}, Right: []StatusItem{{Text: "ok", Dot: true, Tone: ui.Success}}}
		content := func(f *ui.Frame, r cell.Rect, n int) {}
		draw := func() {
			f.Begin(f.Now.Add(16 * time.Millisecond))
			a, b := sp.Layout(f, cell.Rect{W: 80, H: 22})
			tb.Draw(f, a)
			tr.Draw(f, cell.Rect{X: b.X, Y: 1, W: b.W, H: 8})
			sc.Draw(f, cell.Rect{X: b.X, Y: 10, W: b.W, H: 10}, content)
			tabs.Draw(f, cell.Rect{X: b.X, Y: 0, W: b.W, H: 1})
			bar.Draw(f, cell.Rect{Y: 23, W: 80, H: 1})
			f.End()
		}
		draw()
		draw()
		if n := testing.AllocsPerRun(50, draw); n != 0 {
			t.Errorf("depth %s: %v allocations per frame", d, n)
		}
	}
}

func BenchmarkTableDraw(b *testing.B) {
	f := testFrame(80, 24, token.TrueColor)
	tb := newTable()
	tb.Sort = 2
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(f.Now)
		tb.Draw(f, cell.Rect{W: 80, H: 24})
	}
}

func BenchmarkTreeDraw(b *testing.B) {
	f := testFrame(40, 24, token.TrueColor)
	tr := newTree()
	tr.SetOpen("src", true)
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(f.Now)
		tr.Draw(f, cell.Rect{W: 40, H: 24})
	}
}

func BenchmarkTabsDraw(b *testing.B) {
	f := testFrame(60, 1, token.TrueColor)
	tb := &Tabs{ID: hit.Key("tabs"), Items: []Tab{{Label: "Files", Badge: "7"}, {Label: "Agents", Badge: "2", Tone: ui.Warning}, {Label: "Panes"}, {Label: "Logs"}}}
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(f.Now)
		tb.Draw(f, cell.Rect{W: 60, H: 1})
	}
}

func BenchmarkScrollDraw(b *testing.B) {
	f := testFrame(40, 24, token.TrueColor)
	s := &Scroll{ID: hit.Key("s")}
	s.Content = 1000
	content := func(f *ui.Frame, r cell.Rect, n int) {}
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(f.Now)
		s.Draw(f, cell.Rect{W: 40, H: 24}, content)
	}
}

func BenchmarkSplitLayout(b *testing.B) {
	f := testFrame(80, 24, token.TrueColor)
	s := &Split{ID: hit.Key("sp")}
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(f.Now)
		s.Layout(f, cell.Rect{W: 80, H: 24})
	}
}

func BenchmarkStatusBarDraw(b *testing.B) {
	f := testFrame(80, 1, token.TrueColor)
	bar := &StatusBar{ID: hit.Key("bar"),
		Left:  []StatusItem{{Text: "crew", Pill: true, Priority: 9}, {Key: "ctrl b", Text: "prefix", Priority: 5}, {Key: "?", Text: "help", Priority: 3}},
		Right: []StatusItem{{Text: "2 working", Short: "2", Dot: true, Tone: ui.Info, Priority: 6}, {Text: "12:40", Priority: 1}},
	}
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(f.Now)
		bar.Draw(f, cell.Rect{W: 80, H: 1})
	}
}
