package editor

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

const (
	pickFile = "pick"
	tryAgain = "again"
)

type marks struct {
	p    *paint
	sc   *scene
	root *tml.Node
	at   cell.Rect
	view cell.Rect
	now  time.Time
	skip string
	why  func(key string) string
	pick bool
	hit  func(r cell.Rect, what, key, in string)
}

func when(st record, key string, now time.Time) string {
	sec, err := strconv.ParseInt(shown(st.vals[key+"_at"]), 10, 64)
	if err != nil {
		return shown(st.vals[key+"_time"])
	}
	return clockAt(time.Unix(sec, 0).In(now.Location()), now)
}

func clockAt(t, now time.Time) string {
	midnight := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC) }
	switch days := int(midnight(now).Sub(midnight(t)).Hours() / 24); {
	case days == 0:
		return t.Format("15:04")
	case days > 0 && days < 7:
		return t.Format("Mon 15:04")
	}
	return t.Format("2 Jan 15:04")
}

func (m *marks) words(n *tml.Node) (list []string, broken string) {
	root := m.root
	key, feed := feedOfPart(root, n)
	if feed != nil {
		name, at := feedName(feed), when(stateOf(root), key, m.now)
		if m.why(key) == "" {
			list := []string{"From " + name, name}
			if at != "" {
				list = append([]string{"From " + name + ", " + at}, list...)
			}
			return list, ""
		}
		if at == "" {
			return []string{"Old numbers", "Old"}, key
		}
		list = []string{"From " + at, at}
		if rowsAttr(n) != "" {
			list = append([]string{"Numbers from " + at}, list...)
		}
		return list, key
	}
	if key, _, _, ok := counterIn(n.AttrString("value")); ok && !isSample(n) && counts(root, key) {
		return []string{"From a button", "Button"}, ""
	}
	l, _, _, ok := linkIn(n.AttrString("value"))
	if !ok {
		return nil, ""
	}
	parts, _ := usesKey(root, l.key)
	for _, ptr := range parts {
		if n := root.At(ptr); n.Type != "data" {
			name, _ := partName(root, ptr)
			return []string{"From " + name, "From the " + strings.ToLower(word(n.Type)), "Linked"}, ""
		}
	}
	return []string{"Linked"}, ""
}

func (m *marks) screen(r loom.Rect) cell.Rect {
	return cell.Rect{X: r.Min.X + m.at.X, Y: r.Min.Y + m.at.Y, W: r.Dx(), H: r.Dy()}
}

func (m *marks) draw() {
	h := m.p.h
	said := map[string]bool{}
	ask := map[string]string{}
	below := m.below()
	for _, u := range m.sc.units {
		n := m.root.At(u.in)
		if key, feed := feedOfPart(m.root, n); feed != nil && u.framed && (ask[key] == "" || rowsAttr(n) != "" && rowsAttr(m.root.At(ask[key])) == "") {
			ask[key] = u.in
		}
	}
	for _, u := range m.sc.units {
		if !u.framed || u.r.Dx() < 14 || u.ptr == m.skip {
			continue
		}
		var from []string
		key, ink := "", h.dim
		if u.made == 0 {
			if from, key = m.words(m.root.At(u.in)); from == nil {
				continue
			}
		}
		r := m.screen(u.r)
		if key != "" {
			ink = h.readable(h.yellow, h.bg)
			if rowsAttr(m.root.At(u.in)) != "" {
				m.dim(cell.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2})
			}
			if !said[key] && ask[key] == u.in {
				said[key] = true
				m.line(r, key, u.in)
			}
		}
		if r.Y < m.view.Y || r.Y >= m.view.Y+m.view.H {
			continue
		}
		y := r.Y
		if below {
			y += r.H - 1
		}
		if s := m.fitting(u, from, y); s != "" {
			m.p.text(r.X+r.W-4-ui.Width(s), y, " "+s+" ", ink, false)
		}
	}
}

func (m *marks) fitting(u unit, from []string, y int) string {
	r := m.screen(u.r)
	end := r.X + r.W - 2
	x := end
	for x > r.X+2 && strings.ContainsRune("─-", rune(m.p.f.Buf.At(x-1, y).Rune)) {
		x--
	}
	if s := sampleWords(u.made, u.all, end-x-3); s != "" {
		return s
	}
	for _, w := range from {
		if ui.Width(w) <= end-x-3 {
			return w
		}
	}
	return ""
}

func (m *marks) below() bool {
	below := false
	for _, u := range m.sc.units {
		if !u.framed || u.r.Dx() < 14 || u.ptr == m.skip {
			continue
		}
		var from []string
		if u.made == 0 {
			if from, _ = m.words(m.root.At(u.in)); from == nil {
				continue
			}
		}
		r := m.screen(u.r)
		if r.Y < m.view.Y || r.Y >= m.view.Y+m.view.H {
			continue
		}
		if m.fitting(u, from, r.Y) == "" {
			if m.fitting(u, from, r.Y+r.H-1) == "" {
				return false
			}
			below = true
		}
	}
	return below
}

func (m *marks) blank(r cell.Rect) bool {
	b := m.p.f.Buf
	for x := r.X; x < r.X+r.W; x++ {
		if c := b.At(x, r.Y); c.Rune != 0 && c.Rune != ' ' {
			return false
		}
	}
	return true
}

func (m *marks) line(r cell.Rect, key, in string) {
	p, h := m.p, m.p.h
	row := cell.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: 1}
	ground := token.Mix(h.bg, h.yellow, 0.22)
	last := cell.Rect{X: row.X, Y: r.Y + r.H - 2, W: row.W, H: 1}
	edge := r.Y + r.H - 1
	if !strings.ContainsRune("─-", rune(p.f.Buf.At(r.X+1, edge).Rune)) {
		edge = -1
	}
	if !m.blank(row) && m.blank(last) {
		row = last
	} else if !m.blank(row) && edge > 0 {
		row, ground = cell.Rect{X: r.X + 1, Y: edge, W: r.W - 2, H: 1}, h.bg
	}
	if row.Y < m.view.Y || row.Y >= m.view.Y+m.view.H {
		return
	}
	_, feed := feedOf(m.root, key)
	type button struct{ long, short, what string }
	buttons := []button{{" Try again ", "Again", tryAgain}}
	if m.pick && fileOf(feed) != "" {
		buttons = []button{{" Pick file ", "Pick", pickFile}, buttons[0]}
	}
	why := reasons(m.why(key))
	room := row.W - 4
	short, wide := false, 0
	size := func() {
		wide = len(buttons) - 1
		for _, b := range buttons {
			if short {
				wide += len(b.short) + 2
			} else {
				wide += len(b.long) + 2
			}
		}
	}
	words := func() string {
		for _, w := range why {
			if ui.Width(w) <= room-wide-2 {
				return w
			}
		}
		return ""
	}
	size()
	say := words()
	if say == "" {
		short = true
		size()
		say = words()
	}
	for say == "" && len(buttons) > 1 {
		buttons = buttons[:1]
		size()
		say = words()
	}
	if ground != h.bg {
		p.over(row.X, row.Y, pad("", row.W), h.ink, ground, false)
	}
	if say == "" {
		say = cut(why[len(why)-1], max(room-wide-2, 1))
	}
	p.over(row.X+2, row.Y, say, h.readable(h.yellow, ground), ground, true)
	x := row.X + row.W - 2 - wide
	for _, b := range buttons {
		label, bg, fg := b.long, token.Mix(h.bg, h.dim, 0.5), h.ink
		if short {
			label = b.short
		}
		if b.what == pickFile || len(buttons) == 1 {
			bg, fg = h.yellow, h.on
		}
		n := p.pillOn(x, row.Y, label, bg, fg, ground)
		m.hit(cell.Rect{X: x, Y: row.Y, W: n, H: 1}, b.what, key, in)
		x += n + 1
	}
}

func reasons(why string) []string {
	why, _, _ = strings.Cut(why, ". ")
	why = strings.TrimSuffix(why, ".")
	list := []string{why}
	for _, s := range [][2]string{{" is still not there", "Still no "}, {" is not there", "No "}} {
		if name, ok := strings.CutSuffix(why, s[0]); ok {
			return append(list, s[1]+name)
		}
	}
	return list
}

func (m *marks) dim(r cell.Rect) {
	p, h, b := m.p, m.p.h, m.p.f.Buf
	r = r.Intersect(m.view)
	blend := func(c cell.Color, def token.RGB) cell.Color {
		if c.IsDefault() {
			if def == h.bg {
				return c
			}
			return p.fit(token.Mix(h.bg, def, 0.5))
		}
		if c>>24 != cell.RGB(0, 0, 0)>>24 {
			return c
		}
		return p.fit(token.Mix(h.bg, token.RGB{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c)}, 0.5))
	}
	type styled struct {
		id   uint16
		text bool
	}
	done := map[styled]uint16{}
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			c := b.At(x, y)
			k := styled{c.Style, c.Rune < 0x2500 || c.Rune > 0x259f}
			id, ok := done[k]
			if !ok {
				st := b.Tab.StyleOf(c.Style)
				if p.depth == token.TrueColor {
					st.Fg, st.Bg = blend(st.Fg, h.ink), blend(st.Bg, h.bg)
					if k.text {
						st.Fg = p.fit(h.dim)
					}
				} else {
					st.Attrs |= cell.Faint
				}
				id = b.Tab.Style(st)
				done[k] = id
			}
			c.Style = id
			b.Set(x, y, c)
		}
	}
}

func live(root *tml.Node, s *loom.Surface) *tml.Node {
	raw, err := json.Marshal(s.State())
	if err != nil {
		return root
	}
	st := stateOf(root)
	var now map[string]json.RawMessage
	if json.Unmarshal(raw, &now) != nil {
		return root
	}
	for k, v := range now {
		if _, ok := st.vals[k]; !ok {
			st.keys = append(st.keys, k)
		}
		st.vals[k] = v
	}
	out := *root
	out.Attrs = nil
	for _, a := range root.Attrs {
		if a.Name != "state" {
			out.Attrs = append(out.Attrs, a)
		}
	}
	text := encode([]record{st})
	out.Attrs = append(out.Attrs, tml.Attr{Name: "state", Value: tml.StringValue(text[1 : len(text)-1])})
	return &out
}

// Marks draws on a running app where its numbers come from, as the editor
// does. It shows which numbers are samples and which come from a file. When
// a file or a program fails, the part keeps its last numbers, shows how old
// they are, and offers to pick the file or to try again.
type Marks struct {
	// Pick says that the host can let the person pick a file.
	Pick bool

	p       paint
	root    *tml.Node
	version uint64
	live    *tml.Node
	hits    []mark
}

type mark struct {
	r         cell.Rect
	what, key string
}

// Draw draws the marks over the cells of s, which fill the frame. doc is the
// document of s.
func (m *Marks) Draw(f *ui.Frame, doc *tml.Node, s *loom.Surface, now time.Time) {
	m.p.begin(f, ownHues(f.Theme))
	if v := s.Version(); m.root != doc || m.version != v || m.live == nil {
		m.root, m.version, m.live = doc, v, live(doc, s)
	}
	m.hits = m.hits[:0]
	st := stateOf(m.live)
	d := marks{p: &m.p, sc: newScene(m.live, s, f.Buf.W, f.Buf.H), root: m.live, at: f.Rect(), view: f.Rect(), now: now, pick: m.Pick,
		why: func(key string) string { return shown(st.vals[key+"_error"]) },
		hit: func(r cell.Rect, what, key, _ string) { m.hits = append(m.hits, mark{r, what, key}) }}
	d.draw()
}

// At is the button at x, y: "pick" to pick another file for state.KEY,
// "again" to read its source again, or empty.
func (m *Marks) At(x, y int) (what, key string) {
	for _, h := range m.hits {
		if inRect(h.r, x, y) {
			return h.what, h.key
		}
	}
	return "", ""
}
