package app

import (
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	uiagent "tuios.dev/ui/agent"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "agent", Order: 40, New: newAgentDemo})
}

var fruitNames = []string{"Apple", "Apricot", "Banana", "Blackberry", "Blueberry", "Cherry", "Fig", "Grape",
	"Kiwi", "Lemon", "Lime", "Mango", "Melon", "Orange", "Peach", "Pear", "Plum", "Raspberry", "Strawberry"}

type agentDemo struct {
	mode       kit.Tabs
	fruit      kit.List[string]
	note       kit.Input
	size       kit.Select
	gift       bool
	focus      hit.ID
	placed     string
	last       string
	lastLine   string
	own        uiagent.Recorder
	order      cell.Rect
	wrap       cell.Rect
	lines      []string
	linesDirty bool
	lastRect   cell.Rect
	lastW      int
	lastH      int
}

type tee struct{ a, b ui.Reporter }

func (t tee) Report(f *ui.Frame, n *ui.Node) {
	t.a.Report(f, n)
	if t.b != nil {
		t.b.Report(f, n)
	}
}

func newAgentDemo() Demo {
	d := &agentDemo{}
	d.mode = kit.Tabs{ID: hit.Key("gallery.agent.mode"), Name: "mode", Items: []kit.Tab{{Label: "Pickup"}, {Label: "Delivery"}}}
	d.fruit = kit.List[string]{ID: hit.Key("gallery.agent.fruit"), Name: "fruit",
		Items: func(i int) string { return fruitNames[i] }, Len: func() int { return len(fruitNames) }}
	d.fruit.Label = func(i int) string { return fruitNames[i] }
	d.note = kit.Input{ID: hit.Key("gallery.agent.note"), Name: "note", Icon: '›', Placeholder: "A note for the shop"}
	d.size = kit.Select{ID: hit.Key("gallery.agent.size"), Name: "size", Options: []string{"Small", "Medium", "Large"}, Value: 1}
	d.focus = d.fruit.ID
	d.linesDirty = true
	return d
}

func (d *agentDemo) Update(ev ui.Event) ui.Action {
	if s := describe(ev); ev.Agent != 0 && s != "" {
		d.last = s
		d.lastLine = "Last agent input: " + s
	}
	if d.size.IsOpen() {
		a := d.size.Update(ev)
		if a.Used() || ev.Kind == ui.KeyEvent {
			d.linesDirty = true
			return ui.Action{Kind: ui.Handled}
		}
	}
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		if m.Action == ui.Press && m.Button == ui.Left {
			switch {
			case inside(d.order, m.X, m.Y):
				d.placed = "Ordered a " + strings.ToLower(d.size.Options[d.size.Value]) + " box of " + fruitNames[d.fruit.Cursor] + "."
				d.linesDirty = true
				return ui.Action{Kind: ui.Activate}
			case inside(d.wrap, m.X, m.Y):
				d.gift = !d.gift
				d.linesDirty = true
				return ui.Action{Kind: ui.Change}
			}
		}
		for _, p := range [4]struct {
			id hit.ID
			up func(ui.Event) ui.Action
		}{{d.mode.ID, d.mode.Update}, {d.fruit.ID, d.fruit.Update}, {d.note.ID, d.note.Update}, {d.size.ID, d.size.Update}} {
			if a := p.up(ev); a.Used() {
				if m.Action == ui.Press {
					d.focus = p.id
				}
				d.linesDirty = true
				return a
			}
		}
		return ui.Action{}
	}
	if ev.Kind != ui.KeyEvent && ev.Kind != ui.PasteEvent {
		return ui.Action{}
	}
	var a ui.Action
	switch d.focus {
	case d.mode.ID:
		a = d.mode.Update(ev)
	case d.fruit.ID:
		a = d.fruit.Update(ev)
	case d.note.ID:
		a = d.note.Update(ev)
	case d.size.ID:
		a = d.size.Update(ev)
	}
	if a.Used() {
		d.linesDirty = true
	}
	return a
}

func describe(ev ui.Event) string {
	switch ev.Kind {
	case ui.MouseEvent:
		if ev.Mouse.Action != ui.Press {
			return ""
		}
		return "click at " + itoa(ev.Mouse.X) + "," + itoa(ev.Mouse.Y)
	case ui.KeyEvent:
		return "key " + ev.Key
	}
	return ""
}

func inside(r cell.Rect, x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

func (d *agentDemo) Draw(f *ui.Frame, r cell.Rect) {
	colW := min(42, (r.W-9)/2)
	A := cell.Rect{X: r.X + 3, Y: r.Y + 1, W: colW, H: max(r.H-2, 1)}
	B := cell.Rect{X: A.X + A.W + 3, Y: A.Y, W: max(r.X+r.W-3-(A.X+A.W+3), 1), H: A.H}

	needTree := d.linesDirty || d.lastRect != r || d.lastW != f.Buf.W || d.lastH != f.Buf.H
	prevRep := f.Reporter
	if needTree {
		d.own.Reset()
		f.Reporter = tee{&d.own, prevRep}
	}
	prev := kit.Card(f, A, token.Surface)
	x, w := A.X+2, A.W-4
	y := A.Y + 1
	f.Text(x, y, "Order a fruit box", f.Style(ui.TextStrong, 0), w)
	y += 2
	d.mode.Focused = d.focus == d.mode.ID
	d.mode.Draw(f, cell.Rect{X: x, Y: y, W: w, H: 1})
	y += 2
	rows := max(min(8, A.Y+A.H-y-11), 1)
	d.fruit.Focused = d.focus == d.fruit.ID
	d.fruit.Draw(f, cell.Rect{X: x, Y: y, W: w, H: rows}, func(f *ui.Frame, r cell.Rect, it string, st token.State) {
		f.TextCut(r.X+2, r.Y, it, f.Style(ui.TextInk, 0), r.W-3)
	})
	y += rows + 1
	var ns token.State
	if d.focus == d.note.ID {
		ns = token.Focused
	}
	d.note.Draw(f, cell.Rect{X: x, Y: y, W: w, H: 1}, ns)
	y += 3
	d.size.Focused = d.focus == d.size.ID
	d.size.Draw(f, cell.Rect{X: x, Y: y, W: min(16, w), H: 1})
	d.wrap = cell.Rect{X: x + 18, Y: y, W: kit.Checkbox(f, x+18, y, "Gift wrap", d.gift, 0), H: 1}
	f.Region(hit.Region{Rect: d.wrap, ID: hit.Key("gallery.agent.wrap"), Kind: hit.Button, Cursor: hit.CursorPointer})
	y += 2
	d.order = cell.Rect{X: x, Y: y, W: kit.ButtonWidth("Place order"), H: 1}
	kit.Button(f, x, y, "Place order", kit.Primary, 0)
	f.Region(hit.Region{Rect: d.order, ID: hit.Key("gallery.agent.order"), Kind: hit.Button, Cursor: hit.CursorPointer})
	if d.placed != "" {
		f.TextCut(x, y+2, d.placed, f.Style(ui.TextTone.Tone(ui.Success), 0), w)
	}
	if f.Reporting() {
		var fl ui.NodeFlag
		if d.gift {
			fl = ui.NodeChecked
		}
		f.Report(&ui.Node{ID: hit.Key("gallery.agent.wrap"), Name: "gift", Kind: "checkbox", Label: "Gift wrap", Rect: d.wrap, Acts: ui.CanToggle, Flags: fl, Cursor: -1})
		f.Report(&ui.Node{ID: hit.Key("gallery.agent.order"), Name: "order", Kind: "button", Label: "Place order", Rect: d.order, Acts: ui.CanPress, Cursor: -1})
	}
	f.Restore(prev)
	f.Reporter = prevRep

	if needTree {
		t := d.own.Tree(f)
		t.Screen = nil
		d.lines = strings.Split(strings.TrimRight(t.Text(), "\n"), "\n")[1:]
		d.linesDirty = false
		d.lastRect = r
		d.lastW, d.lastH = f.Buf.W, f.Buf.H
	}
	prev = kit.Card(f, B, token.Surface)
	x, w = B.X+2, B.W-4
	y = B.Y + 1
	f.Text(x, y, "What an agent reads", f.Style(ui.TextStrong, 0), w)
	y += 2
	lines := d.lines
	for _, l := range lines {
		if y >= B.Y+B.H-3 {
			break
		}
		st := f.Style(ui.TextInk, 0)
		switch {
		case strings.HasPrefix(l, "  > "):
			st = f.Style(ui.TextTone.Tone(ui.Accent), 0)
		case strings.HasPrefix(l, " "):
			if len(lines) > B.H-6 {
				continue
			}
			st = f.Style(ui.TextFaint, 0)
		}
		f.TextCut(x, y, l, st, w)
		y++
	}
	last := "No agent input yet."
	if d.lastLine != "" {
		last = d.lastLine
	}
	f.TextCut(x, B.Y+B.H-2, last, f.Style(ui.TextMuted, 0), w)
	f.Restore(prev)
	if d.size.IsOpen() {
		d.size.DrawMenu(f, r)
	}
}
