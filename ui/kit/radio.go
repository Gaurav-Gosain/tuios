package kit

import (
	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

var (
	radioOn    = ui.DefineSlot("radio.on", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent})
	radioOff   = ui.DefineSlot("radio.off", ui.Spec{Fg: ui.Faint, Bg: ui.Fill})
	radioHover = ui.DefineSlot("radio.hover", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})
	radioLabel = ui.DefineSlot("radio.label", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
	radioHelp  = ui.DefineSlot("radio.help", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})
)

// RadioOption is one choice of a RadioGroup.
type RadioOption struct {
	Label string
	// Help is muted text under the label. It wraps and never cuts. Empty
	// draws none.
	Help     string
	Disabled bool
}

// RadioGroup is a set of choices where exactly one is picked. The arrow
// keys move the pick to the next choice that is not disabled, and wrap. A
// click on a choice or its label picks it.
type RadioGroup struct {
	// ID is the hit id of the group. Choices take ids under it.
	ID      hit.ID
	Options []RadioOption
	// Value is the index of the picked choice, or -1 for none.
	Value int
	// Focused draws the focus mark on the picked choice.
	Focused bool
	// Disabled draws the group faint and ignores input.
	Disabled bool
	// Row lays the choices out side by side, two cells apart. Help lines
	// are not drawn in a row.
	Row bool
	// Name is the ref an agent reads the group by.
	Name string

	rects []cell.Rect
	helps []radioWrap
}

type radioWrap struct {
	help  string
	w     int
	lines []string
}

// Height is the rows Draw uses in w cells: one per choice and the lines of
// each help text, or one for a row.
func (g *RadioGroup) Height(w int) int {
	if g.Row {
		return 1
	}
	n := 0
	for i := range g.Options {
		n += 1 + len(g.helpLines(i, w))
	}
	return n
}

func (g *RadioGroup) helpLines(i, w int) []string {
	help := g.Options[i].Help
	if help == "" {
		return nil
	}
	tw := max(w-4, 1)
	for len(g.helps) < len(g.Options) {
		g.helps = append(g.helps, radioWrap{})
	}
	c := &g.helps[i]
	if c.w == tw && c.help == help {
		return c.lines
	}
	c.help = help
	c.w = tw
	c.lines = cellstr.Wrap(help, tw, cellstr.WrapOptions{})
	return c.lines
}

func (g *RadioGroup) usable(i int) bool {
	return i >= 0 && i < len(g.Options) && !g.Options[i].Disabled
}

func (g *RadioGroup) step(d int) ui.Action {
	n := len(g.Options)
	from := g.Value
	if from < 0 {
		from = -d
		if d < 0 {
			from = n
		}
	}
	for k := 1; k <= n; k++ {
		i := ((from+d*k)%n + n) % n
		if g.usable(i) {
			return g.pick(i)
		}
	}
	return ui.Action{Kind: ui.Handled}
}

func (g *RadioGroup) pick(i int) ui.Action {
	if i == g.Value {
		return ui.Action{Kind: ui.Handled}
	}
	g.Value = i
	return ui.Action{Kind: ui.Change, Index: i, Text: g.Options[i].Label}
}

// Update handles one event. Change carries the new Value and its label.
func (g *RadioGroup) Update(ev ui.Event) ui.Action {
	if g.Disabled || len(g.Options) == 0 {
		return ui.Action{}
	}
	switch ev.Kind {
	case ui.KeyEvent:
		switch ev.Key {
		case "down", "right", "j", "l":
			return g.step(1)
		case "up", "left", "k", "h":
			return g.step(-1)
		case "space", "enter":
			if g.Value < 0 {
				return g.step(1)
			}
			return ui.Action{Kind: ui.Handled}
		}
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action != ui.Press || m.Button != ui.Left {
			return ui.Action{}
		}
		for i, r := range g.rects {
			if inside(r, m.X, m.Y) && g.usable(i) {
				return g.pick(i)
			}
		}
	}
	return ui.Action{}
}

// Draw draws the group from the top left of r.
func (g *RadioGroup) Draw(f *ui.Frame, r cell.Rect) {
	if cap(g.rects) < len(g.Options) {
		g.rects = make([]cell.Rect, len(g.Options))
	}
	g.rects = g.rects[:len(g.Options)]
	x, y := r.X, r.Y
	for i, o := range g.Options {
		id := g.ID.Sub(i)
		var st token.State
		if g.Disabled || o.Disabled {
			st = token.Disabled
		} else if f.Hovered(id) {
			st = token.Hover
		}
		w := min(radioWidth(f, o.Label), r.X+r.W-x)
		if g.Row && i > 0 && x+w > r.X+r.W {
			break
		}
		g.rects[i] = cell.Rect{X: x, Y: y, W: w, H: 1}
		f.Region(hit.Region{Rect: g.rects[i], ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
		n := g.mark(f, x, y, i == g.Value, st)
		lw := f.TextCut(x+n, y, o.Label, f.Style(radioLabel, st), r.X+r.W-x-n)
		if g.Focused && i == g.Value && !g.Disabled {
			focusRing(f, cell.Rect{X: x + n, Y: y, W: lw, H: 1})
		}
		if g.Row {
			x += n + lw + 3
			continue
		}
		y++
		hs := f.Style(radioHelp, st&token.Disabled)
		for _, s := range g.helpLines(i, r.W) {
			f.TextCut(x+n, y, s, hs, r.X+r.W-x-n)
			y++
		}
	}
	if f.Reporting() {
		g.report(f, r)
	}
}

func radioWidth(f *ui.Frame, label string) int {
	if radioBracket(f) {
		return 4 + ui.Width(label)
	}
	return 2 + ui.Width(label)
}

func radioBracket(f *ui.Frame) bool {
	return f.Glyph != nil && (f.Glyph.CapL == ' ' || f.Flat() && f.Glyph == &ui.NerdGlyphs)
}

func (g *RadioGroup) mark(f *ui.Frame, x, y int, on bool, st token.State) int {
	s := radioOff
	switch {
	case on:
		s = radioOn
	case st&token.Hover != 0:
		s = radioHover
	}
	if st&token.Disabled != 0 {
		s = radioOff
	}
	if radioBracket(f) {
		mark := ' '
		if on {
			mark = '*'
			if f.Glyph == &ui.NerdGlyphs {
				mark = '●'
			}
		}
		lb := f.Style(ui.TextMuted, st&token.Disabled)
		f.Set(x, y, '(', lb)
		f.Set(x+1, y, mark, f.Style(s, st&token.Disabled))
		f.Set(x+2, y, ')', lb)
		return 4
	}
	mark := '\U000f043d'
	if on {
		mark = '\U000f043e'
	}
	f.Set(x, y, mark, f.Style(s, st&token.Disabled))
	return 2
}

func (g *RadioGroup) report(f *ui.Frame, r cell.Rect) {
	nd := ui.Node{ID: g.ID, Name: g.Name, Kind: "radio", Label: g.Name, Rect: r, Acts: ui.CanSelect,
		Total: len(g.Options), Cursor: g.Value, Prev: "up", Next: "down"}
	if g.Focused {
		nd.Flags |= ui.NodeFocused
	}
	if g.Disabled {
		nd.Flags |= ui.NodeDisabled
		nd.Acts = 0
	}
	items := make([]ui.Item, min(len(g.Options), maxItems))
	for i := range items {
		items[i] = ui.Item{Label: g.Options[i].Label, Rect: g.rects[i], Disabled: g.Options[i].Disabled}
	}
	nd.Items = items
	if g.Value >= 0 && g.Value < len(g.Options) {
		nd.Value = g.Options[g.Value].Label
	}
	f.Report(&nd)
}
