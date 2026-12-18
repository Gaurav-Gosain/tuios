package cli

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

func runChoose(args []string, io IO) int {
	fs := newFlags("choose", "choose [FLAGS] [ITEM...]",
		"Choose items from a list and print them, one a line. With no ITEM, read the\n"+
			"items from standard input, one a line. Type to filter the list.", io)
	header := fs.String("header", "", "a title above the list")
	multi := fs.Bool("multi", false, "let the person choose more than one item with space or tab")
	rows := fs.Int("height", 10, "the most rows the list shows")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	items := fs.Args()
	if len(items) == 0 {
		sc := bufio.NewScanner(io.In)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			if l := strings.TrimRight(sc.Text(), "\r"); l != "" {
				items = append(items, l)
			}
		}
	}
	if len(items) == 0 {
		fmt.Fprintln(io.Err, "kit choose: there are no items. Give them as arguments or on standard input.")
		return Usage
	}
	c := &chooser{items: items, multi: *multi, header: *header, chosen: make([]bool, len(items))}
	c.refilter()
	shown := min(len(items), max(*rows, 1))
	top := 1
	if c.header != "" {
		top = 2
	}
	host, code, ok := fs.open(top + shown + 1)
	if !ok {
		return code
	}
	c.list.ID = hit.Key("kit.choose")
	c.list.Focused = true
	done := false
	err := host.Run(c.draw, func(ev ui.Event) bool {
		var stop bool
		done, stop = c.update(ev)
		return stop
	})
	host.Close()
	if err != nil || !done {
		return Cancel
	}
	n := 0
	for i, on := range c.chosen {
		if on {
			fmt.Fprintln(io.Out, items[i])
			n++
		}
	}
	if n == 0 {
		return No
	}
	return OK
}

type chooser struct {
	items  []string
	multi  bool
	header string
	chosen []bool
	query  []rune
	col    behavior.Collection
	list   kit.List[int]
}

func (c *chooser) refilter() {
	c.col.Filter(string(c.query), len(c.items), func(i int) string { return c.items[i] })
	c.list.Items = func(k int) int { return k }
	c.list.Len = c.col.Len
	c.list.Jump(0)
}

func (c *chooser) draw(f *ui.Frame) {
	f.FillSlot(f.Rect(), ui.Surface, 0)
	w := f.Buf.W
	y := 0
	if c.header != "" {
		f.TextCut(1, 0, c.header, f.Style(ui.TextStrong, 0), w-2)
		y++
	}
	prompt := f.Style(ui.TextTone, 0)
	f.Text(1, y, "›", prompt, 1)
	if len(c.query) == 0 {
		f.Text(3, y, "Type to filter", f.Style(ui.TextFaint, 0), w-4)
	} else {
		n := f.Text(3, y, string(c.query), f.Style(ui.TextInk, 0), w-4)
		f.Set(3+n, y, '▏', prompt)
	}
	count := strconv.Itoa(c.col.Len()) + " of " + strconv.Itoa(len(c.items))
	f.TextR(w-1, y, count, f.Style(ui.TextFaint, 0))
	lr := cell.Rect{X: 0, Y: y + 1, W: w, H: f.Buf.H - y - 2}
	if c.col.Len() == 0 {
		f.Text(3, lr.Y, "No items match.", f.Style(ui.TextMuted, 0), w-4)
	}
	c.list.Draw(f, lr, func(f *ui.Frame, r cell.Rect, k int, st token.State) {
		m := c.col.At(k)
		i := m.Index
		x := r.X + 3
		if c.multi {
			mark, ms := "○", f.Style(ui.TextFaint, st)
			if c.chosen[i] {
				mark, ms = "●", f.Style(ui.TextTone, st)
			}
			f.Text(x, r.Y, mark, ms, 1)
			x += 2
		}
		c.label(f, x, r.Y, r.X+r.W-x-1, c.items[i], c.col.Positions(m), st)
	})
	hints := []kit.Hint{{Key: "↑↓", Label: "move", Priority: 1}, {Key: "↵", Label: "choose", Priority: 3}, {Key: "esc", Label: "cancel", Priority: 2}}
	if c.multi {
		hints = append(hints, kit.Hint{Key: "tab", Label: "mark", Priority: 3})
	}
	kit.Hints(f, cell.Rect{X: 1, Y: f.Buf.H - 1, W: w - 2, H: 1}, hints, 2)
}

// label draws item i with the letters the filter matched in the accent.
func (c *chooser) label(f *ui.Frame, x, y, room int, s string, pos []int, st token.State) {
	ink, mark := f.Style(ui.TextInk, st), f.Style(ui.TextMatch, st)
	at := 0
	for b, r := range s {
		if at >= room {
			return
		}
		st := ink
		if len(pos) > 0 && pos[0] == b {
			st, pos = mark, pos[1:]
		}
		at += f.Text(x+at, y, string(r), st, room-at)
	}
}

// update takes one input. It reports whether the person answered and
// whether the list closes.
func (c *chooser) update(ev ui.Event) (done, stop bool) {
	cur := func() int {
		if c.col.Len() == 0 {
			return -1
		}
		return c.col.At(min(c.list.Cursor, c.col.Len()-1)).Index
	}
	switch {
	case ev.Is("esc", "ctrl+c"):
		return false, true
	case ev.Is("enter"):
		i := cur()
		if i < 0 {
			return false, false
		}
		if !c.multi || !c.any() {
			c.chosen[i] = true
		}
		return true, true
	case c.multi && ev.Is("tab", "space"):
		if i := cur(); i >= 0 {
			c.chosen[i] = !c.chosen[i]
			c.list.Jump(c.list.Cursor + 1)
		}
		return false, false
	case ev.Is("backspace"):
		if len(c.query) > 0 {
			c.query = c.query[:len(c.query)-1]
			c.refilter()
		}
		return false, false
	case ev.Is("ctrl+u"):
		c.query = c.query[:0]
		c.refilter()
		return false, false
	case ev.Kind == ui.PasteEvent || ev.Kind == ui.KeyEvent && typed(ev):
		c.query = append(c.query, []rune(ev.Text)...)
		c.refilter()
		return false, false
	}
	a := c.list.Update(ev)
	if a.Kind == ui.Activate && ev.Kind == ui.MouseEvent {
		if i := cur(); i >= 0 {
			if c.multi {
				c.chosen[i] = !c.chosen[i]
				return false, false
			}
			c.chosen[i] = true
			return true, true
		}
	}
	return false, false
}

func (c *chooser) any() bool {
	for _, on := range c.chosen {
		if on {
			return true
		}
	}
	return false
}

// typed reports a key that types text: a printable letter with no ctrl or
// alt held.
func typed(ev ui.Event) bool {
	if ev.Text == "" || strings.Contains(ev.Key, "ctrl+") || strings.Contains(ev.Key, "alt+") {
		return false
	}
	for _, r := range ev.Text {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}
