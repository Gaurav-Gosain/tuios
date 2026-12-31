package editor

import (
	"bytes"
	"strconv"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// Maker turns the document into a finished app. Make and Copy run on their
// own goroutine, and Options.Wake must be set with a Maker.
type Maker interface {
	// Make writes the finished app for this computer, starts it and checks
	// that it works.
	Make(o Order) (Made, error)
	// Copy writes a copy of the app for the computer of somebody else.
	Copy(o Order) (Copied, error)
	// First reports whether the next Make or Copy for system takes a minute,
	// because it is the first. system is empty for this computer.
	First(system string) bool
	// Open gives the whole terminal to the app that Make wrote, until the
	// person closes it.
	Open()
	// Show shows the file of the app in its folder, and returns a line that
	// says where it is.
	Show() string
	// CopyCommand copies the command that starts the app from a shell, and
	// returns a line that shows it.
	CopyCommand() string
}

// Order says which app to make.
type Order struct {
	Title  string
	Source []byte
	// System is the computer that a copy is for: "windows", "mac" or "linux".
	System string
	// Cols and Rows are the size of the view that shows the running app, and
	// Ground and Ink are its colors.
	Cols, Rows  int
	Ground, Ink token.RGB
}

// Made is a finished app that works.
type Made struct {
	App Running
}

// Copied is a copy of the app.
type Copied struct {
	// Name is the name of the file.
	Name string
	// Opened says that this computer opened the copy and that it works.
	Opened bool
}

// Running is the finished app while it runs in a view of the editor. Its
// functions are safe for concurrent use.
type Running interface {
	// Draw copies the screen of the app to the cells of at.
	Draw(b *cell.Buffer, at cell.Rect)
	Resize(cols, rows int)
	// Mouse gives the app an event. Its place is a cell of the app.
	Mouse(m ui.Mouse)
	// Ended says that the app closed.
	Ended() bool
	Close()
}

type makeApp struct {
	e    *Editor
	want []byte
	busy bool
	slow bool
	bad  string
	app  Running
	size [2]int

	system    int
	own       bool
	left      int
	leftOf    string
	noNumbers bool
	saving    bool
	slowCopy  bool
	copied    map[string]Copied

	at     int
	acts   []func()
	inside *contents
}

var systems = []struct{ name, id string }{{"Windows", "windows"}, {"Mac", "mac"}, {"Linux", "linux"}}

func (e *Editor) make() {
	if _, ok := e.side.(*makeApp); ok || e.doc == nil {
		return
	}
	e.try(false)
	e.typing = nil
	e.openSide(&makeApp{e: e, at: -1, copied: map[string]Copied{}})
}

func (m *makeApp) part() string  { return "" }
func (m *makeApp) title() string { return "Make my app" }
func (m *makeApp) reload() bool  { m.inside = nil; return true }
func (m *makeApp) undo() bool    { return false }
func (m *makeApp) press(*target) {}

func (m *makeApp) close() {
	if m.app != nil {
		go m.app.Close()
		m.app = nil
	}
}

func (m *makeApp) hints() []string {
	if m.inside != nil {
		if !m.inside.read {
			return []string{"Enter", "to show more", "Esc", "to go back"}
		}
		return []string{"Enter", "to save the copy", "Up and down", "to read it again", "Esc", "to go back"}
	}
	if m.app == nil {
		return []string{"Esc", "to go on building"}
	}
	keys := []string{"Arrows", "to look", "Enter", "to press it"}
	if len(m.made()) > 0 {
		keys = append(keys, "Change", "to put your own number in")
	}
	return append(keys, "Esc", "to go on building")
}

func (m *makeApp) order() Order {
	h := m.e.p.h
	return Order{Title: m.e.title(), Source: m.e.doc.Source(), Cols: m.size[0], Rows: m.size[1], Ground: h.bg, Ink: h.ink}
}

func (m *makeApp) build() {
	src := m.e.doc.Source()
	if m.busy || bytes.Equal(src, m.want) {
		return
	}
	m.close()
	m.want, m.busy, m.bad = src, true, ""
	e, o := m.e, m.order()
	m.slow = e.opt.Make.First("")
	go func() {
		made, err := e.opt.Make.Make(o)
		e.later(func() {
			m.busy = false
			if e.side != side(m) {
				if err == nil {
					go made.App.Close()
				}
				return
			}
			if err != nil {
				m.bad = sentence(err).Error()
				return
			}
			m.app = made.App
		})
	}()
}

func (m *makeApp) again() { m.close(); m.want = nil }

func (m *makeApp) copyKey() string {
	return systems[m.system].id + strconv.FormatBool(m.own) + string(m.e.doc.Source())
}

func (m *makeApp) save() {
	if m.saving || m.inside == nil {
		return
	}
	e, o, key := m.e, m.order(), m.copyKey()
	o.Source, o.System, m.saving = m.inside.src, systems[m.system].id, true
	m.inside, m.at = nil, -1
	m.slowCopy = e.opt.Make.First(o.System)
	go func() {
		c, err := e.opt.Make.Copy(o)
		e.later(func() {
			m.saving = false
			if err != nil {
				e.fail(sentence(err))
				return
			}
			m.copied[key] = c
		})
	}()
}

func (m *makeApp) made() []unit {
	var out []unit
	if m.e.sc != nil {
		for _, u := range m.e.sc.units {
			if u.made <= 0 {
				continue
			}
			dup := false
			for _, o := range out {
				if o.in == u.in {
					dup = true
					break
				}
			}
			if !dup {
				out = append(out, u)
			}
		}
	}
	return out
}

func (m *makeApp) change(u unit) {
	e := m.e
	e.closeSide()
	e.sel, e.focus = u.ptr, onCanvas
	if _, _, do := e.action(u); do != nil {
		do()
	}
}

func (m *makeApp) key(ev ui.Event) {
	n := max(len(m.acts), 1)
	if m.lookKey(ev) {
		return
	}
	switch {
	case ev.Is("esc"):
		m.e.closeSide()
	case ev.Is("ctrl+z"):
		m.e.undo()
	case ev.Is("ctrl+y", "ctrl+shift+z", "ctrl+r"):
		m.e.redo()
	case ev.Is("down", "tab", "right"):
		m.at = (m.at + 1) % n
	case ev.Is("up", "shift+tab", "left"):
		m.at = (max(m.at, 0) + n - 1) % n
	case ev.Is("enter", "space"):
		if m.at >= 0 && m.at < len(m.acts) {
			m.acts[m.at]()
		}
	}
}

func (m *makeApp) view() cell.Rect {
	r := m.e.geo.pane
	return cell.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
}

func (m *makeApp) mouse(ev ui.Mouse) {
	if n := m.inside; n != nil && ev.Action == ui.Wheel {
		n.top++
		if ev.Button == ui.WheelUp {
			n.top -= 2
		}
		return
	}
	r := m.view()
	if m.app == nil || !inRect(r, ev.X, ev.Y) {
		return
	}
	ev.X, ev.Y = ev.X-r.X, ev.Y-r.Y
	m.app.Mouse(ev)
}

func (m *makeApp) drawPane() {
	e, r := m.e, m.view()
	p, h := &e.p, e.p.h
	if e.stale || e.sc == nil {
		e.render(max(r.W, 80), max(r.H, 24))
	}
	size := [2]int{r.W, r.H}
	seen := r.W >= 30 && r.H >= 8
	if !seen {
		size = [2]int{80, 24}
	}
	if m.size != size {
		if m.size = size; m.app != nil {
			m.app.Resize(size[0], size[1])
		}
	}
	m.build()
	if e.geo.pane.W < 3 {
		return
	}
	running := m.app != nil && !m.app.Ended()
	edge, title := h.line, e.title()
	if running {
		edge, title = h.green, title+", running"
	}
	p.box(e.geo.pane, edge, title, edge, solidLine)
	if !running {
		p.text(e.geo.pane.X+2, e.geo.pane.Y, " "+cut(title, e.geo.pane.W-6)+" ", h.ink, true)
	}
	mid := r.Y + r.H/2 - 1
	switch {
	case running && seen:
		m.app.Draw(p.f.Buf, r)
	case m.app != nil:
		p.center(r.X, mid, r.W, "Your app closed.", h.ink, true)
		m.hitPill(r.X+(r.W-18)/2, mid+2, " Start it again ", h.green, h.on, m.again)
	case m.bad != "":
		p.center(r.X, mid, r.W, "Your app is safe. Nothing in it changed.", h.dim, false)
	default:
		p.center(r.X, mid, r.W, "Your app starts here", h.dim, false)
	}
}

func (m *makeApp) hit(r cell.Rect, do func()) {
	if len(m.acts) == m.at {
		m.e.p.mark(r, m.e.p.h.ink, m.e.p.h.bg)
	}
	m.e.hit(r, "make", -1, do)
	m.acts = append(m.acts, do)
}

func (m *makeApp) hitPill(x, y int, s string, bg, fg token.RGB, do func()) int {
	n := m.e.p.pill(x, y, s, bg, fg)
	m.hit(cell.Rect{X: x, Y: y, W: n, H: 1}, do)
	return n
}

type makeLine struct {
	space int
	draw  func(y int)
}

func (m *makeApp) draw() {
	if m.inside != nil {
		m.drawInside()
		return
	}
	r := m.e.geo.list
	room := r.H - 2
	lines := m.lines(99)
	high := func(level int) int {
		n := len(lines)
		for i, l := range lines {
			if l.space > 0 && l.space+level >= 4 && i > 0 {
				n++
			}
		}
		return n
	}
	level, items := 3, len(m.made())
	for level > 1 && high(level)+2 > room {
		level--
	}
	for level > 0 && high(level) > room {
		level--
	}
	for high(level) > room && items > 1 {
		items--
		lines = m.lines(items)
	}
	y := r.Y + 1
	if high(level)+2 <= room {
		y++
	}
	for i, l := range lines {
		if l.space > 0 && l.space+level >= 4 && i > 0 {
			y++
		}
		if y >= r.Y+r.H-1 {
			break
		}
		l.draw(y)
		y++
	}
}

func (m *makeApp) lines(items int) []makeLine {
	e := m.e
	p, h, r := &e.p, e.p.h, e.geo.list
	x, end := r.X+2, r.X+r.W-2
	w := end - x
	wide := w >= 30
	grey := token.Mix(h.bg, h.dim, 0.5)
	button := 1
	if wide {
		button = 2
	}
	var out []makeLine
	add := func(space int, draw func(y int)) { out = append(out, makeLine{space, draw}) }
	say := func(space int, s string, ink token.RGB, bold bool) {
		for i, l := range wrap(s, w) {
			if i > 0 {
				space = 0
			}
			add(space, func(y int) { p.text(x, y, l, ink, bold) })
		}
	}
	rule := func() {
		if r.H >= 34 {
			add(2, func(y int) { p.text(x, y, strings.Repeat(string(p.rule()), w), h.line, false) })
		}
	}
	tick := "✓ "
	if p.plain {
		tick = "* "
	}
	pick := func(long, short string) string {
		if ui.Width(long) <= w {
			return long
		}
		return short
	}
	switch {
	case m.busy && m.slow:
		say(0, "Making your app for the first time.", h.ink, true)
		say(0, "This takes a minute.", h.dim, false)
	case m.busy || m.app == nil && m.bad == "":
		say(0, "Making your app...", h.ink, true)
		say(0, pick("The first time takes longer.", "This takes a moment."), h.dim, false)
	case m.bad != "":
		say(0, "It does not work yet", h.coral, true)
		say(0, m.bad, h.ink, false)
		add(2, func(y int) { m.hitPill(x, y, "  Try again  ", h.green, h.on, m.again) })
	default:
		say(0, pick(tick+"We opened it and it works.", tick+"It works"), h.green, true)
		if e.geo.pane.W >= 32 {
			add(0, func(y int) {
				p.text(x+2, y, cut(pick("You see the real app running.", "See it run here."), w-2), h.dim, false)
			})
		}
		add(2, func(y int) {
			label, show := "  Open it now  ", "Show the file"
			if !wide {
				label, show = "Open it now", "Show file"
			}
			k := m.hitPill(x, y, label, h.green, h.on, e.opt.Make.Open) + 1
			p.text(x+k, y, show, h.ink, false)
			m.hit(cell.Rect{X: x + k, Y: y, W: len(show), H: 1}, func() { e.note, e.bad = e.opt.Make.Show(), false })
		})
	}
	rule()
	m.madeUp(&out, items, x, w)
	rule()
	say(3, "Give it to a friend", h.ink, true)
	if wide {
		say(0, "What do they use?", h.dim, false)
	}
	pills := func(space int, names []string, on int, set func(i int)) {
		add(space, func(y int) {
			at := x
			for i, s := range names {
				if wide {
					s = " " + s + " "
				}
				bg, fg := grey, h.ink
				if i == on {
					bg, fg = h.blue, h.on
				}
				at += m.hitPill(at, y, s, bg, fg, func() { set(i) }) + 1
			}
		})
	}
	pills(button, []string{systems[0].name, systems[1].name, systems[2].name}, m.system, func(i int) { m.system = i })
	m.leftOut()
	if !m.noNumbers {
		if wide {
			say(2, "Which numbers do they get?", h.dim, false)
		}
		own := 0
		if m.own {
			own = 1
		}
		pills(4, []string{"Samples", "My own"}, own, func(i int) { m.own = i == 1 })
	}
	c, done := m.copied[m.copyKey()]
	switch {
	case m.saving && m.slowCopy:
		say(1, "Making the first copy for "+systems[m.system].name+".", h.ink, false)
		say(0, "This takes a minute.", h.dim, false)
	case m.saving:
		say(1, "Making the copy...", h.ink, false)
	case done:
		say(1, tick+cut(c.Name, w-2), h.green, true)
		s := "We cannot open it here. Ask your friend to try it."
		if c.Opened {
			s = "We opened it and it works. Send this file."
		}
		say(0, s, h.dim, false)
	default:
		s := "No file names and no programs go with it."
		if m.own && !m.noNumbers {
			s = "They get the numbers of now. No programs go with it."
		}
		if n := m.leftOut(); n > 0 {
			s = "Your files and programs stay here. " + strconv.Itoa(n) + " parts that need them do too."
			if n == 1 {
				s = "Your files and programs stay here. 1 part that needs them does too."
			}
		}
		say(1, s, h.dim, false)
	}
	add(2, func(y int) {
		label := " Save a copy "
		if wide {
			label = "  Save a copy  "
		}
		m.hitPill(x, y, label, grey, h.ink, m.look)
	})
	if m.app != nil {
		add(1, func(y int) {
			s, link := "To start it in a terminal: ", "Copy the command"
			if !wide {
				s = ""
			}
			p.text(x, y, s, h.dim, false)
			p.text(x+len(s), y, link, h.dim, false)
			m.hit(cell.Rect{X: x + len(s), Y: y, W: len(link), H: 1}, func() { e.note, e.bad = e.opt.Make.CopyCommand(), false })
		})
	}
	return out
}

func (m *makeApp) leftOut() int {
	if key := m.copyKey(); key != m.leftOf {
		m.leftOf = key
		var src []byte
		src, m.left, _ = share(*m.e.doc, m.own)
		other, _, _ := share(*m.e.doc, !m.own)
		m.noNumbers = len(src) > 0 && bytes.Equal(src, other)
	}
	return m.left
}

func (m *makeApp) madeUp(out *[]makeLine, items, x, w int) {
	e := m.e
	p, h := &e.p, e.p.h
	add := func(space int, draw func(y int)) { *out = append(*out, makeLine{space, draw}) }
	list := m.made()
	if len(list) == 0 {
		add(3, func(y int) { p.text(x, y, "Nothing here is made up", h.ink, true) })
		return
	}
	add(3, func(y int) { p.text(x, y, "Still made up", h.readable(h.yellow, h.bg), true) })
	if w >= 30 {
		add(0, func(y int) { p.text(x, y, cut("The app says Sample on them.", w), h.dim, false) })
	}
	root := e.doc.Root()
	for i, u := range list {
		if i == items {
			add(0, func(y int) { p.text(x+2, y, "and "+strconv.Itoa(len(list)-items)+" more", h.dim, false) })
			return
		}
		n := root.At(u.in)
		name, box := partName(root, u.in)
		value := strconv.Itoa(u.made) + " rows"
		if u.made == 1 {
			value = "1 row"
		}
		if rowsAttr(n) == "" {
			value = e.valueOf(root, n)
		}
		value = cut(value, 8)
		role := n.AttrString("role")
		if b := root.At(box); b != nil && b.AttrString("role") != "" {
			role = b.AttrString("role")
		}
		add(1, func(y int) {
			end := x + w
			p.set(x, y, p.dot(), roleHue(h, role))
			p.text(end-6, y, "Change", h.ink, false)
			at := end - 9 - ui.Width(value)
			p.text(at, y, value, h.dim, false)
			p.text(x+2, y, cut(name, at-x-3), h.ink, false)
			m.hit(cell.Rect{X: x, Y: y, W: w, H: 1}, func() { m.change(u) })
		})
	}
}
