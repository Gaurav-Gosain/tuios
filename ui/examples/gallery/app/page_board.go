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
	register(Page{Name: "board", Order: -70, New: newBoardDemo, App: true, Icon: 0xf0db, Label: "Task board"})
}

var (
	boardCount = ui.DefineSlot("gallery.board.count", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	boardSlot  = ui.DefineSlot("gallery.board.slot", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	boardID    = ui.DefineSlot("gallery.board.id", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
)

type task struct {
	id     int
	title  string
	tag    string
	tone   ui.Tone
	person string
	points int
	idS    string
	ptsS   string
}

var boardNames = []string{"Backlog", "To do", "Doing", "Done"}

const boardCardH = 4

type boardDemo struct {
	cols    [4][]task
	col     int
	row     int
	cards   [4][]cell.Rect
	colAt   []cell.Rect
	drag    bool
	from    [2]int
	to      [2]int
	held    task
	grabX   int
	grabY   int
	px, py  int
	moved   int
	lastMsg string
}

func newBoardDemo() Demo {
	d := &boardDemo{}
	d.cols = [4][]task{
		{
			{id: 101, title: "Pick a name for the plugin store", tag: "design", tone: ui.Accent, person: "Ada Kestrel", points: 2},
			{id: 102, title: "Read the scroll speed from the config", tag: "config", tone: ui.Info, person: "Sam Ortiz", points: 1},
			{id: 103, title: "Measure the cost of a cold start", tag: "perf", tone: ui.Warning, person: "Mira Vale", points: 3},
		},
		{
			{id: 104, title: "Fix the focus ring after a close", tag: "bug", tone: ui.Danger, person: "Sam Ortiz", points: 2},
			{id: 105, title: "Theme picker with a live preview", tag: "feature", tone: ui.Success, person: "Ada Kestrel", points: 5},
			{id: 106, title: "Keys for the task board", tag: "a11y", tone: ui.Info, person: "Lee Park", points: 2},
		},
		{
			{id: 107, title: "Exit motion for every overlay", tag: "motion", tone: ui.Accent, person: "Mira Vale", points: 3},
			{id: 108, title: "Glide the toast stack", tag: "motion", tone: ui.Accent, person: "Lee Park", points: 2},
		},
		{
			{id: 109, title: "Palette hover", tag: "bug", tone: ui.Danger, person: "Ada Kestrel", points: 1},
			{id: 110, title: "Zero allocations per frame", tag: "perf", tone: ui.Warning, person: "Sam Ortiz", points: 8},
		},
	}
	for c := range d.cols {
		for i := range d.cols[c] {
			t := &d.cols[c][i]
			t.idS = "#" + strconv.Itoa(t.id)
			t.ptsS = strconv.Itoa(t.points) + " pt"
		}
	}
	d.col, d.row = 1, 0
	return d
}

func (d *boardDemo) clampRow() {
	d.row = min(max(d.row, 0), max(len(d.cols[d.col])-1, 0))
}

func (d *boardDemo) move(from, to [2]int) {
	src := d.cols[from[0]]
	if from[1] < 0 || from[1] >= len(src) {
		return
	}
	t := src[from[1]]
	d.cols[from[0]] = append(src[:from[1]], src[from[1]+1:]...)
	dst := d.cols[to[0]]
	at := min(max(to[1], 0), len(dst))
	dst = append(dst, task{})
	copy(dst[at+1:], dst[at:])
	dst[at] = t
	d.cols[to[0]] = dst
	d.col, d.row = to[0], at
	if from[0] != to[0] {
		d.lastMsg = "Moved #" + strconv.Itoa(t.id) + " to " + boardNames[to[0]] + "."
	}
}

func (d *boardDemo) Update(ev ui.Event) ui.Action {
	if ev.Kind == ui.MouseEvent {
		return d.mouse(ev.Mouse)
	}
	switch {
	case ev.Is("esc") && d.drag:
		d.drag = false
	case ev.Is("left", "h"):
		d.col = max(d.col-1, 0)
		d.clampRow()
	case ev.Is("right", "l"):
		d.col = min(d.col+1, len(d.cols)-1)
		d.clampRow()
	case ev.Is("up", "k"):
		d.row = max(d.row-1, 0)
	case ev.Is("down", "j"):
		d.row++
		d.clampRow()
	case ev.Is("shift+left", "H"):
		if d.col > 0 && len(d.cols[d.col]) > 0 {
			d.move([2]int{d.col, d.row}, [2]int{d.col - 1, d.row})
		}
	case ev.Is("shift+right", "L"):
		if d.col < len(d.cols)-1 && len(d.cols[d.col]) > 0 {
			d.move([2]int{d.col, d.row}, [2]int{d.col + 1, d.row})
		}
	case ev.Is("shift+up", "K"):
		if d.row > 0 {
			d.move([2]int{d.col, d.row}, [2]int{d.col, d.row - 1})
		}
	case ev.Is("shift+down", "J"):
		if d.row < len(d.cols[d.col])-1 {
			d.move([2]int{d.col, d.row}, [2]int{d.col, d.row + 1})
		}
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

func (d *boardDemo) cardAt(x, y int) (int, int, bool) {
	for c := range d.cards {
		for i, r := range d.cards[c] {
			if inRect(r, x, y) {
				return c, i, true
			}
		}
	}
	return 0, 0, false
}

func (d *boardDemo) dropAt(x, y int) ([2]int, bool) {
	for c, r := range d.colAt {
		if x < r.X || x >= r.X+r.W {
			continue
		}
		i := (y - (r.Y + 3) + boardCardH/2) / (boardCardH + 1)
		n := len(d.cols[c])
		if c == d.from[0] {
			n--
		}
		return [2]int{c, min(max(i, 0), n)}, true
	}
	return [2]int{}, false
}

func (d *boardDemo) mouse(m ui.Mouse) ui.Action {
	switch m.Action {
	case ui.Press:
		if m.Button != ui.Left {
			return ui.Action{}
		}
		if c, i, ok := d.cardAt(m.X, m.Y); ok {
			d.col, d.row = c, i
			d.drag, d.moved = true, 0
			d.from, d.to = [2]int{c, i}, [2]int{c, i}
			d.held = d.cols[c][i]
			r := d.cards[c][i]
			d.grabX, d.grabY = m.X-r.X, m.Y-r.Y
			d.px, d.py = m.X, m.Y
			return ui.Action{Kind: ui.Handled}
		}
	case ui.Motion:
		if d.drag {
			d.px, d.py = m.X, m.Y
			d.moved++
			if to, ok := d.dropAt(m.X, m.Y-d.grabY+1); ok {
				d.to = to
			}
			return ui.Action{Kind: ui.Handled}
		}
	case ui.Release:
		if d.drag {
			d.drag = false
			if d.moved > 0 {
				d.move(d.from, d.to)
			}
			return ui.Action{Kind: ui.Handled}
		}
	}
	return ui.Action{}
}

func (d *boardDemo) Draw(f *ui.Frame, r cell.Rect) {
	in := layout.Inset(r, 1, 2, 0, 2)
	if in.W < 40 || in.H < 8 {
		return
	}
	foot := cell.Rect{X: in.X, Y: in.Y + in.H - 1, W: in.W, H: 1}
	board := cell.Rect{X: in.X, Y: in.Y, W: in.W, H: in.H - 2}
	d.colAt = layout.Grid(board, 2, 22, len(d.cols), d.colAt)
	for c := range d.colAt {
		d.colAt[c].H = board.H
		d.drawColumn(f, c, d.colAt[c])
	}
	msg := d.lastMsg
	if msg == "" {
		msg = "Drag a card, or press shift and an arrow to move the selected card."
	}
	textHints(f, cell.Rect{X: foot.X, Y: foot.Y, W: max(0, foot.W-ui.Width(msg)-3), H: 1}, boardHints, 2)
	f.TextR(foot.X+foot.W, foot.Y, msg, f.Style(ui.TextMuted, 0))
	if d.drag && d.moved > 0 {
		d.drawGhost(f, r)
	}
}

var boardHints = []kit.Hint{
	{Key: "← ↑ ↓ →", Label: "select", Priority: 3},
	{Key: "shift+arrow", Label: "move", Priority: 2},
	{Key: "esc", Label: "cancel a drag", Priority: 1},
}

func (d *boardDemo) drawColumn(f *ui.Frame, c int, r cell.Rect) {
	prev := kit.Card(f, r, token.Surface)
	defer f.Restore(prev)
	n := len(d.cols[c])
	f.Text(r.X+2, r.Y+1, boardNames[c], f.Style(ui.TextStrong, 0), r.W-8)
	f.TextR(r.X+r.W-2, r.Y+1, smallInt(n), f.Style(boardCount, 0))
	d.cards[c] = d.cards[c][:0]
	y := r.Y + 3
	slot := 0
	dragging := d.drag && d.moved > 0
	for i, t := range d.cols[c] {
		if dragging && d.from == [2]int{c, i} {
			d.cards[c] = append(d.cards[c], cell.Rect{})
			continue
		}
		if dragging && d.to == [2]int{c, slot} {
			y = d.drawDrop(f, r, y)
		}
		cr := cell.Rect{X: r.X + 1, Y: y, W: r.W - 2, H: boardCardH}
		if y+boardCardH > r.Y+r.H-1 {
			d.cards[c] = append(d.cards[c], cell.Rect{})
			continue
		}
		d.cards[c] = append(d.cards[c], cr)
		sel := !dragging && c == d.col && i == d.row
		d.drawCard(f, cr, t, sel, hit.Key("gallery.board.card").Sub(t.id))
		y += boardCardH + 1
		slot++
	}
	if dragging && d.to == [2]int{c, slot} {
		d.drawDrop(f, r, y)
	}
	if n == 0 && !dragging {
		f.Text(r.X+2, r.Y+3, "No cards", f.Style(ui.TextFaint, 0), r.W-4)
	}
}

func (d *boardDemo) drawDrop(f *ui.Frame, r cell.Rect, y int) int {
	if y+boardCardH > r.Y+r.H-1 {
		return y
	}
	st := f.Style(boardSlot, 0)
	for x := r.X + 1; x < r.X+r.W-1; x++ {
		f.Set(x, y, '╌', st)
		f.Set(x, y+boardCardH-1, '╌', st)
	}
	f.TextCut(r.X+3, y+1, "Drop here", f.Style(boardSlot, 0), r.W-6)
	return y + boardCardH + 1
}

func (d *boardDemo) drawCard(f *ui.Frame, r cell.Rect, t task, sel bool, id hit.ID) {
	st := token.State(0)
	if sel {
		st = token.Selected | token.Focused
	}
	if f.Hovered(id) {
		st |= token.Hover
	}
	prev := f.On(token.Raised, st)
	f.FillSlot(r, ui.Surface, st)
	f.LipsIn(r, token.Raised, st)
	if sel {
		bar := f.Style(boardSlot, st)
		for y := r.Y; y < r.Y+r.H; y++ {
			f.Set(r.X, y, f.Glyph.Bar, bar)
		}
	}
	f.Region(hit.Region{Rect: r, ID: id, Kind: hit.Row, Cursor: hit.CursorPointer})
	f.TextCut(r.X+2, r.Y, t.title, f.Style(ui.TextInk, st), r.W-4)
	x := r.X + 2
	x += kit.Badge(f, x, r.Y+2, t.tag, t.tone) + 1
	f.Text(x, r.Y+2, t.idS, f.Style(boardID, st), 6)
	end := r.X + r.W - 2
	kit.Avatar(f, end-kit.AvatarWidth, r.Y+2, t.person)
	f.TextR(end-kit.AvatarWidth-1, r.Y+2, t.ptsS, f.Style(boardID, st))
	f.Restore(prev)
}

func (d *boardDemo) drawGhost(f *ui.Frame, screen cell.Rect) {
	w := d.colAt[0].W - 2
	r := cell.Rect{X: d.px - d.grabX, Y: d.py - d.grabY, W: w, H: boardCardH}
	r.X = min(max(r.X, screen.X), screen.X+screen.W-w)
	r.Y = min(max(r.Y, screen.Y), screen.Y+screen.H-boardCardH)
	f.Float()
	f.Shadow(r)
	d.drawCard(f, r, d.held, true, 0)
}
