package app

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "parts", Order: 0, New: func() Demo { return &partsDemo{} }})
	register(Page{Name: "list", Order: 1, New: newListDemo})
}

var cpu = []float64{.2, .25, .22, .3, .45, .4, .35, .5, .62, .55, .48, .6, .7, .66, .58, .72, .8, .76, .7, .64, .69, .75, .82, .9, .86}

type partsDemo struct {
	focus int
	check [2]bool
	sw    bool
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

func heading(f *ui.Frame, x, y int, s string) {
	f.Text(x, y, s, f.Style(ui.TextMuted, 0), 40)
}

func (d *partsDemo) Draw(f *ui.Frame, r cell.Rect) {
	start := ShotTime.Add(-450 * time.Millisecond)
	colW := (r.W - 8) / 3
	A := cell.Rect{X: r.X + 2, Y: r.Y + 2, W: colW, H: r.H - 4}
	B := cell.Rect{X: A.X + colW + 2, Y: A.Y, W: colW, H: 16}
	C := cell.Rect{X: B.X + colW + 2, Y: A.Y, W: r.X + r.W - 2 - (B.X + colW + 2), H: 16}

	prev := kit.Card(f, A, token.Surface)
	x, y := A.X+2, A.Y+1
	f.Text(x, y, "Badges and dots", f.Style(ui.TextStrong, 0), 30)
	y += 2
	bx := x
	for _, b := range []struct {
		l string
		t ui.Tone
	}{{"working", ui.Info}, {"needs you", ui.Warning}, {"done", ui.Success}, {"failed", ui.Danger}} {
		bx += kit.Badge(f, bx, y, b.l, b.t) + 1
	}
	y++
	bx = x
	bx += kit.Badge(f, bx, y, "idle", ui.Neutral) + 1
	bx += kit.Badge(f, bx, y, "accent", ui.Accent) + 1
	y += 2
	dx := x
	for _, t := range []ui.Tone{ui.Info, ui.Warning, ui.Success, ui.Danger, ui.Accent, ui.Neutral} {
		dx += kit.Dot(f, dx, y, t) + 1
	}
	f.Text(dx+1, y, "status marks", f.Style(ui.TextMuted, 0), 20)
	y += 2
	f.Text(x, y, "Keys and hints", f.Style(ui.TextStrong, 0), 30)
	y += 2
	kx := x
	for _, k := range []string{"ctrl b", "esc", "↵", "↑↓", "?"} {
		kx += kit.Kbd(f, kx, y, k) + 1
	}
	y += 2
	kit.Hints(f, cell.Rect{X: x, Y: y, W: A.W - 4, H: 1}, []kit.Hint{
		{Key: "↑↓", Label: "move", Priority: 3}, {Key: "↵", Label: "run", Priority: 3},
		{Key: "tab", Label: "actions", Priority: 1}, {Key: "esc", Label: "close", Priority: 2},
	}, 2)
	y++
	kit.Hints(f, cell.Rect{X: x, Y: y, W: 24, H: 1}, []kit.Hint{
		{Key: "↑↓", Label: "move", Priority: 3}, {Key: "↵", Label: "run", Priority: 3},
		{Key: "tab", Label: "actions", Priority: 1}, {Key: "esc", Label: "close", Priority: 2},
	}, 2)
	f.Text(x+25, y, "narrow: drops low first", f.Style(ui.TextFaint, 0), A.W-29)
	y += 2
	f.Text(x, y, "Buttons", f.Style(ui.TextStrong, 0), 30)
	y += 2
	bx = x
	kinds := []struct {
		l string
		k kit.ButtonKind
	}{{"Cancel", kit.Secondary}, {"Start agent", kit.Primary}, {"Delete", kit.Danger}}
	for i, b := range kinds {
		var st token.State
		if i == d.focus {
			st |= token.Focused
		}
		bx += kit.Button(f, bx, y, b.l, b.k, st) + 1
	}
	y += 2
	bx = x
	bx += kit.Button(f, bx, y, "Hover", kit.Secondary, token.Hover) + 1
	bx += kit.Button(f, bx, y, "Pressed", kit.Secondary, token.Pressed) + 1
	kit.Button(f, bx, y, "Off", kit.Primary, token.Disabled)
	y += 2
	bx = x
	bx += kit.Button(f, bx, y, "Skip", kit.Ghost, 0) + 1
	kit.Button(f, bx, y, "Ghost hover", kit.Ghost, token.Hover)
	y += 2
	f.Text(x, y, "Choices", f.Style(ui.TextStrong, 0), 30)
	y += 2
	kit.Checkbox(f, x, y, "Start in a new worktree", true, 0)
	y++
	kit.Checkbox(f, x, y, "Share my clipboard", false, 0)
	y++
	kit.Checkbox(f, x, y, "Disabled choice", false, token.Disabled)
	y++
	kit.Switch(f, x, y, "Follow the terminal theme", true, 0)
	y++
	kit.Switch(f, x, y, "Reduce motion", d.sw, 0)
	f.Restore(prev)

	prev = kit.Card(f, B, token.Surface)
	x, y = B.X+2, B.Y+1
	f.Text(x, y, "Progress", f.Style(ui.TextStrong, 0), 30)
	f.TextR(B.X+B.W-2, y, "4 bars", f.Style(ui.TextFaint, 0))
	y += 2
	bw := B.W - 20
	for _, p := range []struct {
		l string
		v float64
		t ui.Tone
	}{{"Context", 0.62, ui.Accent}, {"Pass rate", 0.86, ui.Success}, {"Queue", 0.25, ui.Warning}} {
		f.Text(x, y, p.l, f.Style(ui.TextMuted, 0), 10)
		kit.Progress(f, x+10, y, max(bw-2, 0), p.v, p.t)
		f.TextR(B.X+B.W-2, y, pct(p.v), f.Style(ui.TextInk, 0))
		y++
	}
	f.Text(x, y, "Upload", f.Style(ui.TextMuted, 0), 10)
	kit.Indeterminate(f, x+10, y, max(bw-2, 0), start, ui.Info)
	y += 2
	f.Text(x, y, "Spinners", f.Style(ui.TextStrong, 0), 30)
	y += 2
	sx := x
	for _, t := range []ui.Tone{ui.Accent, ui.Info, ui.Success, ui.Warning} {
		kit.Spinner(f, sx, y, start, t)
		sx += 2
	}
	f.Text(sx+1, y, "2 working", f.Style(ui.TextMuted, 0), 20)
	y += 2
	f.Text(x, y, "Sparklines", f.Style(ui.TextStrong, 0), 30)
	y += 2
	f.Text(x, y, "CPU", f.Style(ui.TextMuted, 0), 10)
	kit.Sparkline(f, x+10, y, max(bw-2, 0), cpu, ui.Info)
	f.TextR(B.X+B.W-2, y, "31%", f.Style(ui.TextInk, 0))
	y++
	f.Text(x, y, "Memory", f.Style(ui.TextMuted, 0), 10)
	kit.Sparkline(f, x+10, y, max(bw-2, 0), cpu[3:], ui.Accent)
	f.TextR(B.X+B.W-2, y, "64 MB", f.Style(ui.TextInk, 0))
	f.Restore(prev)

	prev = kit.Card(f, C, token.Surface)
	x, y = C.X+2, C.Y+1
	f.Text(x, y, "Cards", f.Style(ui.TextStrong, 0), 30)
	y += 3
	in := cell.Rect{X: x, Y: y, W: C.W - 4, H: 3}
	p2 := kit.Card(f, in, token.Raised)
	f.Text(in.X+2, in.Y, "Raised card", f.Style(ui.TextInk, 0), in.W-4)
	f.Text(in.X+2, in.Y+1, "Lips, no box lines", f.Style(ui.TextMuted, 0), in.W-4)
	f.Text(in.X+2, in.Y+2, "half a row taller", f.Style(ui.TextFaint, 0), in.W-4)
	f.Restore(p2)
	y += 5
	kit.Separator(f, cell.Rect{X: x, Y: y, W: C.W - 4, H: 1})
	y += 2
	sunk := cell.Rect{X: x, Y: y, W: C.W - 4, H: 1}
	p3 := kit.Card(f, sunk, token.Canvas)
	f.Text(sunk.X+2, sunk.Y, "Sunken well", f.Style(ui.TextFaint, 0), sunk.W-4)
	f.Restore(p3)
	f.Restore(prev)

	E := cell.Rect{X: B.X, Y: B.Y + B.H + 2, W: C.X + C.W - B.X, H: r.Y + r.H - (B.Y + B.H + 2) - 2}
	prev = kit.Card(f, E, token.Surface)
	kit.Empty{Icon: '\uf0e0', Title: "No messages", Body: "Agents write here when they need you.", Hint: kit.Hint{Key: "n", Label: "new agent"}}.Draw(f, E)
	f.Restore(prev)
	f.Region(hit.Region{Rect: A, ID: hit.Key("parts.a")})
}

func pct(v float64) string {
	n := int(v*100 + 0.5)
	return string([]byte{byte('0' + n/10), byte('0' + n%10), '%'})
}

type agent struct {
	name, status, age string
	tone              ui.Tone
	section           string
}

var agents = []agent{
	{section: "Working"},
	{name: "build", status: "working", age: "2m", tone: ui.Info},
	{name: "design-lib", status: "working", age: "12m", tone: ui.Info},
	{name: "review", status: "needs you", age: "5m", tone: ui.Warning},
	{section: "Finished"},
	{name: "docs", status: "done", age: "1h", tone: ui.Success},
	{name: "flaky-ci", status: "failed", age: "3h", tone: ui.Danger},
	{name: "triage", status: "idle", age: "1d", tone: ui.Neutral},
	{name: "release-notes", status: "done", age: "1d", tone: ui.Success},
	{name: "sec-audit", status: "done", age: "2d", tone: ui.Success},
	{section: "Archived"},
	{name: "old-menu", status: "idle", age: "5d", tone: ui.Neutral},
	{name: "perf-pass", status: "done", age: "6d", tone: ui.Success},
	{name: "ci-cache", status: "failed", age: "8d", tone: ui.Danger},
	{name: "fonts", status: "done", age: "9d", tone: ui.Success},
}

type listDemo struct {
	a, b    kit.List[agent]
	focus   int
	lastAct ui.Action
}

func newListDemo() Demo {
	d := &listDemo{}
	for i, l := range []*kit.List[agent]{&d.a, &d.b} {
		l.Items = func(i int) agent { return agents[i] }
		l.Len = func() int { return len(agents) }
		l.Section = func(i int) (string, bool) { return agents[i].section, agents[i].section != "" }
		l.Label = func(i int) string { return agents[i].name }
		l.ID = hit.Key("list.demo").Sub(i)
		l.Sticky = true
	}
	d.a.Jump(1)
	d.b.Jump(5)
	d.b.Offset = 6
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
	f.TextCut(r.X+4, r.Y, a.name, f.Style(name, 0), 14)
	kit.Badge(f, r.X+19, r.Y, a.status, a.tone)
	f.TextR(r.X+r.W-2, r.Y, a.age, f.Style(ui.TextFaint, 0))
}

func (d *listDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.a.Focused, d.b.Focused = d.focus == 0, d.focus == 1
	L := cell.Rect{X: r.X + 2, Y: r.Y + 2, W: 42, H: 14}
	prev := kit.Card(f, L, token.Surface)
	f.Text(L.X+2, L.Y+1, "Agents", f.Style(ui.TextStrong, 0), 20)
	f.TextR(L.X+L.W-2, L.Y+1, "focused", f.Style(ui.TextFaint, 0))
	d.a.Draw(f, cell.Rect{X: L.X, Y: L.Y + 3, W: L.W, H: L.H - 4}, agentRow)
	f.Restore(prev)

	R := cell.Rect{X: L.X + L.W + 3, Y: L.Y, W: 42, H: 14}
	prev = kit.Card(f, R, token.Surface)
	f.Text(R.X+2, R.Y+1, "Agents", f.Style(ui.TextStrong, 0), 20)
	f.TextR(R.X+R.W-2, R.Y+1, "scrolled, sticky", f.Style(ui.TextFaint, 0))
	d.b.Draw(f, cell.Rect{X: R.X, Y: R.Y + 3, W: R.W, H: R.H - 4}, agentRow)
	f.Restore(prev)

	S := cell.Rect{X: R.X + R.W + 3, Y: L.Y, W: r.W - (R.X + R.W + 3) - 2, H: 14}
	prev = kit.Card(f, S, token.Surface)
	f.Text(S.X+2, S.Y+1, "Row states", f.Style(ui.TextStrong, 0), 20)
	states := []struct {
		l  string
		st token.State
	}{{"rest", 0}, {"hover", token.Hover}, {"selected", token.Selected}, {"selected, focused", token.Selected | token.Focused},
		{"selected, hover", token.Selected | token.Hover}, {"disabled", token.Disabled}}
	for i, s := range states {
		y := S.Y + 3 + i
		rr := cell.Rect{X: S.X, Y: y, W: S.W, H: 1}
		f.FillSlot(rr, ui.SlotOf("list.row"), s.st)
		if s.st&(token.Selected|token.Focused) == token.Selected|token.Focused && !f.Flat() {
			f.Set(S.X, y, f.Glyph.Bar, f.Style(ui.SlotOf("list.bar"), s.st))
		}
		p := f.On(f.G, s.st)
		f.Text(S.X+2, y, s.l, f.Style(ui.TextInk, 0), S.W-10)
		f.TextR(S.X+S.W-2, y, "2m", f.Style(ui.TextFaint, 0))
		f.Restore(p)
	}
	f.Restore(prev)

	H := cell.Rect{X: L.X, Y: L.Y + L.H + 3, W: r.W - 4, H: 5}
	prev = kit.Card(f, H, token.Surface)
	f.Text(H.X+2, H.Y+1, "Keys", f.Style(ui.TextStrong, 0), 20)
	kit.Hints(f, cell.Rect{X: H.X + 2, Y: H.Y + 3, W: H.W - 4, H: 1}, []kit.Hint{
		{Key: "↑↓", Label: "move"}, {Key: "pgup pgdn", Label: "page"}, {Key: "home end", Label: "ends"},
		{Key: "a-z", Label: "jump to name"}, {Key: "↵", Label: "open"}, {Key: "←→", Label: "switch list"},
	}, 3)
	f.Restore(prev)
}
