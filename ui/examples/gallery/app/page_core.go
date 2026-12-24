package app

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/chart"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "parts", Order: 0, New: newPartsDemo})
	register(Page{Name: "list", Order: 1, New: newListDemo})
}

var cpu = []float64{.2, .25, .22, .3, .45, .4, .35, .5, .62, .55, .48, .6, .7, .66, .58, .72, .8, .76, .7, .64, .69, .75, .82, .9, .86}

type partsDemo struct {
	focus int
	sw    bool
	cols  []cell.Rect
	at    []cell.Rect
	hs    []int
	ps    []panel
}

func newPartsDemo() Demo {
	d := &partsDemo{}
	d.ps = d.buildPanels()
	return d
}

func (d *partsDemo) Update(ev ui.Event) ui.Action {
	switch {
	case ev.Is("left"):
		d.focus = (d.focus + 2) % 3
	case ev.Is("right"):
		d.focus = (d.focus + 1) % 3
	case ev.Is("space"):
		d.sw = !d.sw
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

type tagged struct {
	l string
	t ui.Tone
}

var (
	partBadges = []tagged{{"working", ui.Info}, {"needs you", ui.Warning}, {"done", ui.Success}, {"failed", ui.Danger}, {"idle", ui.Neutral}, {"accent", ui.Accent}}
	partKeys   = []string{"ctrl b", "esc", "↵", "↑↓", "?"}
	partHints  = []kit.Hint{
		{Key: "↑↓", Label: "move", Priority: 3}, {Key: "↵", Label: "run", Priority: 3},
		{Key: "tab", Label: "actions", Priority: 1}, {Key: "esc", Label: "close", Priority: 2},
	}
	partButtons = [][]struct {
		l string
		k kit.ButtonKind
		s token.State
	}{
		{{"Cancel", kit.Secondary, 0}, {"Start agent", kit.Primary, 0}, {"Delete", kit.Danger, 0}},
		{{"Hover", kit.Secondary, token.Hover}, {"Pressed", kit.Secondary, token.Pressed}, {"Off", kit.Primary, token.Disabled}},
		{{"Skip", kit.Ghost, 0}, {"Ghost hover", kit.Ghost, token.Hover}},
	}
)

var (
	partBadgeWidths = func() []int {
		out := make([]int, len(partBadges))
		for i, b := range partBadges {
			out[i] = ui.Width(b.l) + 2
		}
		return out
	}()
	partKeyWidths = func() []int {
		out := make([]int, len(partKeys))
		for i, k := range partKeys {
			out[i] = kit.KbdWidth(k)
		}
		return out
	}()
	partGroupWidths = func() [][]int {
		out := make([][]int, len(partButtons))
		for gi, g := range partButtons {
			ws := make([]int, len(g))
			for j, b := range g {
				ws[j] = kit.ButtonWidth(b.l)
			}
			out[gi] = ws
		}
		return out
	}()
	partProgressItems = [3]struct {
		l    string
		v    float64
		pctS string
		t    ui.Tone
	}{{"Context", 0.62, "62%", ui.Accent}, {"Pass rate", 0.86, "86%", ui.Success}, {"Queue", 0.25, "25%", ui.Warning}}
	partDotTones     = [6]ui.Tone{ui.Info, ui.Warning, ui.Success, ui.Danger, ui.Accent, ui.Neutral}
	partSpinnerTones = [4]ui.Tone{ui.Accent, ui.Info, ui.Success, ui.Warning}
	partNarrowNotes  = [2]string{"narrow: drops low first", "narrow"}
)

func buttonRows(w int) int {
	n := 0
	for i := range partButtons {
		n += flowRows(w, 1, partGroupWidths[i])*2 - 1
		if i > 0 {
			n++
		}
	}
	return n
}

func (d *partsDemo) buildPanels() []panel {
	start := ShotTime.Add(-450 * time.Millisecond)
	return []panel{
		{title: "Badges and dots", rows: func(w int) int { return flowRows(w, 1, partBadgeWidths)*2 + 1 },
			draw: func(f *ui.Frame, r cell.Rect) {
				n := flow(r.X, r.Y, r.W, 1, 1, partBadgeWidths, func(i, x, y int) { kit.Badge(f, x, y, partBadges[i].l, partBadges[i].t) })
				y := r.Y + n*2
				dx := r.X
				for _, t := range partDotTones {
					dx += kit.Dot(f, dx, y, t) + 1
				}
				f.TextCut(dx+1, y, "status marks", f.Style(ui.TextMuted, 0), r.X+r.W-dx-1)
			}},
		{title: "Buttons", note: "← → focus", rows: buttonRows,
			draw: func(f *ui.Frame, r cell.Rect) {
				y := r.Y
				for gi, g := range partButtons {
					n := flow(r.X, y, r.W, 1, 1, partGroupWidths[gi], func(i, x, y int) {
						st := g[i].s
						if gi == 0 && i == d.focus {
							st |= token.Focused
						}
						kit.Button(f, x, y, g[i].l, g[i].k, st)
					})
					y += n * 2
				}
			}},
		{title: "Progress", note: "4 bars", rows: func(int) int { return 9 },
			draw: func(f *ui.Frame, r cell.Rect) {
				bw := max(r.W-16, 4)
				y := r.Y
				for _, p := range partProgressItems {
					f.Text(r.X, y, p.l, f.Style(ui.TextMuted, 0), 10)
					kit.Progress(f, r.X+10, y, bw, p.v, p.t)
					f.TextR(r.X+r.W, y, p.pctS, f.Style(ui.TextInk, 0))
					y++
				}
				f.Text(r.X, y, "Upload", f.Style(ui.TextMuted, 0), 10)
				kit.Indeterminate(f, r.X+10, y, bw, start, ui.Info)
				f.TextR(r.X+r.W, y, "busy", f.Style(ui.TextMuted, 0))
				y += 2
				sx := r.X
				for _, t := range partSpinnerTones {
					kit.Spinner(f, sx, y, start, t)
					sx += 2
				}
				f.TextCut(sx+1, y, "2 working", f.Style(ui.TextMuted, 0), r.X+r.W-sx-1)
				y += 2
				f.Text(r.X, y, "CPU", f.Style(ui.TextMuted, 0), 10)
				chart.Sparkline(f, r.X+10, y, bw, cpu, ui.Info)
				f.TextR(r.X+r.W, y, "31%", f.Style(ui.TextInk, 0))
				y++
				f.Text(r.X, y, "Memory", f.Style(ui.TextMuted, 0), 10)
				chart.Sparkline(f, r.X+10, y, bw, cpu[3:], ui.Accent)
				f.TextR(r.X+r.W, y, "64 MB", f.Style(ui.TextInk, 0))
			}},
		{title: "Keys and hints", rows: func(w int) int { return flowRows(w, 1, partKeyWidths) + 3 },
			draw: func(f *ui.Frame, r cell.Rect) {
				n := flow(r.X, r.Y, r.W, 1, 0, partKeyWidths, func(i, x, y int) { kit.Kbd(f, x, y, partKeys[i]) })
				y := r.Y + n + 1
				textHints(f, cell.Rect{X: r.X, Y: y, W: r.W, H: 1}, partHints, 2)
				y++
				nw := min(18, r.W)
				textHints(f, cell.Rect{X: r.X, Y: y, W: nw, H: 1}, partHints, 2)
				for _, note := range partNarrowNotes {
					if r.W-nw-2 >= ui.Width(note) {
						f.Text(r.X+r.W-ui.Width(note), y, note, f.Style(ui.TextFaint, 0), ui.Width(note))
						break
					}
				}
			}},
		{title: "Choices", note: "space flips", rows: func(int) int { return 5 },
			draw: func(f *ui.Frame, r cell.Rect) {
				kit.Checkbox(f, r.X, r.Y, "Start in a new worktree", true, 0)
				kit.Checkbox(f, r.X, r.Y+1, "Share my clipboard", false, 0)
				kit.Checkbox(f, r.X, r.Y+2, "Disabled choice", false, token.Disabled)
				kit.Switch(f, r.X, r.Y+3, "Follow the terminal theme", true, 0)
				kit.Switch(f, r.X, r.Y+4, "Reduce motion", d.sw, 0)
			}},
		{title: "Cards", rows: func(int) int { return 10 },
			draw: func(f *ui.Frame, r cell.Rect) {
				in := cell.Rect{X: r.X, Y: r.Y + 1, W: r.W, H: 3}
				p := kit.Card(f, in, token.Raised)
				f.TextCut(in.X+2, in.Y, "Raised card", f.Style(ui.TextInk, 0), in.W-4)
				f.TextCut(in.X+2, in.Y+1, "Lips, no box lines", f.Style(ui.TextMuted, 0), in.W-4)
				f.TextCut(in.X+2, in.Y+2, "half a row taller", f.Style(ui.TextFaint, 0), in.W-4)
				f.Restore(p)
				kit.Separator(f, cell.Rect{X: r.X, Y: r.Y + 6, W: r.W, H: 1})
				sunk := cell.Rect{X: r.X, Y: r.Y + 8, W: r.W, H: 1}
				p = kit.Card(f, sunk, token.Canvas)
				f.TextCut(sunk.X+2, sunk.Y, "Sunken well", f.Style(ui.TextFaint, 0), sunk.W-4)
				f.Restore(p)
			}},
		{title: "Empty state", rows: func(int) int { return 6 },
			draw: func(f *ui.Frame, r cell.Rect) {
				kit.Empty{Icon: '\uf0e0', Title: "No messages", Body: "Agents write here when they need you.", Hint: kit.Hint{Key: "n", Label: "new agent"}}.Draw(f, r)
			}},
	}
}

func (d *partsDemo) Draw(f *ui.Frame, r cell.Rect) {
	ps := d.ps
	d.cols = layout.Grid(layout.Inset(r, 0, 2, 0, 2), 2, 34, 4, d.cols)
	d.hs = d.hs[:0]
	for _, p := range ps {
		d.hs = append(d.hs, p.height(d.cols[0].W))
	}
	d.at = layout.Pack(d.cols, 2, d.hs, d.at)
	for i, p := range ps {
		if !d.at[i].Empty() {
			p.render(f, d.at[i])
		}
	}
}

func pct(v float64) string {
	n := int(v*100 + 0.5)
	return string([]byte{byte('0' + n/10), byte('0' + n%10), '%'})
}

type agent struct {
	name, status, age string
	tone              ui.Tone
	section           string
	gap               bool
}

var agents = []agent{
	{section: "Working"},
	{name: "build", status: "working", age: "2m", tone: ui.Info},
	{name: "design-lib", status: "working", age: "12m", tone: ui.Info},
	{name: "review", status: "needs you", age: "5m", tone: ui.Warning},
	{gap: true},
	{section: "Finished"},
	{name: "docs", status: "done", age: "1h", tone: ui.Success},
	{name: "flaky-ci", status: "failed", age: "3h", tone: ui.Danger},
	{name: "triage", status: "idle", age: "1d", tone: ui.Neutral},
	{name: "release-notes", status: "done", age: "1d", tone: ui.Success},
	{name: "sec-audit", status: "done", age: "2d", tone: ui.Success},
	{gap: true},
	{section: "Archived"},
	{name: "old-menu", status: "idle", age: "5d", tone: ui.Neutral},
	{name: "perf-pass", status: "done", age: "6d", tone: ui.Success},
	{name: "ci-cache", status: "failed", age: "8d", tone: ui.Danger},
	{name: "fonts", status: "done", age: "9d", tone: ui.Success},
}

type listDemo struct {
	a, b       kit.List[agent]
	focus      int
	lastAct    ui.Action
	rows, cols []cell.Rect
}

func newListDemo() Demo {
	d := &listDemo{}
	for i, l := range []*kit.List[agent]{&d.a, &d.b} {
		l.Items = func(i int) agent { return agents[i] }
		l.Len = func() int { return len(agents) }
		l.Section = func(i int) (string, bool) { return agents[i].section, agents[i].section != "" || agents[i].gap }
		l.Label = func(i int) string { return agents[i].name }
		l.ID = hit.Key("list.demo").Sub(i)
		l.Sticky = true
	}
	d.a.Jump(1)
	d.b.Jump(6)
	d.b.Offset = 7
	return d
}

func (d *listDemo) Update(ev ui.Event) ui.Action {
	if ev.Is("left", "right") {
		d.focus = 1 - d.focus
		return ui.Action{Kind: ui.Handled}
	}
	l := &d.a
	if d.focus == 1 {
		l = &d.b
	}
	a := l.Update(ev)
	if a.Kind != ui.None && a.Kind != ui.Handled {
		d.lastAct = a
	}
	return a
}

func agentRow(f *ui.Frame, r cell.Rect, a agent, st token.State) {
	kit.Dot(f, r.X+2, r.Y, a.tone)
	name := ui.TextInk
	if st&(token.Selected|token.Focused) == token.Selected|token.Focused {
		name = ui.TextStrong
	}
	f.TextCut(r.X+4, r.Y, a.name, f.Style(name, 0), min(14, r.W-10))
	if r.W >= 36 {
		kit.Badge(f, r.X+19, r.Y, a.status, a.tone)
	}
	f.TextR(r.X+r.W-2, r.Y, a.age, f.Style(ui.TextFaint, 0))
}

var (
	listRowItems = [2]layout.Item{{Min: 8, Max: 14, Grow: 1, Priority: 2}, {Min: 5, Max: 5, Priority: 1}}
	listColItems = [3]layout.Item{{Min: 38, Max: 52, Grow: 1, Priority: 3}, {Min: 38, Max: 52, Grow: 1, Priority: 1}, {Min: 26, Grow: 1, Priority: 2}}
	listStates   = [6]struct {
		l  string
		st token.State
	}{{"rest", 0}, {"hover", token.Hover}, {"selected", token.Selected}, {"selected, focused", token.Selected | token.Focused},
		{"selected, hover", token.Selected | token.Hover}, {"disabled", token.Disabled}}
	listKeyHints = []kit.Hint{
		{Key: "↑↓", Label: "move", Priority: 6}, {Key: "pgup pgdn", Label: "page", Priority: 2}, {Key: "home end", Label: "ends", Priority: 1},
		{Key: "a-z", Label: "jump to name", Priority: 3}, {Key: "↵", Label: "open", Priority: 5}, {Key: "←→", Label: "switch list", Priority: 4},
	}
)

func (d *listDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.a.Focused, d.b.Focused = d.focus == 0, d.focus == 1
	d.rows = layout.Column(r, 2, listRowItems[:], d.rows)
	top, keys := d.rows[0], d.rows[1]
	d.cols = layout.Row(layout.Inset(top, 0, 2, 0, 2), 2, listColItems[:], d.cols)
	for i, l := range [2]*kit.List[agent]{&d.a, &d.b} {
		L := d.cols[i]
		if L.Empty() {
			continue
		}
		note := [2]string{"focused", "scrolled, sticky"}[i]
		prev := kit.Card(f, L, token.Surface)
		f.Text(L.X+2, L.Y+1, "Agents", f.Style(ui.TextStrong, 0), 20)
		if L.W >= 12+ui.Width(note) {
			f.TextR(L.X+L.W-2, L.Y+1, note, f.Style(ui.TextFaint, 0))
		}
		l.Draw(f, cell.Rect{X: L.X, Y: L.Y + 3, W: L.W, H: L.H - 4}, agentRow)
		f.Restore(prev)
	}

	if S := d.cols[2]; !S.Empty() {
		prev := kit.Card(f, S, token.Surface)
		f.Text(S.X+2, S.Y+1, "Row states", f.Style(ui.TextStrong, 0), S.W-4)
		for i, s := range listStates {
			y := S.Y + 3 + i
			if y >= S.Y+S.H {
				break
			}
			rr := cell.Rect{X: S.X, Y: y, W: S.W, H: 1}
			f.FillSlot(rr, ui.SlotOf("list.row"), s.st)
			if s.st&(token.Selected|token.Focused) == token.Selected|token.Focused && !f.Flat() {
				f.Set(S.X, y, f.Glyph.Bar, f.Style(ui.SlotOf("list.bar"), s.st))
			}
			p := f.On(f.G, s.st)
			f.TextCut(S.X+2, y, s.l, f.Style(ui.TextInk, 0), S.W-7)
			f.TextR(S.X+S.W-2, y, "2m", f.Style(ui.TextFaint, 0))
			f.Restore(p)
		}
		f.Restore(prev)
	}

	if !keys.Empty() {
		H := layout.Inset(keys, 0, 2, 0, 2)
		prev := kit.Card(f, H, token.Surface)
		f.Text(H.X+2, H.Y+1, "Keys", f.Style(ui.TextStrong, 0), 20)
		textHints(f, cell.Rect{X: H.X + 2, Y: H.Y + 3, W: H.W - 4, H: 1}, listKeyHints, 3)
		f.Restore(prev)
	}
}
