package kit

import (
	"cmp"
	"time"
	"unicode/utf8"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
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
	paletteTab     = ui.DefineSlot("palette.title.tab", ui.Spec{Bg: ui.Step, Fg: ui.Muted})
	paletteTitle   = ui.DefineSlot("palette.title", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	paletteTint    = ui.DefineSlot("palette.row.tint", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Attrs: cell.Bold})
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
	// Detail is faint text at the right edge, right of any keys.
	Detail string
	// Toggle draws a switch at the right edge, on when On is set.
	Toggle, On bool
	// Tint draws part of the label in a tone, such as a status glyph.
	Tint PaletteTint
}

// PaletteTint is a run of a label drawn in a tone. At and Len are byte
// offsets into the label. A zero Len draws nothing.
type PaletteTint struct {
	At, Len int
	Tone    ui.Tone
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
	// Title is bold text above the search field. Empty draws no title row.
	Title string
	// Empty is the message when no item matches. Empty means "No commands
	// match.".
	Empty string
	// Counter writes the count at the right of the field into b. Nil writes
	// "3 of 40". A counter that writes nothing hides the count.
	Counter func(b []byte, shown, total int) []byte
	// Sigil marks the row under the cursor in the icon column, for a host
	// whose rows carry no icons. Zero draws no mark.
	Sigil rune
	// At is where the palette draws, for a host that places it. Zero centres
	// it near the top of the screen over a scrim.
	At cell.Rect
	// Cursor says how the search field shows its caret, as on Input.
	Cursor ui.CursorMode
	// CursorStyle is the shape and the blink of the caret.
	CursorStyle ui.CursorStyle

	ed     behavior.TextEdit
	blink  blink
	query  string
	col    behavior.Collection
	list   behavior.List
	rows   []PaletteRow
	seen   []bool
	dirty  bool
	rect   cell.Rect
	cnt    [32]byte
	fd     fader
	match  func(i int, pos []int) (int, []int, bool)
	caret  int
	ranked string
}

// PaletteRow is a command or a heading in display order. Item is the
// index in Palette.Items, or -1 for a heading. Match holds byte offsets
// in the displayed label.
type PaletteRow struct {
	Item   int
	Header string
	Match  []int
}

var paletteHints = []Hint{{Key: "↑↓", Label: "move", Priority: 1}, {Key: "↵", Label: "run", Priority: 3}, {Key: "tab", Label: "actions", Priority: 0}, {Key: "esc", Label: "close", Priority: 2}}

// Query is the text in the search field.
func (p *Palette) Query() string { return p.query }

// SetQuery replaces the text in the search field.
func (p *Palette) SetQuery(q string) {
	if q != p.ed.Value() {
		p.ed.SetValue(q)
	}
	p.query = p.ed.Value()
	p.dirty = true
}

// SetCaret draws the caret before byte at of the query, for a host that
// edits the query itself. An at past the end draws it at the end.
func (p *Palette) SetCaret(at int) { p.caret = at + 1 }

// Refresh ranks the items again, after Items or Recent change.
func (p *Palette) Refresh() { p.dirty = true }

// Current is the item under the cursor, or -1.
func (p *Palette) Current() int {
	p.sync()
	if p.list.Cursor < 0 || p.list.Cursor >= len(p.rows) {
		return -1
	}
	return p.rows[p.list.Cursor].Item
}

// Count is the number of items shown and the number of items in all.
func (p *Palette) Count() (shown, total int) {
	p.sync()
	for i := range p.rows {
		if p.rows[i].Item >= 0 {
			shown++
		}
	}
	return shown, len(p.Items)
}

// Select moves the cursor to the row of item it, when it is shown.
func (p *Palette) Select(it int) {
	p.sync()
	for i := range p.rows {
		if p.rows[i].Item == it {
			p.list.Cursor = i
			p.list.Clamp(len(p.rows))
			return
		}
	}
}

// ItemAt is the item of the row drawn at screen row y, or -1.
func (p *Palette) ItemAt(y int) int {
	lr := p.list.Rect
	if y < lr.Y || y >= lr.Y+lr.H {
		return -1
	}
	first, count := p.list.Visible(len(p.rows))
	if k := y - lr.Y; k < count {
		return p.rows[first+k].Item
	}
	return -1
}

func (p *Palette) inset(f *ui.Frame) cell.Rect {
	r := p.At
	r.Y, r.H = r.Y+1, r.H-2
	if f.Flat() {
		r.X, r.W = r.X+1, r.W-2
	}
	return r
}

// PaletteHeight is the height of a host's rect for a palette that shows
// rows list rows, with a title when titled.
func PaletteHeight(rows int, titled bool) int {
	h := rows + 9
	if titled {
		h++
	}
	return h
}

func (p *Palette) top() int {
	if p.Title == "" {
		return 0
	}
	return 1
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
		for _, it := range p.Recent {
			if it < 0 || it >= len(p.Items) {
				continue
			}
			if len(p.rows) == 0 {
				p.rows = append(p.rows, PaletteRow{Item: -1, Header: cmp.Or(p.RecentName, "Recent")})
			}
			p.rows = append(p.rows, PaletteRow{Item: it})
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
		for _, m2 := range ms {
			it := m2.Index
			if p.group(it) != g || (empty && p.isRecent(it)) {
				continue
			}
			if !head && g >= 0 {
				if len(p.rows) > 0 {
					p.rows = append(p.rows, PaletteRow{Item: -1})
				}
				p.rows = append(p.rows, PaletteRow{Item: -1, Header: p.Groups[g]})
			}
			head = true
			p.rows = append(p.rows, PaletteRow{Item: it, Match: p.col.Positions(m2)})
		}
	}
	p.clampRows()
}

// SetRows displays already ranked rows until the next query or refresh.
// It inserts a blank row before each heading after the first row.
func (p *Palette) SetRows(rows []PaletteRow) {
	p.dirty = false
	clear(p.rows)
	p.rows = p.rows[:0]
	if p.rows == nil {
		p.rows = make([]PaletteRow, 0, len(rows))
	}
	for _, row := range rows {
		if row.Item >= len(p.Items) {
			continue
		}
		if len(p.rows) > 0 && row.Item < 0 {
			p.rows = append(p.rows, PaletteRow{Item: -1})
		}
		p.rows = append(p.rows, row)
	}
	p.clampRows()
}

func (p *Palette) clampRows() {
	p.list.Skip = p.header
	if p.list.Rect.H == 0 {
		p.list.Rect.H = p.rowsShown()
	}
	if p.query != p.ranked || p.rows == nil {
		p.list.Cursor = 0
		p.list.Offset = 0
	}
	p.ranked = p.query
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

func (p *Palette) header(i int) bool { return i >= 0 && i < len(p.rows) && p.rows[i].Item < 0 }

var listKeys = []string{"up", "down", "ctrl+p", "ctrl+n", "pgup", "pgdown", "ctrl+b", "ctrl+f"}

func (p *Palette) edit(ev ui.Event) (ui.Action, bool) {
	p.ed.SingleLine = true
	var r behavior.Result
	switch {
	case ev.Kind == ui.PasteEvent:
		r = behavior.Result{Handled: true, Changed: p.ed.Paste(ev.Text)}
	case ev.Is(listKeys...), p.ed.Empty() && ev.Is("home", "end"):
		return ui.Action{}, false
	default:
		r = p.ed.Key(ev.Key, ev.Text)
	}
	switch r.Intent {
	case behavior.IntentCopy:
		return ui.Action{Kind: ui.Copy, Text: p.ed.Clip()}, true
	case behavior.IntentPaste:
		return ui.Action{Kind: ui.Paste}, true
	}
	if !r.Handled {
		return ui.Action{}, false
	}
	p.caret = 0
	if !r.Changed && r.Intent != behavior.IntentCut {
		return ui.Action{Kind: ui.Handled}, true
	}
	p.query = p.ed.Value()
	p.dirty = true
	p.sync()
	if r.Intent == behavior.IntentCut {
		return ui.Action{Kind: ui.Cut, Text: p.ed.Clip()}, true
	}
	return ui.Action{Kind: ui.Change, Text: p.query}, true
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
		if a, ok := p.edit(ev); ok {
			return a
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
			it := p.rows[a.Index].Item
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
	top := p.top()
	lift := 0
	if f.Look.Framed() && !f.Flat() {
		lift = 1
	}
	h := min(p.rowsShown()+7+top-2*lift, screen.H-4)
	r := cell.Rect{X: screen.X + (screen.W-w)/2, Y: screen.Y + max(min(6, (screen.H-h)/3), 1), W: w, H: h}
	if p.At.W > 0 {
		r = p.inset(f)
	}
	r.Y += rise(mo)
	p.rect = r
	faded := p.fd.begin(f, screen, mo.Alpha)
	if p.At.W == 0 {
		f.Scrim(screen)
	}
	f.Region(hit.Region{Rect: screen, ID: p.ID, Kind: hit.Area})
	if f.Hits != nil {
		f.Hits.Trap(p.ID)
	}
	var prev ui.Ctx
	if p.At.W > 0 {
		prev = panel(f, r)
	} else {
		prev = surface(f, r)
	}
	if top > 0 {
		st, room := f.Style(paletteTitle, 0), r.W-6
		if f.Look.Title == token.TitleTab {
			st = f.Style(paletteTab, 0)
			room = min(ui.Width(p.Title), max(room-2, 0))
			f.Fill(cell.Rect{X: r.X + 2, Y: r.Y + 1, W: room + 2, H: 1}, st)
		}
		f.TextCut(r.X+3, r.Y+1, p.Title, st, room)
	}
	p.field(f, cell.Rect{X: r.X + 2, Y: r.Y + 2 + top - lift, W: r.W - 4, H: 1})
	lr := cell.Rect{X: r.X + 1, Y: r.Y + 5 + top - 2*lift, W: r.W - 2, H: r.H - 7 - top + 2*lift}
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
		switch {
		case p.Empty != "":
			msg = p.Empty
		case p.query == "":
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
		lipBelow(f, cell.Rect{X: r.X, Y: foot.Y, W: r.W, H: 1}, f.Buf.Tab.StyleOf(f.Style(paletteFooter, 0)).Bg)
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
	if !f.Look.Framed() {
		f.Lips(r, f.Well(f.G))
	}
	f.Set(r.X+1, r.Y, f.Glyph.Search, f.Style(paletteIcon, 0))
	x := r.X + 3
	shown, total := p.Count()
	var count []byte
	if p.Counter != nil {
		count = p.Counter(p.cnt[:0], shown, total)
	} else {
		count = appendCount(p.cnt[:0], shown, total)
	}
	cw := len(count)
	f.Text(r.X+r.W-2-cw, r.Y, unsafeString(count), f.Style(paletteCount, 0), cw)
	room := r.W - 3 - cw - 4
	c := caretFor(f, true, p.Cursor, p.CursorStyle, &p.blink, p.ed.Ver())
	if p.query == "" {
		if c.drawn {
			prev := f.On(f.Well(f.G), 0)
			c.past(f, x, r.Y)
			f.Restore(prev)
		}
		f.TextCut(x+1, r.Y, p.Placeholder, f.Style(paletteHolder, 0), room-1)
		if c.terminal {
			f.CursorStyled(x, r.Y, c.style)
		}
		return
	}
	if at := p.caret - 1; at >= 0 && at < len(p.query) {
		n := f.Text(x, r.Y, p.query[:at], st, room-1)
		if c.drawn {
			f.Set(x+n, r.Y, f.Glyph.Caret, f.Style(paletteCaret, 0))
		}
		if c.terminal {
			f.CursorStyled(x+n, r.Y, c.style)
		}
		f.Text(x+n+1, r.Y, p.query[at:], st, room-n-1)
		return
	}
	p.drawQuery(f, x, r.Y, room, st, c)
}

func (p *Palette) drawQuery(f *ui.Frame, x, y, room int, st uint16, c caret) {
	q := p.query
	if q != p.ed.Value() {
		p.ed.SetValue(q)
	}
	at := p.ed.Caret()
	skip := 0
	for ui.Width(q[skip:at])+1 > room && skip < at {
		_, n := utf8.DecodeRuneInString(q[skip:])
		skip += n
	}
	lo, hi, sel := p.ed.Selection()
	lo, hi = max(lo, skip), max(hi, skip)
	selSt := f.Style(slotInputSel, token.Selected|token.Focused)
	w := room
	n := f.Text(x, y, q[skip:lo], st, w)
	if sel {
		n += f.Text(x+n, y, q[lo:hi], selSt, w-n)
		f.Text(x+n, y, q[hi:], st, w-n)
	} else {
		f.Text(x+n, y, q[lo:], st, w-n)
	}
	cx := x + ui.Width(q[skip:at])
	switch {
	case c.terminal:
		f.CursorStyled(cx, y, c.style)
	case c.drawn && !sel && at < len(q):
		_, size := utf8.DecodeRuneInString(q[at:])
		f.Text(cx, y, q[at:at+size], c.on(f), 2)
	case c.drawn && !sel:
		f.Set(cx, y, f.Glyph.Caret, f.Style(paletteCaret, 0))
	}
}

func (p *Palette) drawRow(f *ui.Frame, i int, r cell.Rect) {
	pr := &p.rows[i]
	if pr.Item < 0 {
		if pr.Header != "" {
			f.TextCut(r.X+2, r.Y, pr.Header, f.Style(paletteGroup, 0), r.W-4)
		}
		return
	}
	it := p.Items[pr.Item]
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
	switch {
	case p.Sigil != 0 && i == p.list.Cursor:
		f.Set(r.X+2, r.Y, p.Sigil, f.Style(paletteOn, st))
	case it.Icon != 0:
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
	if it.Detail != "" {
		end -= f.TextR(end, r.Y, it.Detail, f.Style(paletteDetail, st)) + 1
		if len(it.Keys) > 0 {
			end--
		}
	}
	inner := f.On(f.G, st)
	for k := len(it.Keys) - 1; k >= 0; k-- {
		key := it.Keys[k]
		if HintLookOf(f) == TextKeys {
			end -= ui.Width(key)
			f.Text(end, r.Y, key, f.Style(slotHintKey, 0), 32)
		} else {
			end -= KbdWidth(key)
			Kbd(f, end, r.Y, key)
		}
		end--
	}
	f.Restore(inner)
	label := paletteLabel
	if st&token.Focused != 0 {
		label = paletteFocus
	}
	x := r.X + 4
	n := f.TextCut(x, r.Y, it.Label, f.Style(label, st), max(end-x-1, 0))
	cut := n < ui.Width(it.Label)
	if t := it.Tint; t.Len > 0 && t.At >= 0 && t.At+t.Len <= len(it.Label) {
		col := ui.Width(it.Label[:t.At])
		if w := ui.Width(it.Label[t.At : t.At+t.Len]); col+w <= n && !(cut && col+w >= n) {
			f.Text(x+col, r.Y, it.Label[t.At:t.At+t.Len], f.Style(paletteTint.Tone(t.Tone), st), w)
		}
	}
	if len(pr.Match) == 0 {
		return
	}
	mst := f.Style(paletteMatch, st)
	for _, b := range pr.Match {
		if b < 0 || b >= len(it.Label) {
			continue
		}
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

// Open shows the palette from now.
func (x *Palette) Open(now time.Time) { x.open(now, motion.DialogSpan) }
