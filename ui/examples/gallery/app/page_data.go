package app

import (
	"cmp"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "table", Order: 20, New: newTableDemo})
	register(Page{Name: "tree", Order: 21, New: newTreeDemo})
	register(Page{Name: "tabs", Order: 22, New: newTabsDemo})
	register(Page{Name: "scroll", Order: 23, New: newScrollDemo})
	register(Page{Name: "split", Order: 24, New: newSplitDemo})
	register(Page{Name: "status bar", Order: 25, New: newStatusDemo})
}

func shotHover(f *ui.Frame, id hit.ID) {
	if f.Now.Equal(ShotTime) {
		f.Hover = id
	}
}

func cardIn(f *ui.Frame, r cell.Rect) cell.Rect {
	if f.Flat() {
		r.X++
		r.W -= 2
	}
	return r
}

func title(f *ui.Frame, r cell.Rect, s, note string) {
	f.TextCut(r.X+2, r.Y, s, f.Style(ui.TextStrong, 0), r.W-4)
	if note != "" && ui.Width(s)+ui.Width(note)+6 <= r.W {
		f.TextR(r.X+r.W-2, r.Y, note, f.Style(ui.TextFaint, 0))
	}
}

type run struct{ name, branch, status, time string }

var runs = []run{
	{"e2e/tui", "main", "passed", "4m 12s"},
	{"unit", "fix/focus-ring", "passed", "1m 03s"},
	{"lint", "feat/kit-tokens", "running", "0m 41s"},
	{"bench", "perf/cell-encode", "passed", "6m 55s"},
	{"e2e/tui", "fix/palette-hover", "failed", "3m 20s"},
	{"size", "main", "passed", "0m 18s"},
	{"unit", "fix/header-focus-ring-when-pane-closes", "passed", "1m 10s"},
	{"docs", "docs/kit", "queued", "-"},
	{"fuzz", "main", "passed", "9m 02s"},
	{"race", "fix/clock-wake", "passed", "5m 47s"},
	{"e2e/web", "main", "failed", "2m 31s"},
	{"vet", "feat/tabs", "passed", "0m 09s"},
	{"unit", "feat/tree", "passed", "1m 15s"},
	{"bench", "perf/tabs", "running", "2m 02s"},
	{"e2e/tui", "fix/scroll-thumb", "passed", "4m 40s"},
	{"unit", "feat/split", "passed", "1m 01s"},
	{"lint", "main", "passed", "0m 38s"},
	{"size", "feat/status-bar", "passed", "0m 20s"},
}

func statusTone(s string) ui.Tone {
	switch s {
	case "passed":
		return ui.Success
	case "failed":
		return ui.Danger
	case "running":
		return ui.Info
	}
	return ui.Neutral
}

var (
	demoDot  = ui.DefineSlot("gallery.status.dot", ui.Spec{Fg: ui.Mark, Bg: ui.Fill})
	demoIdle = ui.DefineSlot("gallery.status.idle", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
)

func runColumns() []kit.Column[run] {
	return []kit.Column[run]{
		{Title: "Run", Width: 8, Priority: 2, Text: func(r run) string { return r.name }, Compare: func(a, b run) int { return cmp.Compare(a.name, b.name) }},
		{Title: "Branch", Min: 8, Ink: kit.InkMuted, Text: func(r run) string { return r.branch }, Compare: func(a, b run) int { return cmp.Compare(a.branch, b.branch) }},
		{Title: "Status", Width: 10, Priority: 1, Text: func(r run) string { return r.status }, Compare: func(a, b run) int { return cmp.Compare(a.status, b.status) },
			Draw: func(f *ui.Frame, rc cell.Rect, r run) {
				tone := statusTone(r.status)
				ds := f.Style(demoDot.Tone(tone), 0)
				if tone == ui.Neutral {
					ds = f.Style(demoIdle, 0)
				}
				f.Set(rc.X, rc.Y, f.Glyph.Dot, ds)
				f.Text(rc.X+2, rc.Y, r.status, f.Style(ui.TextInk, 0), rc.W-2)
			}},
		{Title: "Time", Width: 7, Priority: 2, Ink: kit.InkMuted, Text: func(r run) string { return r.time }, Compare: func(a, b run) int { return cmp.Compare(a.time, b.time) }},
	}
}

type tableDemo struct {
	main, quiet kit.Table[run]
	focus       int
	cols, rows  []cell.Rect
}

var tableNotes = []string{"Up, down, page, home, end move.", "Left and right pick a column.", "s sorts it: up, down, off.", "Click a head to sort.", "Drag a head edge to resize.", "[ and ] move the focus."}

func newTableDemo() Demo {
	d := &tableDemo{}
	d.main = kit.Table[run]{ID: hit.Key("gallery.table"), Columns: runColumns(), Focused: true,
		Row: func(i int) run { return runs[i] }, Len: func() int { return len(runs) }, Cursor: 2, Sort: 4, Desc: true}
	d.quiet = kit.Table[run]{ID: hit.Key("gallery.table.quiet"), Columns: runColumns(),
		Row: func(i int) run { return runs[i] }, Len: func() int { return len(runs) }, Cursor: 1}
	return d
}

func (d *tableDemo) Update(ev ui.Event) ui.Action {
	if ev.Is("left") && ev.Kind == ui.KeyEvent && d.main.Col == 0 && d.focus == 1 {
		d.focus = 0
	}
	if ev.Is("]") || ev.Is("[") {
		d.focus = 1 - d.focus
		d.main.Focused, d.quiet.Focused = d.focus == 0, d.focus == 1
		return ui.Action{Kind: ui.Handled}
	}
	if a := d.main.Update(ev); a.Used() && (d.focus == 0 || ev.Kind == ui.MouseEvent) {
		return a
	}
	if d.focus == 1 || ev.Kind == ui.MouseEvent {
		return d.quiet.Update(ev)
	}
	return ui.Action{}
}

var (
	tableColItems = [2]layout.Item{{Min: 40, Grow: 3, Priority: 3}, {Min: 28, Max: 48, Grow: 2, Priority: 1}}
	treeColItems  = [3]layout.Item{{Min: 30, Max: 48, Grow: 2, Priority: 3}, {Min: 26, Max: 36, Grow: 1, Priority: 1}, {Min: 24, Grow: 1, Priority: 2}}
	tabsNotes     = []string{"Left and right, or 1 to 9, pick a tab.", "The pill slides to it.", "Arrows show tabs that do not fit."}
	scrollCols    = [2]layout.Item{{Min: 30, Grow: 1, Priority: 2}, {Min: 30, Grow: 1, Priority: 1}}
	splitRows     = [2]layout.Item{{Min: 7, Max: 12, Grow: 1, Priority: 2}, {Min: 6, Grow: 1, Priority: 1}}
	splitCols     = [3]layout.Item{{Min: 22, Grow: 1, Priority: 3}, {Min: 22, Grow: 1, Priority: 2}, {Min: 22, Grow: 1, Priority: 1}}
)

func (d *tableDemo) Draw(f *ui.Frame, r cell.Rect) {
	shotHover(f, d.main.ID.Sub(4))
	d.cols = layout.Row(layout.Inset(r, 0, 2, 0, 2), 2, tableColItems[:], d.cols)
	A := d.cols[0]
	A.H = min(A.H, len(runs)+6)
	prev := kit.Card(f, A, token.Surface)
	title(f, A, "Recent runs", "sorted by time, focused")
	d.main.Draw(f, cardIn(f, cell.Rect{X: A.X, Y: A.Y + 2, W: A.W, H: A.H - 3}))
	f.Restore(prev)
	if d.cols[1].Empty() {
		return
	}
	n := paraRows(d.cols[1].W-4, tableNotes)
	rowItems := [2]layout.Item{{Min: 7, Max: 14, Grow: 1, Priority: 2}, {Min: n, Max: n, Priority: 1}}
	d.rows = layout.Column(d.cols[1], 2, rowItems[:], d.rows)
	if B := d.rows[0]; !B.Empty() {
		prev = kit.Card(f, B, token.Surface)
		title(f, B, "Narrow", "no focus")
		d.quiet.Draw(f, cardIn(f, cell.Rect{X: B.X, Y: B.Y + 2, W: B.W, H: B.H - 3}))
		f.Restore(prev)
	}
	if C := d.rows[1]; !C.Empty() {
		prev = kit.Card(f, C, token.Surface)
		para(f, layout.Inset(C, 0, 2, 0, 2), tableNotes, ui.TextMuted)
		f.Restore(prev)
	}
}

type files map[string][]string

func (p files) Roots(out []string) []string              { return append(out, p[""]...) }
func (p files) Children(k string, out []string) []string { return append(out, p[k]...) }
func (p files) Branch(k string) bool                     { _, ok := p[k]; return ok }

var repo = files{
	"":            {"ui", "cell", "cellstr", "docs", "go.mod", "README.md"},
	"ui":          {"ui/behavior", "ui/kit", "ui/token", "ui/motion", "ui/frame.go"},
	"ui/behavior": {"ui/behavior/list.go", "ui/behavior/tree.go", "ui/behavior/scroll.go"},
	"ui/kit":      {"ui/kit/parts.go", "ui/kit/table.go", "ui/kit/tabs.go", "ui/kit/tree.go", "ui/kit/old_menu.go"},
	"ui/token":    {"ui/token/fit.go", "ui/token/theme.go"},
	"ui/motion":   {"ui/motion/spring.go"},
	"cell":        {"cell/buffer.go", "cell/encode.go"},
	"cellstr":     {"cellstr/cut.go"},
	"docs":        {"docs/kit.md"},
}

var marks = map[string]kit.Mark{
	"ui/behavior/tree.go":   {Text: "A", Tone: ui.Success},
	"ui/behavior/scroll.go": {Text: "A", Tone: ui.Success},
	"ui/kit/table.go":       {Text: "A", Tone: ui.Success},
	"ui/kit/tabs.go":        {Text: "M", Tone: ui.Warning},
	"ui/kit/tree.go":        {Text: "M", Tone: ui.Warning},
	"ui/kit/old_menu.go":    {Text: "D", Tone: ui.Danger},
	"ui/frame.go":           {Text: "M", Tone: ui.Warning},
}

func newFileTree(id string) kit.Tree[string] {
	t := kit.Tree[string]{ID: hit.Key(id), Source: repo,
		Label: func(k string) string { return k[strings.LastIndexByte(k, '/')+1:] },
		Mark:  func(k string) kit.Mark { return marks[k] }}
	for _, k := range []string{"ui", "ui/kit", "ui/behavior", "docs"} {
		t.SetOpen(k, true)
	}
	t.Build(repo)
	return t
}

type treeDemo struct {
	tree, small kit.Tree[string]
	cols        []cell.Rect
}

var treeNotes = []string{"Right opens, left closes.", "Left on a leaf goes up.", "Enter folds or opens a file.", "Click a chevron to fold.", "Children fade in."}

func newTreeDemo() Demo {
	d := &treeDemo{tree: newFileTree("gallery.tree"), small: newFileTree("gallery.tree.small")}
	d.tree.Focused = true
	d.tree.Select("ui/kit/tabs.go")
	d.small.Select("ui/behavior/scroll.go")
	return d
}

func (d *treeDemo) Update(ev ui.Event) ui.Action {
	if a := d.tree.Update(ev); a.Used() {
		return a
	}
	return d.small.Update(ev)
}

func (d *treeDemo) Draw(f *ui.Frame, r cell.Rect) {
	shotHover(f, d.tree.ID.Sub(3))
	d.cols = layout.Row(layout.Inset(r, 0, 2, 0, 2), 2, treeColItems[:], d.cols)
	A := d.cols[0]
	A.H = min(A.H, 24)
	prev := kit.Card(f, A, token.Surface)
	title(f, A, "Files", "7 changed")
	d.tree.Draw(f, cardIn(f, cell.Rect{X: A.X, Y: A.Y + 2, W: A.W, H: A.H - 3}))
	f.Restore(prev)
	if B := d.cols[1]; !B.Empty() {
		B.H = min(B.H, 12)
		prev = kit.Card(f, B, token.Surface)
		title(f, B, "Short, no focus", "")
		d.small.Draw(f, cardIn(f, cell.Rect{X: B.X, Y: B.Y + 2, W: B.W, H: B.H - 3}))
		f.Restore(prev)
	}
	if C := d.cols[2]; !C.Empty() {
		C.H = min(C.H, paraRows(C.W-4, treeNotes))
		prev = kit.Card(f, C, token.Surface)
		para(f, layout.Inset(C, 0, 2, 0, 2), treeNotes, ui.TextMuted)
		f.Restore(prev)
	}
}

type tabsDemo struct {
	main, badges, over kit.Tabs
}

func newTabsDemo() Demo {
	d := &tabsDemo{}
	d.main = kit.Tabs{ID: hit.Key("gallery.tabs.main"), Focused: true, Items: []kit.Tab{{Label: "Agents"}, {Label: "Panes"}, {Label: "Files"}, {Label: "Logs"}}}
	d.badges = kit.Tabs{ID: hit.Key("gallery.tabs.badges"), Active: 1, Items: []kit.Tab{{Label: "Inbox", Badge: "12"}, {Label: "Needs you", Badge: "2", Tone: ui.Warning}, {Label: "Failed", Badge: "1", Tone: ui.Danger}, {Label: "Done", Badge: "40", Tone: ui.Success}}}
	d.over = kit.Tabs{ID: hit.Key("gallery.tabs.over"), Active: 5, Items: []kit.Tab{{Label: "General"}, {Label: "Appearance"}, {Label: "Keys"}, {Label: "Mouse"}, {Label: "Agents"}, {Label: "Hosts", Badge: "1", Tone: ui.Danger}, {Label: "Plugins"}, {Label: "About"}}}
	return d
}

func (d *tabsDemo) Update(ev ui.Event) ui.Action {
	for _, t := range []*kit.Tabs{&d.main, &d.badges, &d.over} {
		if ev.Kind == ui.KeyEvent && !t.Focused {
			continue
		}
		if a := t.Update(ev); a.Used() {
			return a
		}
	}
	return ui.Action{}
}

func (d *tabsDemo) Draw(f *ui.Frame, r cell.Rect) {
	shotHover(f, d.badges.ID.Sub(3))
	A := cell.Rect{X: r.X + 2, Y: r.Y, W: min(64, r.W-4), H: min(r.H, 19)}
	prev := kit.Card(f, A, token.Surface)
	y, w := A.Y+1, A.W-4
	f.TextCut(A.X+2, y, "Focused", f.Style(ui.TextMuted, 0), w)
	d.main.Draw(f, cell.Rect{X: A.X + 2, Y: y + 2, W: w, H: 1})
	y += 5
	f.TextCut(A.X+2, y, "Badges, pointer on Done", f.Style(ui.TextMuted, 0), w)
	d.badges.Draw(f, cell.Rect{X: A.X + 2, Y: y + 2, W: w, H: 1})
	y += 5
	f.TextCut(A.X+2, y, "Too many to fit", f.Style(ui.TextMuted, 0), w)
	d.over.Draw(f, cell.Rect{X: A.X + 2, Y: y + 2, W: min(40, w), H: 1})
	y += 4
	para(f, cell.Rect{X: A.X + 2, Y: y, W: w, H: A.Y + A.H - y}, tabsNotes, ui.TextMuted)
	f.Restore(prev)
}

var logLines = []string{
	"12:01 build   started on main",
	"12:01 build   go test ./ui/...",
	"12:02 review  asked: keep the hover?",
	"12:03 docs    wrote the kit page",
	"12:04 build   ok  tuios.dev/ui/token",
	"12:04 build   ok  tuios.dev/ui/motion",
	"12:05 build   ok  tuios.dev/ui/behavior",
	"12:06 ci      queued e2e/tui",
	"12:07 ci      e2e/tui shard 1 of 4",
	"12:08 ci      e2e/tui shard 2 of 4",
	"12:09 triage  went idle",
	"12:10 build   ok  tuios.dev/ui/kit",
	"12:11 review  approved the tabs",
	"12:12 ci      e2e/tui shard 3 of 4",
	"12:13 ci      e2e/tui shard 4 of 4",
	"12:14 ci      passed in 4m 12s",
	"12:15 build   pushed 3 commits",
	"12:16 docs    finished the tree page",
	"12:17 build   bench: 0 allocs",
	"12:18 build   frames at 3 themes",
	"12:19 review  looks right",
	"12:20 build   waiting for the lead",
}

func logLine(f *ui.Frame, x, y, w int, l string) {
	f.Text(x, y, l[:5], f.Style(ui.TextFaint, 0), 5)
	f.Text(x+6, y, l[6:13], f.Style(ui.TextInk, 0), 7)
	f.TextCut(x+14, y, l[14:], f.Style(ui.TextMuted, 0), w-14)
}

type scrollDemo struct {
	log, top   kit.Scroll
	focus      int
	rows, cols []cell.Rect
}

var scrollNotes = []string{"The bar shows only when the text is longer than the view.", "Page keys, home and end, and the wheel scroll. Drag the thumb, or click the track to page.", "In follow mode new lines pull the view down. Scroll up to pause it.", "[ and ] move the focus."}

func newScrollDemo() Demo {
	d := &scrollDemo{log: kit.Scroll{ID: hit.Key("gallery.scroll.log")}, top: kit.Scroll{ID: hit.Key("gallery.scroll.top")}}
	d.log.Follow = true
	d.log.Content = len(logLines)
	d.top.Content = len(logLines)
	return d
}

func (d *scrollDemo) Update(ev ui.Event) ui.Action {
	if ev.Is("[") || ev.Is("]") {
		d.focus = 1 - d.focus
		return ui.Action{Kind: ui.Handled}
	}
	if ev.Kind == ui.MouseEvent {
		if a := d.log.Update(ev); a.Used() {
			return a
		}
		return d.top.Update(ev)
	}
	if d.focus == 0 {
		return d.log.Update(ev)
	}
	return d.top.Update(ev)
}

func (d *scrollDemo) Draw(f *ui.Frame, r cell.Rect) {
	shotHover(f, d.top.ID.Sub(0))
	in := layout.Inset(r, 0, 2, 0, 2)
	n := paraRows(in.W-4, scrollNotes)
	rowItems := [2]layout.Item{{Min: 7, Max: 16, Grow: 1, Priority: 2}, {Min: n, Max: n, Priority: 1}}
	d.rows = layout.Column(in, 2, rowItems[:], d.rows)
	d.cols = layout.Row(d.rows[0], 2, scrollCols[:], d.cols)
	for i, s := range [2]*kit.Scroll{&d.log, &d.top} {
		C := d.cols[i]
		if C.Empty() {
			continue
		}
		prev := kit.Card(f, C, token.Surface)
		name, note := "Activity", "following the tail"
		if i == 1 {
			name, note = "From the top", "pointer on the bar"
			if !s.Following() && s.Offset == 0 && f.Now.Equal(ShotTime) {
				s.To(4)
			}
		}
		title(f, C, name, note)
		s.Draw(f, cardIn(f, cell.Rect{X: C.X, Y: C.Y + 2, W: C.W, H: C.H - 3}), func(f *ui.Frame, rc cell.Rect, first int) {
			for y := range rc.H {
				if first+y < len(logLines) {
					logLine(f, rc.X+2, rc.Y+y, rc.W-3, logLines[first+y])
				}
			}
		})
		f.Restore(prev)
	}
	if C := d.rows[1]; !C.Empty() {
		prev := kit.Card(f, C, token.Surface)
		para(f, layout.Inset(C, 0, 2, 0, 2), scrollNotes, ui.TextMuted)
		f.Restore(prev)
	}
}

type splitDemo struct {
	rest, hover, held, vert kit.Split
	rows, cols              []cell.Rect
}

func newSplitDemo() Demo {
	return &splitDemo{
		rest:  kit.Split{ID: hit.Key("gallery.split.rest")},
		hover: kit.Split{ID: hit.Key("gallery.split.hover")},
		held:  kit.Split{ID: hit.Key("gallery.split.held"), Focused: true},
		vert:  kit.Split{ID: hit.Key("gallery.split.vert"), Axis: kit.Vertical, Ratio: 0.4},
	}
}

func (d *splitDemo) Update(ev ui.Event) ui.Action {
	for _, s := range []*kit.Split{&d.rest, &d.hover, &d.held, &d.vert} {
		if a := s.Update(ev); a.Used() {
			return a
		}
	}
	return ui.Action{}
}

func (d *splitDemo) Draw(f *ui.Frame, r cell.Rect) {
	shotHover(f, d.hover.ID)
	in := layout.Inset(r, 0, 2, 0, 2)
	d.rows = layout.Column(in, 2, splitRows[:], d.rows)
	d.cols = layout.Row(d.rows[0], 2, splitCols[:], d.cols)
	labels := [3]string{"At rest", "Pointer on the handle", "Focused or held"}
	for i, s := range [3]*kit.Split{&d.rest, &d.hover, &d.held} {
		C := d.cols[i]
		if C.Empty() {
			continue
		}
		prev := kit.Card(f, C, token.Surface)
		title(f, C, labels[i], "")
		a, b := s.Layout(f, cardIn(f, cell.Rect{X: C.X, Y: C.Y + 2, W: C.W, H: C.H - 3}))
		f.Text(a.X+2, a.Y+1, "Left", f.Style(ui.TextMuted, 0), a.W-3)
		f.Text(b.X+2, b.Y+1, "Right", f.Style(ui.TextMuted, 0), b.W-3)
		f.Restore(prev)
	}
	C := d.rows[1]
	if C.Empty() {
		return
	}
	prev := kit.Card(f, C, token.Surface)
	title(f, C, "Stacked", "drag, or focus and use up and down, enter resets")
	a, b := d.vert.Layout(f, cardIn(f, cell.Rect{X: C.X, Y: C.Y + 2, W: C.W, H: C.H - 3}))
	f.Text(a.X+2, a.Y+1, "Top", f.Style(ui.TextMuted, 0), a.W-3)
	f.Text(b.X+2, b.Y+1, "Bottom", f.Style(ui.TextMuted, 0), b.W-3)
	f.Restore(prev)
}

type statusDemo struct {
	bars     [4]kit.StatusBar
	colW     [4]int
	colLabel [4]string
}

func statusItems() ([]kit.StatusItem, []kit.StatusItem, []kit.StatusItem) {
	return []kit.StatusItem{
			{Text: "crew", Pill: true, Priority: 9, Click: true},
			{Key: "ctrl b", Text: "prefix", Priority: 5},
			{Key: "?", Text: "help", Priority: 3},
			{Key: "/", Text: "search", Priority: 2},
		},
		[]kit.StatusItem{{Text: "fix/focus-ring", Short: "focus-ring", Priority: 4, Click: true}},
		[]kit.StatusItem{
			{Text: "2 working", Short: "2", Dot: true, Tone: ui.Info, Priority: 6, Click: true},
			{Text: "1 needs you", Short: "1", Dot: true, Tone: ui.Warning, Priority: 8, Click: true},
			{Text: "1 failed", Short: "1", Dot: true, Tone: ui.Danger, Priority: 7, Click: true},
			{Text: "12:40", Priority: 1},
		}
}

func newStatusDemo() Demo {
	d := &statusDemo{}
	for i := range d.bars {
		l, c, rt := statusItems()
		d.bars[i] = kit.StatusBar{ID: hit.Key("gallery.status").Sub(i), Left: l, Center: c, Right: rt}
	}
	return d
}

func (d *statusDemo) Update(ev ui.Event) ui.Action {
	for i := range d.bars {
		if a := d.bars[i].Update(ev); a.Used() {
			return a
		}
	}
	return ui.Action{}
}

var statusNotes = []string{"When the row is too narrow, the lowest priority item shortens, then drops.", "Items can be clicked."}

func (d *statusDemo) Draw(f *ui.Frame, r cell.Rect) {
	shotHover(f, d.bars[0].ID.Sub(4))
	in := layout.Inset(r, 0, 2, 0, 2)
	notes := paraRows(in.W, statusNotes)
	y, last := in.Y, 0
	for i, w := range [4]int{in.W, 90, 60, 36} {
		w = min(w, in.W)
		if (i > 0 && w >= last) || y+3+notes > in.Y+in.H {
			continue
		}
		last = w
		if d.colW[i] != w || d.colLabel[i] == "" {
			d.colW[i] = w
			d.colLabel[i] = itoa(w) + " columns"
		}
		f.Text(in.X, y, d.colLabel[i], f.Style(ui.TextMuted, 0), 30)
		C := cell.Rect{X: in.X, Y: y + 2, W: w, H: 1}
		prev := kit.Card(f, C, token.Surface)
		d.bars[i].Draw(f, C)
		f.Restore(prev)
		y += 5
	}
	para(f, cell.Rect{X: in.X, Y: y, W: in.W, H: in.Y + in.H - y}, statusNotes, ui.TextMuted)
}

func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
