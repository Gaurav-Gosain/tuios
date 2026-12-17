package kit

import (
	"time"
	"unicode/utf8"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

var (
	paletteField   = ui.DefineSlot("palette.field", ui.Spec{Bg: ui.Down, Fg: ui.Ink})
	paletteIcon    = ui.DefineSlot("palette.field.icon", ui.Spec{Bg: ui.Down, Fg: ui.Text, Tone: ui.Accent})
	paletteHolder  = ui.DefineSlot("palette.field.placeholder", ui.Spec{Bg: ui.Down, Fg: ui.Faint})
	paletteCount   = ui.DefineSlot("palette.field.count", ui.Spec{Bg: ui.Down, Fg: ui.Faint})
	paletteCaret   = ui.DefineSlot("palette.field.caret", ui.Spec{Bg: ui.Down, Fg: ui.Text, Tone: ui.Accent})
	paletteGroup   = ui.DefineSlot("palette.group", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	paletteRowIcon = ui.DefineSlot("palette.row.icon", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	paletteLabel   = ui.DefineSlot("palette.row.label", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	paletteFocus   = ui.DefineSlot("palette.row.label.focused", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	paletteMatch   = ui.DefineSlot("palette.row.match", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent, Attrs: cell.Bold})
	paletteDetail  = ui.DefineSlot("palette.row.detail", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	paletteOn      = ui.DefineSlot("palette.row.on", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	paletteFooter  = ui.DefineSlot("palette.footer", ui.Spec{Bg: ui.Rest, Fg: ui.Muted})
	paletteEmpty   = ui.DefineSlot("palette.empty", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
)

// PaletteItem is one command in a palette.
type PaletteItem struct {
	// Icon is a Nerd Font glyph drawn muted before the label, or 0.
	Icon rune
	// Label is the command in plain words: "Pick a theme".
	Label string
	// Group is an index into Palette.Groups, or -1 for no group.
	Group int
	// Keys are the key chips at the right edge, such as {"prefix", "t"}.
	Keys []string
	// Detail is faint text at the right edge, when there are no keys.
	Detail string
	// Toggle draws a switch at the right edge, on when On is set.
	Toggle, On bool
}

// Palette is a command palette: a search field over a ranked, grouped list,
// with key chips per row and a footer of hints. Typing filters by words and
// marks the matched letters. Up and down move, enter runs the row, tab asks
// for the row's actions, esc dismisses. While the query is empty, Recent
// shows first.
type Palette struct {
	Overlay
	// ID is the hit id of the palette. Its rows take ids under it.
	ID hit.ID
	// Items are the commands.
	Items []PaletteItem
	// Groups name the groups items point at.
	Groups []string
	// Recent lists items used lately, newest first.
	Recent []int
	// RecentName is the name of the recent group. Empty means "Recent".
	RecentName string
	// Placeholder shows in the empty field.
	Placeholder string
	// Loading shows a spinner in place of the list. LoadingSince is when
	// loading started, for the spinner's frame.
	Loading      bool
	LoadingSince time.Time
	// Width is the outer width. Zero means 70.
	Width int
	// Rows is the most rows the list shows. Zero means 12.
	Rows int
	// Hints are the footer hints. Nil means move, run, actions and close.
	Hints []Hint
	// Match ranks item i against the query, for a host that matches by its
	// own words. It returns the score, pos with the byte offsets of the
	// label's matched characters appended, and whether the item matches.
	// Nil ranks by the words of the label.
	Match func(query string, i int, pos []int) (score int, out []int, ok bool)

	query string
	col   behavior.Collection
	list  behavior.List
	rows  []paletteRow
	seen  []bool
	dirty bool
	rect  cell.Rect
	cnt   [32]byte
	fd    fader
	match func(i int, pos []int) (int, []int, bool)
}

type paletteRow struct {
	item  int
	group int
	match int
}

var paletteHints = []Hint{{Key: "↑↓", Label: "move", Priority: 1}, {Key: "↵", Label: "run", Priority: 3}, {Key: "tab", Label: "actions", Priority: 0}, {Key: "esc", Label: "close", Priority: 2}}

// Query is the text in the search field.
func (p *Palette) Query() string { return p.query }

// SetQuery replaces the text in the search field.
func (p *Palette) SetQuery(q string) {
	p.query = q
	p.dirty = true
}

// Refresh ranks the items again, after Items or Recent change.
func (p *Palette) Refresh() { p.dirty = true }

// Current is the item under the cursor, or -1.
func (p *Palette) Current() int {
	p.sync()
	if p.list.Cursor < 0 || p.list.Cursor >= len(p.rows) {
		return -1
	}
	return p.rows[p.list.Cursor].item
}

// Count is the number of items shown and the number of items in all.
func (p *Palette) Count() (shown, total int) {
	p.sync()
	for _, r := range p.rows {
		if r.item >= 0 {
			shown++
		}
	}
	return shown, len(p.Items)
}

func (p *Palette) label(i int) string { return p.Items[i].Label }

func (p *Palette) isRecent(i int) bool {
	for _, r := range p.Recent {
		if r == i {
			return true
		}
	}
	return false
}

func (p *Palette) group(it int) int {
	g := p.Items[it].Group
	if g < -1 || g >= len(p.Groups) {
		return -1
	}
	return g
}

func (p *Palette) sync() {
	if !p.dirty && (p.rows != nil || len(p.Items) == 0) {
		return
	}
	p.dirty = false
	if p.Match != nil {
		if p.match == nil {
			p.match = func(i int, pos []int) (int, []int, bool) { return p.Match(p.query, i, pos) }
		}
		p.col.FilterFunc(p.query, len(p.Items), p.match)
	} else {
		p.col.Filter(p.query, len(p.Items), p.label)
	}
	p.rows = p.rows[:0]
	empty := p.query == ""
	if empty {
		head := false
		for _, it := range p.Recent {
			if it < 0 || it >= len(p.Items) {
				continue
			}
			if !head {
				p.rows = append(p.rows, paletteRow{item: -1, group: -2, match: -1})
				head = true
			}
			p.rows = append(p.rows, paletteRow{item: it, group: -2, match: -1})
		}
	}
	n := len(p.Groups) + 1
	if cap(p.seen) < n {
		p.seen = make([]bool, n)
	}
	p.seen = p.seen[:n]
	clear(p.seen)
	ms := p.col.Matches()
	for _, m := range ms {
		g := p.group(m.Index)
		if p.seen[g+1] {
			continue
		}
		p.seen[g+1] = true
		head := false
		for k, m2 := range ms {
			it := m2.Index
			if p.group(it) != g || (empty && p.isRecent(it)) {
				continue
			}
			if !head && g >= 0 {
				if len(p.rows) > 0 {
					p.rows = append(p.rows, paletteRow{item: -1, group: -3, match: -1})
				}
				p.rows = append(p.rows, paletteRow{item: -1, group: g, match: -1})
			}
			head = true
			p.rows = append(p.rows, paletteRow{item: it, group: g, match: k})
		}
	}
	p.list.Skip = p.header
	if p.list.Rect.H == 0 {
		p.list.Rect.H = p.rowsShown()
	}
	p.list.Cursor = 0
	p.list.Offset = 0
	p.list.Clamp(len(p.rows))
	if len(p.rows) > 0 && p.header(p.list.Cursor) {
		p.list.Move(1, len(p.rows))
	}
}

func (p *Palette) rowsShown() int {
	if p.Rows == 0 {
		return 12
	}
	return p.Rows
}

func (p *Palette) header(i int) bool { return i >= 0 && i < len(p.rows) && p.rows[i].item < 0 }

func (p *Palette) edit(ev ui.Event) bool {
	switch {
	case ev.Kind == ui.PasteEvent || ev.Printable():
		for _, r := range ev.Text {
			if r < ' ' {
				continue
			}
			p.query = string(utf8.AppendRune([]byte(p.query), r))
		}
	case ev.Is("backspace", "ctrl+h"):
		if p.query == "" {
			return true
		}
		_, n := utf8.DecodeLastRuneInString(p.query)
		p.query = p.query[:len(p.query)-n]
	case ev.Is("ctrl+u"):
		p.query = ""
	case ev.Is("ctrl+w", "alt+backspace"):
		q := p.query
		for len(q) > 0 && q[len(q)-1] == ' ' {
			q = q[:len(q)-1]
		}
		for len(q) > 0 && q[len(q)-1] != ' ' {
			q = q[:len(q)-1]
		}
		p.query = q
	default:
		return false
	}
	p.dirty = true
	return true
}

// Update handles one event. Activate carries the item index; Select asks
// for the actions of the item (tab); Change reports a new query; Dismiss
// asks the caller to close.
func (p *Palette) Update(ev ui.Event) ui.Action {
	if !p.IsOpen() {
		return ui.Action{}
	}
	p.sync()
	n := len(p.rows)
	switch ev.Kind {
	case ui.KeyEvent, ui.PasteEvent:
		switch {
		case ev.Is("esc"):
			return ui.Action{Kind: ui.Dismiss}
		case ev.Is("tab"):
			if it := p.Current(); it >= 0 {
				return ui.Action{Kind: ui.Select, Index: it, Text: p.Items[it].Label}
			}
			return ui.Action{Kind: ui.Handled}
		case ev.Is("enter"):
			if it := p.Current(); it >= 0 {
				return ui.Action{Kind: ui.Activate, Index: it, Text: p.Items[it].Label}
			}
			return ui.Action{Kind: ui.Handled}
		}
		if p.edit(ev) {
			p.sync()
			return ui.Action{Kind: ui.Change, Text: p.query}
		}
		if ev.Kind == ui.KeyEvent {
			p.list.Update(ev, n)
		}
		return ui.Action{Kind: ui.Handled}
	case ui.MouseEvent:
		m := ev.Mouse
		if m.Action == ui.Press && !inside(p.rect, m.X, m.Y) {
			return ui.Action{Kind: ui.Dismiss}
		}
		a := p.list.Update(ev, n)
		if (a.Kind == ui.Select || a.Kind == ui.Activate) && !p.header(a.Index) {
			it := p.rows[a.Index].item
			return ui.Action{Kind: ui.Activate, Index: it, Text: p.Items[it].Label}
		}
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{}
}

// Draw draws the scrim over screen and the palette near its top.
func (p *Palette) Draw(f *ui.Frame, screen cell.Rect) {
	if !p.Visible(f.Now) {
		return
	}
	p.sync()
	mo := p.frame(f)
	w := p.Width
	if w == 0 {
		w = 70
	}
	w = min(w, screen.W-4)
	h := min(p.rowsShown()+7, screen.H-4)
	r := cell.Rect{X: screen.X + (screen.W-w)/2, Y: screen.Y + max(min(6, (screen.H-h)/3), 1), W: w, H: h}
	r.Y += rise(mo)
	p.rect = r
	faded := p.fd.begin(f, screen, mo.Alpha)
	f.Scrim(screen)
	f.Region(hit.Region{Rect: screen, ID: p.ID, Kind: hit.Area})
	if f.Hits != nil {
		f.Hits.Trap(p.ID)
	}
	prev := surface(f, r)
	p.field(f, cell.Rect{X: r.X + 2, Y: r.Y + 2, W: r.W - 4, H: 1})
	lr := cell.Rect{X: r.X + 1, Y: r.Y + 5, W: r.W - 2, H: r.H - 7}
	p.list.Rect = lr
	p.list.Offset = min(p.list.Offset, max(len(p.rows)-lr.H, 0))
	p.list.Clamp(len(p.rows))
	switch {
	case p.Loading:
		y := lr.Y + lr.H/2 - 1
		Spinner(f, lr.X+lr.W/2-5, y, p.LoadingSince, ui.Accent)
		f.Text(lr.X+lr.W/2-3, y, "Loading", f.Style(paletteEmpty, 0), 20)
	case len(p.rows) == 0:
		msg := "No commands match."
		if p.query == "" {
			msg = "No commands."
		}
		f.Text(lr.X+(lr.W-ui.Width(msg))/2, lr.Y+lr.H/2-1, msg, f.Style(paletteEmpty, 0), lr.W)
	default:
		first, count := p.list.Visible(len(p.rows))
		for k := range count {
			p.drawRow(f, first+k, cell.Rect{X: lr.X, Y: lr.Y + k, W: lr.W, H: 1})
		}
	}
	foot := cell.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}
	if f.Flat() {
		foot.X, foot.W = foot.X+1, foot.W-2
	}
	inner := f.On(down(token.Overlay), 0)
	f.FillSlot(foot, paletteFooter, 0)
	if !f.Flat() {
		floatLips(f, cell.Rect{X: r.X, Y: foot.Y + 1, W: r.W}, f.Buf.Tab.StyleOf(f.Style(paletteFooter, 0)).Bg)
	}
	hints := p.Hints
	if hints == nil {
		hints = paletteHints
	}
	Hints(f, cell.Rect{X: r.X + 3, Y: foot.Y, W: r.W - 6, H: 1}, hints, 3)
	f.Restore(inner)
	f.Restore(prev)
	if faded {
		p.fd.end(f, mo.Alpha)
	}
}

func (p *Palette) field(f *ui.Frame, r cell.Rect) {
	st := f.Style(paletteField, 0)
	f.Fill(r, st)
	f.Lips(r, down(f.G))
	f.Set(r.X+1, r.Y, '\uf002', f.Style(paletteIcon, 0))
	x := r.X + 3
	shown, total := p.Count()
	count := appendCount(p.cnt[:0], shown, total)
	cw := len(count)
	f.Text(r.X+r.W-2-cw, r.Y, unsafeString(count), f.Style(paletteCount, 0), cw)
	room := r.W - 3 - cw - 4
	if p.query == "" {
		f.Set(x, r.Y, f.Glyph.Caret, f.Style(paletteCaret, 0))
		f.TextCut(x+1, r.Y, p.Placeholder, f.Style(paletteHolder, 0), room-1)
		f.Cursor(x, r.Y)
		return
	}
	q := p.query
	for over := ui.Width(q) - room + 1; over > 0 && len(q) > 0; over-- {
		_, n := utf8.DecodeRuneInString(q)
		q = q[n:]
	}
	n := f.Text(x, r.Y, q, st, room)
	f.Set(x+n, r.Y, f.Glyph.Caret, f.Style(paletteCaret, 0))
	f.Cursor(x+n, r.Y)
}

func (p *Palette) drawRow(f *ui.Frame, i int, r cell.Rect) {
	pr := p.rows[i]
	if pr.group == -3 {
		return
	}
	if pr.item < 0 {
		name := p.RecentName
		if name == "" {
			name = "Recent"
		}
		if pr.group >= 0 {
			name = p.Groups[pr.group]
		}
		f.TextCut(r.X+2, r.Y, name, f.Style(paletteGroup, 0), r.W-4)
		return
	}
	it := p.Items[pr.item]
	id := p.ID.Sub(i)
	var st token.State
	switch {
	case i == p.list.Cursor:
		st = token.Selected | token.Focused
	case f.Hovered(id) && !f.Flat():
		st = token.Hover
	}
	itemRow(f, r.X, r.Y, r.W, st)
	f.Region(hit.Region{Rect: r, ID: id, Kind: hit.Row, Cursor: hit.CursorPointer, Index: i})
	if it.Icon != 0 {
		f.Set(r.X+2, r.Y, it.Icon, f.Style(paletteRowIcon, st))
	}
	end := r.X + r.W - 2
	if it.Toggle {
		g, sl := f.Glyph.Off, paletteDetail
		if it.On {
			g, sl = f.Glyph.On, paletteOn
		}
		f.Set(end-1, r.Y, g, f.Style(sl, st))
		end -= 3
	}
	inner := f.On(f.G, st)
	for k := len(it.Keys) - 1; k >= 0; k-- {
		end -= KbdWidth(it.Keys[k])
		Kbd(f, end, r.Y, it.Keys[k])
		end--
	}
	f.Restore(inner)
	if len(it.Keys) == 0 && it.Detail != "" {
		end -= f.TextR(end, r.Y, it.Detail, f.Style(paletteDetail, st)) + 1
	}
	label := paletteLabel
	if st&token.Focused != 0 {
		label = paletteFocus
	}
	x := r.X + 4
	n := f.TextCut(x, r.Y, it.Label, f.Style(label, st), max(end-x-1, 0))
	if pr.match < 0 {
		return
	}
	cut := n < ui.Width(it.Label)
	mst := f.Style(paletteMatch, st)
	for _, b := range p.col.Positions(p.col.At(pr.match)) {
		col := ui.Width(it.Label[:b])
		if col >= n || (cut && col >= n-1) {
			break
		}
		rr, _ := utf8.DecodeRuneInString(it.Label[b:])
		f.Set(x+col, r.Y, rr, mst)
	}
}

func appendCount(b []byte, shown, total int) []byte {
	b = appendInt(b, shown)
	b = append(b, " of "...)
	return appendInt(b, total)
}

func appendInt(b []byte, n int) []byte {
	if n >= 10 {
		b = appendInt(b, n/10)
	}
	return append(b, byte('0'+n%10))
}
