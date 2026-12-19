package app

import (
	"strconv"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "select", Order: 33, New: newSelectDemo})
}

const selectLog = `12:04:31 attach  session tuios-crew, 4 panes
12:04:31 attach  reply hook armed for pane 87eaa167
12:04:32 build   go build ./cmd/tuios (1.8s)
12:04:35 test    ok  tuios.dev/ui/behavior 0.015s
12:04:36 test    ok  tuios.dev/ui/kit 0.234s
12:04:39 test    FAIL internal/session TestAttach (0.41s)
12:04:39 test        attach_test.go:88: reply hook raced
12:04:40 agent   build is waiting for input
12:04:52 agent   build resumed after the reply
12:05:03 test    ok  internal/session 1.204s
12:05:04 lint    golangci-lint: no issues
12:05:06 done    all checks passed`

const selectCode = `func (c *Clicks) Press(x, y int, now time.Time, window time.Duration) int {
	near := c.N > 0 && y == c.Y && x-c.X <= 1 && c.X-x <= 1
	if near && c.N < 3 && now.Sub(c.At) <= window {
		c.N++
	} else {
		c.N = 1
	}
	return c.N
}`

type selectDemo struct {
	name  kit.Input
	log   *kit.TextView
	code  *kit.Code
	focus int
	said  string
	cols  []cell.Rect
}

func newSelectDemo() Demo {
	d := &selectDemo{}
	d.name = kit.Input{ID: hit.Key("gallery.select.name"), Icon: '›', Cursor: ui.CursorDrawn}
	d.name.SetValue("fix the reply hook race in attach")
	d.name.Select(8, 18)
	d.log = kit.NewTextView(selectLog)
	d.log.ID = hit.Key("gallery.select.log")
	d.log.Select(len("12:04:31 attach  session tuios-crew, 4 panes\n12:04:31 attach  "), len("12:04:31 attach  session tuios-crew, 4 panes\n12:04:31 attach  reply hook armed for pane 87eaa167\n12:04:32 build   go build"))
	d.code = &kit.Code{ID: hit.Key("gallery.select.code"), Name: "code", Source: selectCode, Lang: "go", NoHeader: true}
	return d
}

func (d *selectDemo) parts() [3]interface{ Update(ui.Event) ui.Action } {
	return [3]interface{ Update(ui.Event) ui.Action }{&d.name, d.log, d.code}
}

func (d *selectDemo) Update(ev ui.Event) ui.Action {
	ps := d.parts()
	if ev.Kind == ui.MouseEvent {
		var out ui.Action
		for i, p := range ps {
			if a := p.Update(ev); a.Used() {
				if ev.Mouse.Action == ui.Press {
					d.focus = i
					d.said = ""
				}
				out = a
			}
		}
		return out
	}
	d.code.Focused = d.focus == 2
	a := ps[d.focus].Update(ev)
	switch a.Kind {
	case ui.Copy, ui.Cut:
		d.said = "Copied " + strconv.Itoa(len([]rune(a.Text))) + " characters."
	case ui.Change:
		d.said = ""
	}
	return a
}

func (d *selectDemo) Draw(f *ui.Frame, r cell.Rect) {
	in := layout.Inset(r, 0, 3, 0, 3)
	d.cols = layout.Row(in, 4, []layout.Item{{Min: 44, Grow: 3, Priority: 2}, {Min: 28, Max: 40, Grow: 1, Priority: 1}}, d.cols)
	L := d.cols[0]
	card := cell.Rect{X: L.X, Y: L.Y, W: L.W, H: min(L.H, 30)}
	prev := kit.Card(f, card, token.Surface)
	x, w := card.X+2, card.W-4
	y := card.Y + 1
	f.Text(x, y, "Select text with the mouse", f.Style(ui.TextStrong, 0), w)
	y += 2
	st := func(i int) token.State {
		if d.focus == i {
			return token.Focused
		}
		return 0
	}
	f.TextCut(x, y, "A text field", f.Style(ui.TextMuted, 0), w)
	d.name.Draw(f, cell.Rect{X: x, Y: y + 2, W: w, H: 1}, st(0))
	y += 5
	f.TextCut(x, y, "A log, read-only", f.Style(ui.TextMuted, 0), w)
	logH := min(6, max(card.Y+card.H-y-13, 2))
	d.log.Draw(f, cell.Rect{X: x, Y: y + 2, W: w, H: logH}, st(1))
	y += logH + 3
	f.TextCut(x, y, "A code block, read-only", f.Style(ui.TextMuted, 0), w)
	d.code.Focused = d.focus == 2
	codeH := min(d.code.Height(w), max(card.Y+card.H-y-3, 1))
	d.code.Draw(f, cell.Rect{X: x, Y: y + 2, W: w, H: codeH})
	f.Restore(prev)

	R := d.cols[1]
	if R.Empty() {
		return
	}
	ry := R.Y + 1
	f.Text(R.X, ry, "Try it", f.Style(ui.TextStrong, 0), R.W)
	ry += 2
	for _, l := range [...]string{
		"Double click selects a word.",
		"Triple click selects the line.",
		"Drag to select.",
		"Drag past the edge to scroll.",
		"Drag after a double click selects words.",
		"Shift and click extends the selection.",
		"ctrl c copies the selection.",
		"Typing replaces the selection.",
	} {
		if ry >= R.Y+R.H {
			break
		}
		f.TextCut(R.X, ry, l, f.Style(ui.TextInk, 0), R.W)
		ry += 2
	}
	if d.said != "" && ry < R.Y+R.H {
		f.TextCut(R.X, ry, d.said, f.Style(ui.TextTone.Tone(ui.Success), 0), R.W)
	}
}
