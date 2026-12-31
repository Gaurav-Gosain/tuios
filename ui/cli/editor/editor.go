// Package editor is a visual editor for TML apps. A person drags parts onto
// a canvas that draws the real app, and the TML file changes with each step.
//
// The package draws into a ui.Frame and takes ui.Event values, so it runs on
// any host: a terminal, a pane or a web page. It opens no files and runs no
// commands. The host does that through Options.
package editor

import (
	"embed"
	"image"
	"slices"
	"strings"
	"sync"
	"time"

	"tuios.dev/cell"
	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// Options set up an Editor.
type Options struct {
	// Source is the document to open, as TML text. With no source the editor
	// starts with the page of ideas.
	Source []byte
	// Save writes the document after each change. title is the name of the
	// app, for a host that has no file name yet. Nil saves nothing. A SaveError
	// gives the person a way out.
	Save func(title string, src []byte) error
	// Make turns the document into a finished app. The editor shows the
	// button "Make my app" only when Make is set.
	Make Maker
	// Wake asks the host to call Update with an empty event soon. It must be
	// safe to call from any goroutine.
	Wake func()
	// Command returns the command that starts the app from a shell. The
	// editor shows it while the person tries the app. Nil or empty shows none.
	Command func() string
	// List reads a folder for the file picker, and Read reads a file that the
	// person picked there. An empty name is the folder of the app. The editor
	// opens no files when one of them is nil.
	List func(dir string) (Folder, error)
	Read func(name string) ([]byte, error)
	// Picture reads a PNG or JPG picture and returns a small PNG of it. The
	// editor puts it in the document. With nil the person cannot choose one.
	Picture func(name string) ([]byte, error)
	// There reports why a file of the app does not open, or nil. The editor
	// asks once a minute, and shows the answer on the parts with its numbers.
	// It must return ErrNotAllowed, and not look at the disk, for a file that
	// the person did not allow this app to read.
	There func(name string) error
	// Helper is an assistant that changes the page as the person asks for it.
	// Nil hides that line.
	Helper *Helper
	// Theme is ThemeNight, ThemeDay or ThemeOwn. Empty takes night or day
	// from the background of the terminal.
	Theme string
}

const pasteKeys = "To paste, press Ctrl+Shift+V. On a Mac, press Cmd+V."

type mode uint8

const (
	starting mode = iota
	building
	trying
)

type focus uint8

const (
	onCanvas focus = iota
	onList
)

type pressed struct {
	x, y  int
	tile  int
	ptr   string
	cycle bool
}

type drag struct {
	tile  int
	ptr   string
	name  string
	x, y  int
	keys  bool
	stick bool
	at    int
	slots []slot
	slot  slot
	ok    bool
}

type menuItem struct {
	mini, name string
	hue        int
	do         func()
}

type menu struct {
	x, y  int
	at    int
	items []menuItem
}

type target struct {
	r    cell.Rect
	id   string
	do   func()
	tile int
}

type sizing struct {
	ptr  string
	x, y int
}

// Editor is the editor. It is not safe for concurrent use.
type Editor struct {
	opt   Options
	theme string
	mode  mode
	focus focus

	doc    *edit.Doc
	surf   *loom.Surface
	limits tml.Limits
	pal    *loom.Palette
	palFor paletteKey
	sc     *scene
	stale  bool
	canvas cell.Rect
	view   cell.Rect

	idea   int
	listAt int
	sel    string
	press  *pressed
	drag   *drag
	menu   *menu
	side   side
	grid   *grid
	mx, my int
	hot    int
	geo    geometry

	p       paint
	targets []target
	barFrom int
	tour    tour
	note    string
	bad     bool
	saved   bool
	quit    bool
	leaving bool
	fixes   []Fix
	trouble string

	sizing *sizing
	size   int
	typing *typing
	page   *cell.Buffer

	clock func() time.Time
	wish  wish

	lost     map[string]string
	looked   string
	lookedAt time.Time

	mu    sync.Mutex
	inbox []func()
}

type paletteKey struct {
	h     hues
	depth token.Depth
}

// New makes an editor. It returns an error when the source is not a valid
// TML text document.
func New(o Options) (*Editor, error) {
	e := &Editor{opt: o, theme: o.Theme, limits: tml.PersonLimits(), hot: -1}
	if o.Source != nil {
		if err := e.load(tidy(o.Source)); err != nil {
			return nil, err
		}
		e.saved = true
	}
	return e, nil
}

func (e *Editor) later(do func()) {
	e.mu.Lock()
	e.inbox = append(e.inbox, do)
	e.mu.Unlock()
	if e.opt.Wake != nil {
		e.opt.Wake()
	}
}

func (e *Editor) catchUp() {
	e.mu.Lock()
	todo := e.inbox
	e.inbox = nil
	e.mu.Unlock()
	for _, do := range todo {
		do()
	}
}

func (e *Editor) load(src []byte) error {
	d, err := edit.Open(src)
	if err != nil {
		return err
	}
	e.doc, e.mode, e.sel, e.surf = d, building, "", nil
	e.focus, e.hot = onCanvas, -1
	return nil
}

// Tell shows a line at the bottom until the next key or click. bad gives it
// the color of an error.
func (e *Editor) Tell(line string, bad bool) { e.note, e.bad = line, bad }

// Source returns the document, or nil on the page of ideas.
func (e *Editor) Source() []byte {
	if e.doc == nil {
		return nil
	}
	return e.doc.Source()
}

// Done reports whether the person asked to leave.
func (e *Editor) Done() bool { return e.quit }

//go:embed ideas/*.tml
var ideaFiles embed.FS

type idea struct{ name, about, short, file string }

var ideas = []idea{
	{"My shop", "Sales today at a glance", "Sales today", "shop"},
	{"My day", "Tasks, weather and time", "Tasks and weather", "day"},
	{"My computer", "See what makes it slow", "What is slow", "computer"},
	{"Quiz night", "Questions and scores", "With scores", "quiz"},
	{"My garden", "What needs water", "What needs water", "garden"},
	{"Empty page", "Start from nothing", "From nothing", "empty"},
}

func (e *Editor) start(i int) {
	src, err := ideaFiles.ReadFile("ideas/" + ideas[i].file + ".tml")
	if err == nil {
		err = e.load(src)
	}
	if err != nil {
		e.fail(err)
		return
	}
	e.save()
}

func (e *Editor) title() string {
	if t := e.doc.Root().AttrString("title"); t != "" {
		return t
	}
	return "My app"
}

func (e *Editor) fail(err error) {
	e.note, e.bad = plainError(err), true
}

func (e *Editor) save() {
	e.note, e.bad = "", false
	if e.opt.Save == nil {
		return
	}
	if err := e.opt.Save(e.title(), e.doc.Source()); err != nil {
		e.saveFailed(err)
		return
	}
	e.saved, e.fixes, e.trouble = true, nil, ""
}

func (e *Editor) changed(err error) {
	if err != nil {
		e.fail(err)
		return
	}
	if e.doc.CanUndo() && e.doc.Root().AttrString("id") == "" {
		_ = e.doc.Amend(func() error { return e.doc.Set("", "id", loom.AppID) })
	}
	e.refresh()
	e.save()
}

func (e *Editor) refresh() {
	if e.side != nil && !e.side.reload() {
		e.side, e.grid = nil, nil
	}
	if e.surf != nil {
		if err := e.surf.Replace(e.shownRoot(), false); err != nil {
			e.surf = nil
		}
	}
	e.stale = true
	if e.doc.Root().At(e.sel) == nil {
		e.sel = ""
	}
}

// Update takes one event of the person.
func (e *Editor) Update(ev ui.Event) ui.Action {
	e.catchUp()
	switch ev.Kind {
	case ui.KeyEvent:
		e.key(ev)
		e.checkSide()
	case ui.MouseEvent:
		e.mouse(ev.Mouse)
		e.checkSide()
	case ui.PasteEvent:
		preview, _ := e.side.(*pasted)
		switch {
		case e.wish.look:
			e.note = decideNow
		case e.wish.on && e.hasWish():
			if e.wish.stop == nil {
				e.wish.f.insert(ev.Text)
			}
		case e.typing != nil:
			e.typing.f.insert(ev.Text)
			e.typed()
		case e.takesRows(ev.Text):
		case preview != nil && preview.f != nil:
			preview.f.insert(ev.Text)
		case e.grid != nil && e.grid.f != nil:
			e.grid.f.insert(ev.Text)
			e.grid.typed()
		case e.grid != nil && !strings.ContainsAny(strings.TrimSpace(ev.Text), "\n\t"):
			e.grid.open(strings.TrimSpace(ev.Text), -1)
		case e.mode == trying && e.surf != nil:
			_, _ = e.surf.Paste(ev.Text)
		}
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

func (e *Editor) takesRows(text string) bool {
	if e.mode != building || !strings.ContainsAny(strings.TrimSpace(text), "\r\n\t") {
		return false
	}
	in := ""
	if e.side != nil {
		if e.grid == nil && !e.pasting() {
			return false
		}
		in = e.side.part()
	} else if u, ok := e.sc.unit(e.sel); ok {
		in = u.in
	}
	n := e.doc.Root().At(in)
	if in == "" || n == nil || !e.hasRows(n) {
		return false
	}
	e.closeSide()
	e.paste(in, text)
	if e.side == nil {
		note := e.note
		e.openGrid(in, 0)
		e.note, e.bad = note, true
	}
	return true
}

func (e *Editor) pasting() bool {
	_, ok := e.side.(*pasted)
	return ok
}

func (e *Editor) hush() {
	e.note, e.bad = "", false
}

func (e *Editor) key(ev ui.Event) {
	e.hush()
	if ev.Is("ctrl+c", "ctrl+q") {
		e.Leave()
		if !e.Saved() && !e.leaving {
			e.leaving = true
			e.note, e.bad = "Not saved. Press Ctrl+C again to leave.", true
			return
		}
		e.quit = true
		return
	}
	e.leaving = false
	if ev.Is("ctrl+s") {
		w, _ := e.side.(*whenPressed)
		switch {
		case e.wish.look:
			e.note = decideNow
		case e.pasting():
			e.note = "Review the rows first. Press Enter to keep them."
		case e.typing != nil:
			e.endTyping(true)
		case e.grid != nil && e.grid.f != nil:
			e.grid.end(true)
		case w != nil && w.f != nil:
			w.keep()
		case len(e.fixes) > 0:
			e.mend(0)
		case !e.Saved():
			e.save()
		case e.opt.Save != nil && e.doc != nil:
			e.note = "Each change is saved for you."
		}
		return
	}
	if ev.Is("f2") {
		e.nextTheme()
		return
	}
	if ev.Is("f6") && e.opt.Make != nil && e.mode != starting {
		if e.typing == nil || e.endTyping(true) {
			e.make()
		}
		return
	}
	if e.tourKey(ev) {
		return
	}
	if e.typing == nil && e.wishKey(ev) {
		return
	}
	if ev.Is("ctrl+v", "super+v") && e.mode == building {
		e.note = pasteKeys
		return
	}
	if e.typing != nil {
		e.typeKey(ev)
		return
	}
	switch e.mode {
	case starting:
		e.startKey(ev)
	case trying:
		if e.menu != nil && !ev.Is("f5") {
			e.menuKey(ev)
			return
		}
		if ev.Is("f5") {
			e.try(false)
			return
		}
		if e.surf == nil {
			return
		}
		res, err := e.surf.Key(ev.Key)
		e.effects(res)
		if err == nil && ev.Is("esc") && !res.View && len(res.Changed) == 0 && len(res.Effects) == 0 {
			e.try(false)
		}
	case building:
		e.buildKey(ev)
	}
}

func (e *Editor) effects(res loom.Result) {
	for _, x := range res.Effects {
		switch x.Action {
		case "close":
			e.try(false)
			e.note = "Your app closed. You are back in the editor."
		case "run":
			e.note = "The editor does not run commands. Start your app to use this button."
		}
	}
}

func (e *Editor) nextTheme() {
	switch e.theme {
	case ThemeNight:
		e.theme = ThemeDay
	case ThemeDay:
		e.theme = ThemeOwn
	default:
		e.theme = ThemeNight
	}
}

func (e *Editor) startKey(ev ui.Event) {
	n := len(ideas)
	switch {
	case ev.Is("right", "l", "tab"):
		e.idea = (e.idea + 1) % n
	case ev.Is("left", "h", "shift+tab"):
		e.idea = (e.idea + n - 1) % n
	case ev.Is("down", "j"):
		e.idea = min(e.idea+e.geo.cols, n-1)
	case ev.Is("up", "k"):
		e.idea = max(e.idea-e.geo.cols, 0)
	case ev.Is("enter", "space"):
		e.start(e.idea)
	}
}

func (e *Editor) try(on bool) {
	e.dropWish()
	e.wish.on = false
	e.closeSide()
	e.mode, e.menu, e.drag, e.press = building, nil, nil, nil
	if on {
		e.mode = trying
	}
	e.surf = nil
	e.note = ""
}

func (e *Editor) buildKey(ev ui.Event) {
	switch {
	case e.menu != nil:
		e.menuKey(ev)
		return
	case e.drag != nil:
		e.carryKey(ev)
		return
	case ev.Is("f5"):
		e.try(true)
		return
	case e.side != nil:
		e.side.key(ev)
		return
	case ev.Is("ctrl+z"):
		e.undo()
		return
	case ev.Is("ctrl+y", "ctrl+shift+z", "ctrl+r"):
		e.redo()
		return
	case ev.Is("tab", "shift+tab"):
		if e.focus == onList {
			e.focus = onCanvas
		} else {
			e.focus = onList
		}
		return
	}
	switch e.focus {
	case onList:
		e.listKey(ev)
	default:
		e.canvasKey(ev)
	}
}

func (e *Editor) undo() {
	if e.side != nil && e.side.undo() {
		return
	}
	was := e.doc.Root()
	if e.doc.Undo() {
		e.stepped(was)
		return
	}
	e.note, e.bad = "Nothing to undo", false
}

func (e *Editor) redo() {
	was := e.doc.Root()
	if e.doc.Redo() {
		e.stepped(was)
	}
}

func (e *Editor) stepped(was *tml.Node) {
	if at := changedPart(was, e.doc.Root()); at != "" {
		e.sel, e.focus = at, onCanvas
	}
	e.refresh()
	e.save()
}

func (e *Editor) listKey(ev ui.Event) {
	n, cols := len(parts), e.geo.tileCols
	rows := (n + 1) / 2
	switch {
	case e.geo.list.W == 0 && ev.Is("right", "l"):
		e.listAt = min(n-1, e.listAt%rows+rows)
	case e.geo.list.W == 0 && ev.Is("left", "h"):
		e.listAt %= rows
	case ev.Is("down", "j"):
		e.listAt = min(e.listAt+cols, n-1)
	case ev.Is("up", "k"):
		e.listAt = max(e.listAt-cols, 0)
	case ev.Is("right", "l"):
		if cols == 1 || e.listAt%cols == cols-1 {
			e.focus = onCanvas
			return
		}
		e.listAt = min(e.listAt+1, n-1)
	case ev.Is("left", "h"):
		e.listAt = max(e.listAt-1, 0)
	case ev.Is("enter", "space"):
		e.carry(e.listAt, "")
	case ev.Is("esc"):
		e.focus = onCanvas
	}
}

func (e *Editor) canvasKey(ev ui.Event) {
	dirs := map[string][2]int{"left": {-1, 0}, "right": {1, 0}, "up": {0, -1}, "down": {0, 1}}
	if d, ok := dirs[ev.Key]; ok && e.sc != nil {
		if to, ok := e.sc.next(e.sel, d[0], d[1]); ok {
			e.sel = to
		} else if d[0] < 0 {
			e.focus = onList
		}
		return
	}
	if ev.Is("esc") {
		if e.sel != "" && e.sc != nil {
			e.sel = e.sc.outer(e.sel)
		}
		return
	}
	if e.sel == "" {
		if ev.Is("enter", "space", "delete", "backspace", "ctrl+d") {
			e.note = "Choose a part first"
		}
		return
	}
	switch {
	case ev.Is("enter") && e.openRows():
	case ev.Is("enter") && e.typeSelected():
	case ev.Is("enter"):
		e.startTour()
	case ev.Is("shift+left", "shift+right", "shift+up", "shift+down"):
		if u, ok := e.sc.unit(e.sel); ok {
			d := map[string][2]int{"shift+left": {-2, 0}, "shift+right": {2, 0}, "shift+up": {0, -1}, "shift+down": {0, 1}}[ev.Key]
			e.changed(e.resize(e.sel, u.r.Dx()+d[0], u.r.Dy()+d[1]))
		}
	case ev.Is("space"):
		e.carry(-1, e.sel)
	case ev.Is("delete", "backspace"):
		e.remove()
	case ev.Is("ctrl+d"):
		e.copy()
	case ev.Printable():
		e.note = "To type in this part, click its words or press Enter."
	}
}

func (e *Editor) openRows() bool {
	root := e.doc.Root()
	in := content(root, e.sel)
	n := root.At(in)
	if !e.hasRows(n) || n.Type == "list" && slices.Contains(keptKeys(root), stateKey(n.AttrString("items"))) {
		return false
	}
	e.openGrid(in, 0)
	return e.grid != nil
}

func (e *Editor) menuKey(ev ui.Event) {
	n := len(e.menu.items)
	switch {
	case ev.Is("esc"):
		e.menu = nil
	case ev.Is("down", "j", "tab"):
		e.menu.at = (e.menu.at + 1) % n
	case ev.Is("up", "k", "shift+tab"):
		e.menu.at = (max(0, e.menu.at) + n - 1) % n
	case ev.Is("enter", "space"):
		do := e.menu.items[max(e.menu.at, 0)].do
		e.menu = nil
		do()
	}
}

func (e *Editor) carry(tile int, ptr string) {
	if e.sc == nil {
		return
	}
	d := &drag{tile: tile, ptr: ptr, keys: true, name: e.nameOf(tile, ptr), slots: e.places(tile, ptr)}
	if len(d.slots) == 0 {
		return
	}
	d.at = len(d.slots) - 1
	near := e.sel
	if ptr != "" {
		near = ptr
	}
	if near != "" {
		up, i := parentOf(near)
		for k, s := range d.slots {
			if s.parent == up && s.index == i+1 {
				d.at = k
			}
		}
	}
	d.slot, d.ok = d.slots[d.at], true
	e.drag, e.focus = d, onCanvas
}

func (e *Editor) isCard(tile int, ptr string) bool {
	if tile >= 0 {
		return strings.HasPrefix(parts[tile].tml, "<card")
	}
	n := e.doc.Root().At(ptr)
	return n != nil && n.Type == "card"
}

func (e *Editor) places(tile int, moving string) []slot {
	var out []slot
	for _, s := range e.sc.slots(moving, e.isCard(tile, moving)) {
		if moving == "" || !e.stays(moving, s) {
			out = append(out, s)
		}
	}
	return out
}

func (e *Editor) nameOf(tile int, ptr string) string {
	if tile >= 0 {
		return parts[tile].name
	}
	return tileOf(e.doc.Root().At(content(e.doc.Root(), ptr)).Type)
}

func (e *Editor) carryKey(ev ui.Event) {
	d := e.drag
	if ev.Is("esc") {
		e.drag, e.press = nil, nil
		return
	}
	if !d.keys {
		return
	}
	n := len(d.slots)
	switch {
	case ev.Is("down", "right", "j", "l", "tab"):
		d.at = (d.at + 1) % n
	case ev.Is("up", "left", "k", "h", "shift+tab"):
		d.at = (d.at + n - 1) % n
	case ev.Is("enter", "space"):
		e.let()
		return
	}
	d.slot = d.slots[d.at]
}

func (e *Editor) stays(ptr string, s slot) bool {
	if s.wrap != "" {
		return s.parent == ptr
	}
	up, i := parentOf(ptr)
	return s.parent == up && (s.index == i || s.index == i+1)
}

func (e *Editor) let() {
	d := e.drag
	e.drag, e.press = nil, nil
	if !d.ok {
		return
	}
	var at string
	var err error
	if d.tile >= 0 {
		at, err = put(e.doc, parts[d.tile], d.slot)
	} else {
		if e.stays(d.ptr, d.slot) {
			return
		}
		at, err = move(e.doc, d.ptr, d.slot)
	}
	if err == nil {
		e.sel, e.focus = at, onCanvas
	}
	e.changed(err)
}

func (e *Editor) remove() {
	ptr := e.sel
	e.sel, e.focus = "", onCanvas
	e.changed(e.doc.Group(func() error {
		if err := drop(e.doc, ptr); err != nil {
			return err
		}
		if err := e.settleLinks(); err != nil {
			return err
		}
		if err := settleKept(e.doc); err != nil {
			return err
		}
		return settleButtons(e.doc)
	}))
}

func (e *Editor) copy() {
	at, err := double(e.doc, e.sel)
	if err == nil {
		e.sel = at
	}
	e.changed(err)
}

func inRect(r cell.Rect, x, y int) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

func (e *Editor) targetAt(x, y int) *target {
	for i := len(e.targets) - 1; i >= 0; i-- {
		if inRect(e.targets[i].r, x, y) {
			return &e.targets[i]
		}
	}
	return nil
}

func (e *Editor) mouse(m ui.Mouse) {
	t := e.targetAt(m.X, m.Y)
	e.hot, e.mx, e.my = -1, m.X, m.Y
	if m.Action == ui.Press {
		e.hush()
		e.tour.on = false
	}
	if t != nil && t.tile >= 0 {
		e.hot = t.tile
	}
	if e.wish.look && (t == nil || t.id != "wish") {
		if m.Action == ui.Press {
			e.note = decideNow
		}
		return
	}
	if m.Action == ui.Press && t != nil && t.id == "wish" && m.Button == ui.Left {
		t.do()
		return
	}
	if m.Action == ui.Press {
		e.wish.on = false
	}
	if e.menu != nil && m.Action == ui.Wheel {
		key := "down"
		if m.Button == ui.WheelUp {
			key = "up"
		}
		e.menuKey(ui.Event{Kind: ui.KeyEvent, Key: key})
		return
	}
	if e.typing != nil && e.typeMouse(m) {
		return
	}
	if e.side != nil && m.Action == ui.Press && m.Button <= ui.Right {
		e.side.press(t)
	}
	if s := e.sizing; s != nil {
		s.x, s.y = m.X, m.Y
		if m.Action == ui.Release {
			w, h := e.sizeTo()
			e.sizing = nil
			e.changed(e.resize(s.ptr, w, h))
		}
		return
	}
	if e.drag != nil {
		e.dragMouse(m)
		return
	}
	if m.Action == ui.Press && m.Button == ui.Left {
		if e.menu != nil {
			e.menu = nil
			if t != nil && t.id == "menu" {
				t.do()
			}
			return
		}
		if t != nil && t.do != nil {
			t.do()
			return
		}
	}
	switch e.mode {
	case starting:
		if m.Action == ui.Motion && t != nil && t.id == "idea" {
			e.idea = t.tile
		}
		e.hot = -1
		return
	case trying:
		if e.surf == nil || !inRect(e.canvas, m.X, m.Y) && m.Action != ui.Release {
			return
		}
		if m.Button > ui.WheelDown || m.Action == 0 {
			return
		}
		a := loom.Press
		switch m.Action {
		case ui.Release:
			a = loom.Release
		case ui.Motion:
			a = loom.Motion
		}
		res, _ := e.surf.Mouse(loom.Mouse{X: m.X - e.canvas.X, Y: m.Y - e.canvas.Y, Button: loom.MouseButton(m.Button), Action: a})
		e.effects(res)
		return
	}
	if a, ok := e.side.(*makeApp); ok {
		a.mouse(m)
		return
	}
	switch m.Action {
	case ui.Wheel:
		e.wheel(m)
	case ui.Press:
		e.down(m, t)
	case ui.Motion:
		if p := e.press; p != nil && (abs(m.X-p.x) > 1 || m.Y != p.y) {
			e.grab(m)
		}
	case ui.Release:
		p := e.press
		e.press = nil
		if p == nil {
			return
		}
		if p.tile >= 0 {
			e.press = p
			e.grab(m)
			e.drag.stick = true
			return
		}
		if x, y := m.X-e.canvas.X, m.Y-e.canvas.Y; p.cycle && !e.typeAt(x, y, false) && !e.openGridAt(x, y) {
			e.deeper(m.X, m.Y)
		}
	}
}

func abs(n int) int { return max(n, -n) }

func (e *Editor) wheel(m ui.Mouse) {
	if t := e.targetAt(m.X, m.Y); t != nil && t.id == "tile" && e.geo.list.W > 0 && e.geo.list.H-2 < len(parts) {
		e.focus = onList
		if m.Button == ui.WheelUp {
			e.listAt = max(0, e.listAt-1)
		} else {
			e.listAt = min(len(parts)-1, max(e.listAt+1, e.geo.list.H-2))
		}
		return
	}
	if l, ok := e.side.(*pasted); ok {
		l.top++
		if m.Button == ui.WheelUp {
			l.top -= 2
		}
		return
	}
	if e.grid != nil && inRect(e.geo.list, m.X, m.Y) {
		e.grid.top++
		if m.Button == ui.WheelUp {
			e.grid.top -= 2
		}
		return
	}
	if e.surf == nil || e.sc == nil || !inRect(e.canvas, m.X, m.Y) {
		return
	}
	b := loom.WheelDown
	if m.Button == ui.WheelUp {
		b = loom.WheelUp
	}
	_, _ = e.surf.Mouse(loom.Mouse{X: m.X - e.canvas.X, Y: m.Y - e.canvas.Y, Button: b})
	e.stale = true
}

func (e *Editor) down(m ui.Mouse, t *target) {
	e.press = nil
	if t != nil && t.tile >= 0 {
		e.listAt = t.tile
		if m.Button == ui.Left {
			e.press = &pressed{x: m.X, y: m.Y, tile: t.tile}
		}
		return
	}
	if e.sc == nil || m.Button != ui.Left && m.Button != ui.Right {
		return
	}
	if t != nil && t.id == "corner" && m.Button == ui.Left {
		e.sizing = &sizing{ptr: e.sel, x: m.X, y: m.Y}
		return
	}
	if t != nil && t.id == "panel" {
		return
	}
	e.focus = onCanvas
	under := e.sc.unitsAt(m.X-e.canvas.X, m.Y-e.canvas.Y)
	if w, ok := e.side.(*whenPressed); ok && m.Button == ui.Left && t == nil && w.clicked() {
		return
	}
	if f, ok := e.side.(*from); ok && m.Button == ui.Left {
		if i := f.sourceAt(); i >= 0 {
			f.show(i, 0)
			return
		}
	}
	if e.grid != nil && m.Button == ui.Left {
		if r, c, ok := e.gridAt(e.grid.in, m.X-e.canvas.X, m.Y-e.canvas.Y, e.grid.c); ok {
			e.grid.jump(r, c)
			e.press = &pressed{x: m.X, y: m.Y, tile: -1, ptr: e.sel}
			return
		}
	}
	if l, ok := e.side.(*pasted); ok {
		if r, c, ok := e.gridAt(l.in, m.X-e.canvas.X, m.Y-e.canvas.Y, l.c); ok {
			l.jump(r, c)
		}
		return
	}
	if len(under) == 0 && t == nil {
		under = e.near(m.X, m.Y)
	}
	if len(under) == 0 || !inRect(e.view, m.X, m.Y) {
		e.sel = ""
		return
	}
	if m.Count == 2 && m.Button == ui.Left && e.typeAt(m.X-e.canvas.X, m.Y-e.canvas.Y, true) {
		return
	}
	cycle := false
	for _, u := range under {
		cycle = cycle || u.ptr == e.sel
	}
	if !cycle {
		e.sel = under[0].ptr
	}
	if m.Button == ui.Right {
		e.actions(m.X, m.Y)
		return
	}
	e.press = &pressed{x: m.X, y: m.Y, tile: -1, ptr: e.sel, cycle: cycle}
}

func ringOf(r cell.Rect) cell.Rect {
	return cell.Rect{X: r.X - 2, Y: r.Y - 1, W: r.W + 4, H: r.H + 2}
}

func (e *Editor) near(x, y int) []unit {
	for _, u := range e.sc.units {
		if !u.framed && inRect(ringOf(e.onScreen(u.r)), x, y) {
			return []unit{u}
		}
	}
	return nil
}

func (e *Editor) deeper(x, y int) {
	under := e.sc.unitsAt(x-e.canvas.X, y-e.canvas.Y)
	for i, u := range under {
		if u.ptr == e.sel {
			e.sel = under[(i+1)%len(under)].ptr
			return
		}
	}
}

func (e *Editor) actions(x, y int) {
	u, ok := e.sc.unit(e.sel)
	if !ok {
		return
	}
	m := &menu{x: x, y: y, at: -1}
	add := func(name string, do func()) { m.items = append(m.items, menuItem{name: name, do: do}) }
	if name, _, do := e.action(u); do != nil {
		add(name, do)
	}
	if name, _, do := e.second(u); do != nil {
		add(name, do)
	}
	if n := e.doc.Root().At(u.ptr); n.Type == "card" && !isLive(n.AttrString("title")) {
		add("Change title", func() { e.typeOne(u.ptr + " title") })
	}
	if n := e.doc.Root().At(u.in); len(m.items) == 0 || n.Type == "button" {
		add("Change words", func() { e.typeSelected() })
	}
	if colorable(e.doc.Root().At(u.ptr)) {
		add("Color", func() { e.openColors(u, x, y) })
	}
	if e.canSize(u.ptr) {
		add("Size", func() { e.openSize(u.ptr, x, y) })
	}
	add("Copy", e.copy)
	add("Move", func() { e.carry(-1, e.sel) })
	add("Put a box around it", func() {
		at, err := e.doc.Wrap(e.sel, `card title="Box"`)
		if err == nil {
			e.sel = at
		}
		e.changed(err)
	})
	add("Remove", e.remove)
	e.menu = m
}

func (e *Editor) openColors(u unit, x, y int) {
	m := &menu{x: x, y: y, at: -1}
	for i, name := range []string{"Yellow", "Red", "Green", "Blue", "Pink"} {
		m.items = append(m.items, menuItem{mini: string(e.p.dot()), hue: i + 1, name: name, do: func() {
			e.changed(recolor(e.doc, u.ptr, u.in, swatchRoles[i]))
		}})
	}
	e.menu = m
}

func (e *Editor) openAdd(x, y int) {
	m := &menu{x: x, y: y, at: -1}
	for i, p := range parts {
		m.items = append(m.items, menuItem{mini: p.mini, name: p.name, do: func() { e.addAtEnd(i) }})
	}
	e.menu = m
}

func (e *Editor) addAtEnd(tile int) {
	s, ok := e.sc.end()
	if !ok {
		return
	}
	at, err := put(e.doc, parts[tile], s)
	if err == nil {
		e.sel, e.focus = at, onCanvas
	}
	e.changed(err)
}

func (e *Editor) action(u unit) (name string, open bool, do func()) {
	n := e.doc.Root().At(u.in)
	open = e.side != nil && e.side.part() == u.in
	if e.hasRows(n) {
		return gridName(n), open, func() { e.openGrid(u.in, 0) }
	}
	if e.ownNumber(n) {
		return "Edit number", e.typing != nil && strings.HasSuffix(e.typing.id, " value"), func() { e.typeOne(" value") }
	}
	if n.Type == "stat" || n.Type == "gauge" {
		return getFrom, open, func() { e.openFrom(u.in) }
	}
	if n.Type == "image" && e.opt.List != nil && e.opt.Picture != nil {
		return "Choose a picture", open, func() { e.choosePicture(u.in) }
	}
	if n.Type == "button" {
		if n.AttrString("on-press") == "" && !open {
			return "When pressed: nothing yet", open, func() { e.openPressed(u.in) }
		}
		return "When pressed", open, func() { e.openPressed(u.in) }
	}
	labelled := false
	switch n.Type {
	case "toggle", "checkbox", "input", "textarea", "select", "slider":
		labelled = n.AttrString("label") != "" && !isLive(n.AttrString("label"))
	}
	if labelled || wordy(n) && !isLive(wordsOf(n)) {
		return "Change words", e.typing != nil, func() { e.typeSelected() }
	}
	return "", false, nil
}

func (e *Editor) ownNumber(n *tml.Node) bool {
	if n.Type != "stat" && n.Type != "gauge" {
		return false
	}
	v := n.AttrString("value")
	key, _, _, ok := counterIn(v)
	return !isLive(v) || ok && isNumber(stateOf(e.doc.Root()).vals[key])
}

func (e *Editor) second(u unit) (name string, open bool, do func()) {
	if !e.ownNumber(e.doc.Root().At(u.in)) {
		return "", false, nil
	}
	return getFrom, e.side != nil && e.side.part() == u.in, func() { e.openFrom(u.in) }
}

func (e *Editor) grab(m ui.Mouse) {
	p := e.press
	e.drag = &drag{tile: p.tile, ptr: p.ptr, name: e.nameOf(p.tile, p.ptr)}
	e.dragTo(m.X, m.Y)
}

func (e *Editor) dragMouse(m ui.Mouse) {
	d := e.drag
	switch m.Action {
	case ui.Wheel:
		e.wheel(m)
	case ui.Motion:
		if !d.keys {
			e.dragTo(m.X, m.Y)
		}
	case ui.Press:
		if m.Button != ui.Left {
			e.drag, e.press = nil, nil
			return
		}
		d.keys = false
		e.dragTo(m.X, m.Y)
		if d.stick {
			e.let()
		}
	case ui.Release:
		if d.stick || d.keys {
			return
		}
		e.dragTo(m.X, m.Y)
		e.let()
	}
}

func (e *Editor) dragTo(x, y int) {
	d := e.drag
	d.x, d.y, d.ok = x, y, false
	if e.sc == nil || !inRect(e.geo.pane, x, y) {
		return
	}
	d.slot, d.ok = e.sc.slotAt(x-e.canvas.X, y-e.canvas.Y, d.ptr, e.isCard(d.tile, d.ptr))
}

func (e *Editor) render(w, h int) *cell.Buffer {
	key := paletteKey{e.p.h, e.p.depth}
	if e.pal == nil || e.palFor != key {
		e.pal, e.palFor = e.p.palette(), key
		if e.surf != nil {
			e.surf.SetPalette(e.pal)
		}
	}
	if e.surf == nil {
		s, err := loom.New(e.shownRoot(), &loom.Options{Palette: e.pal, Limits: &e.limits, Placement: "popup", App: true})
		if err != nil {
			e.fail(err)
			return nil
		}
		e.surf, e.stale = s, true
	}
	out := e.surf.Render(w, h).Cells()
	e.page = out
	if e.stale || e.sc == nil || e.sc.size != image.Rect(0, 0, w, h) {
		e.sc, e.stale = newScene(e.doc.Root(), e.surf, w, h), false
	}
	return out
}

func (e *Editor) wait() (time.Duration, bool) {
	if e.wish.stop != nil {
		return time.Second, true
	}
	if e.mode != trying || e.surf == nil {
		return 0, false
	}
	return e.surf.NextFrame()
}
