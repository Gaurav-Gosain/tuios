package kit

import (
	"strconv"
	"sync"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
)

var (
	pagerLink     = ui.DefineSlot("pagination.page", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	pagerHover    = ui.DefineSlot("pagination.hover", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	pagerOff      = ui.DefineSlot("pagination.off", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	pagerCurrent  = ui.DefineSlot("pagination.current", ui.Spec{Bg: ui.Step, Fg: ui.Ink, Attrs: cell.Bold})
	pagerCap      = ui.DefineSlot("pagination.current.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Step})
	pagerFocus    = ui.DefineSlot("pagination.focus", ui.Spec{Bg: ui.Tint, Fg: ui.Text, Tone: ui.Accent, Attrs: cell.Bold})
	pagerFocusCap = ui.DefineSlot("pagination.focus.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Tint, Tone: ui.Accent})
	pagerFlat     = ui.DefineSlot("pagination.flat", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Reverse | cell.Bold})
)

// Pagination draws the pages of a long list on one row: a previous arrow,
// the page numbers around the current page, and a next arrow. Gaps in the
// numbers show as an ellipsis. On a narrow row it draws "3 / 10" between
// the arrows.
type Pagination struct {
	ID hit.ID
	// Page is the current page, from 0. Pages is the count of pages.
	Page, Pages int
	Focused     bool
	Name        string

	hits []pageHit
}

type pageHit struct {
	r    cell.Rect
	page int
}

// Update moves to the previous or the next page with the arrow keys, and
// to the first or the last with home and end. A click on an arrow or a
// number moves there. It reports Change with the page in Index.
func (p *Pagination) Update(ev ui.Event) ui.Action {
	to := p.Page
	if ev.Kind == ui.MouseEvent {
		m := ev.Mouse
		if m.Action != ui.Press || m.Button != ui.Left {
			return ui.Action{}
		}
		hitOne := false
		for _, h := range p.hits {
			if inside(h.r, m.X, m.Y) {
				to, hitOne = h.page, true
			}
		}
		if !hitOne {
			return ui.Action{}
		}
	} else {
		switch {
		case ev.Is("left", "h", "pgup"):
			to--
		case ev.Is("right", "l", "pgdown"):
			to++
		case ev.Is("home"):
			to = 0
		case ev.Is("end"):
			to = p.Pages - 1
		default:
			return ui.Action{}
		}
	}
	to = max(min(to, p.Pages-1), 0)
	if to == p.Page {
		return ui.Action{Kind: ui.Handled}
	}
	p.Page = to
	return ui.Action{Kind: ui.Change, Index: to}
}

var (
	smallIntsOnce sync.Once
	smallIntsVal  *[1024]string
)

func smallInts() *[1024]string {
	smallIntsOnce.Do(func() {

		var a [1024]string
		for i := range a {
			a[i] = strconv.Itoa(i)
		}
		smallIntsVal = &a
		return
	})
	return smallIntsVal
}

func intText(n int) string {
	table := smallInts()
	if n >= 0 && n < len(table) {
		return table[n]
	}
	return strconv.Itoa(n)
}

func (p *Pagination) window(buf *[7]int) []int {
	n, c := p.Pages, p.Page
	if n <= 7 {
		for i := range n {
			buf[i] = i
		}
		return buf[:n]
	}
	switch {
	case c <= 3:
		*buf = [7]int{0, 1, 2, 3, 4, -1, n - 1}
	case c >= n-4:
		*buf = [7]int{0, -1, n - 5, n - 4, n - 3, n - 2, n - 1}
	default:
		*buf = [7]int{0, -1, c - 1, c, c + 1, -1, n - 1}
	}
	return buf[:]
}

// Draw draws the pages on the top row of r.
func (p *Pagination) Draw(f *ui.Frame, r cell.Rect) {
	p.hits = p.hits[:0]
	if p.Pages <= 0 || r.W < 9 || r.H <= 0 {
		return
	}
	p.Page = max(min(p.Page, p.Pages-1), 0)
	prev, next := '\uf053', '\uf054'
	if f.Glyph == &ui.ASCIIGlyphs {
		prev, next = '<', '>'
	}
	var wbuf [7]int
	win := p.window(&wbuf)
	w := 6
	for _, i := range win {
		w++
		if i >= 0 {
			w += len(intText(i + 1))
		}
		w += 2
	}
	x, end := r.X, r.X+r.W
	x = p.arrow(f, x, r.Y, prev, p.Page-1, 0)
	if w > r.W {
		st := f.Style(pagerHover, 0)
		a := intText(p.Page + 1)
		b := intText(p.Pages)
		maxW := end - x - 4
		tx := x + 1
		var drawn int
		if len(a)+3+len(b) <= maxW {
			drawn += f.Text(tx+drawn, r.Y, a, st, maxW-drawn)
			drawn += f.Text(tx+drawn, r.Y, " / ", st, maxW-drawn)
			drawn += f.Text(tx+drawn, r.Y, b, st, maxW-drawn)
		} else {
			drawn = f.TextCut(tx, r.Y, a+" / "+b, st, maxW)
		}
		x += 1 + drawn + 1
		p.arrow(f, x+1, r.Y, next, p.Page+1, 1)
		p.report(f, r)
		return
	}
	x++
	for _, i := range win {
		if i < 0 {
			f.Set(x+1, r.Y, f.Glyph.Ellipsis, f.Style(pagerOff, 0))
			x += 3
			continue
		}
		s := intText(i + 1)
		cr := cell.Rect{X: x, Y: r.Y, W: len(s) + 2, H: 1}
		p.number(f, cr, s, i)
		x += cr.W
	}
	p.arrow(f, x+1, r.Y, next, p.Page+1, 1)
	p.report(f, r)
}

func (p *Pagination) number(f *ui.Frame, cr cell.Rect, s string, i int) {
	id := p.ID.Sub(2 + i)
	if p.ID != 0 {
		f.Region(hit.Region{Rect: cr, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer, Index: i})
	}
	p.hits = append(p.hits, pageHit{r: cr, page: i})
	if i != p.Page {
		st := pagerLink
		if p.ID != 0 && f.Hovered(id) {
			st = pagerHover
		}
		f.Text(cr.X+1, cr.Y, s, f.Style(st, 0), len(s))
		return
	}
	if f.Flat() || f.Glyph.CapL == ' ' {
		st := f.Style(pagerFlat, 0)
		f.Set(cr.X, cr.Y, ' ', st)
		f.Text(cr.X+1, cr.Y, s, st, len(s))
		f.Set(cr.X+1+len(s), cr.Y, ' ', st)
		return
	}
	body, cp := pagerCurrent, pagerCap
	if p.Focused {
		body, cp = pagerFocus, pagerFocusCap
	}
	f.Set(cr.X, cr.Y, f.Glyph.CapL, f.Style(cp, 0))
	f.Text(cr.X+1, cr.Y, s, f.Style(body, 0), len(s))
	f.Set(cr.X+cr.W-1, cr.Y, f.Glyph.CapR, f.Style(cp, 0))
}

func (p *Pagination) arrow(f *ui.Frame, x, y int, g rune, to, k int) int {
	cr := cell.Rect{X: x, Y: y, W: 3, H: 1}
	st := pagerOff
	if to >= 0 && to < p.Pages {
		st = pagerLink
		id := p.ID.Sub(k)
		if p.ID != 0 {
			f.Region(hit.Region{Rect: cr, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer})
			if f.Hovered(id) {
				st = pagerHover
			}
		}
		p.hits = append(p.hits, pageHit{r: cr, page: to})
	}
	f.Set(x+1, y, g, f.Style(st, 0))
	return x + 3
}

func (p *Pagination) report(f *ui.Frame, r cell.Rect) {
	if !f.Reporting() {
		return
	}
	nd := ui.Node{ID: p.ID, Name: p.Name, Kind: "pagination", Label: p.Name, Rect: r, Acts: ui.CanSelect,
		Total: p.Pages, Cursor: p.Page, Value: strconv.Itoa(p.Page + 1), Prev: "left", Next: "right"}
	if p.Focused {
		nd.Flags |= ui.NodeFocused
	}
	f.Report(&nd)
}
