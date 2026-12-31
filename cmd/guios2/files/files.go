// Package files is the Files tree of guios2: the folder of the focused
// pane, its folders opened in place, and the file operations of guios'
// Files tree: create, rename, delete and copy a path.
package files

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/fileicons"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// FS reads and changes the files of the machine a pane runs on, as
// *client.Client does with the daemon's fs methods.
type FS interface {
	Call(method string, params, out any) error
}

// FileDrag is the drag payload for a file or folder row, dropped onto a
// machine target to copy between machines.
type FileDrag struct {
	Host string
	Path string
	Name string
	Dir  bool
}

// Options tell a Tree what it shows and what it does with a file.
type Options struct {
	FocusOnOpen  bool
	CycleMachine func()
	FS           FS
	// Host names the machine these files live on ("" for this computer).
	Host func() string
	// Root is the folder the tree shows. Empty shows a note.
	Root func() string
	// RootLabel overrides the displayed root path when non-empty.
	RootLabel func() string
	// Git tells that Root holds a git repository, so entries git
	// ignores show faded.
	Git func() bool
	// Stamp changes when the folder may have changed, as the git state
	// of the repository. The tree then reads its open folders again.
	Stamp func() string
	// Remote tells that the files are on another machine: a delete
	// deletes for good there, as no trash is at hand.
	Remote func() bool
	// OnOpen shows a file, in quick look. focus moves the keyboard to it.
	OnOpen func(path string, focus bool)
	// Shown is the path quick look shows, to mark its row.
	Shown func() string
	// OnInsert types a path into the focused terminal. Nil turns the
	// key off.
	OnInsert func(path string)
}

const (
	rowH    = 26
	editMax = 3
)

type dirList struct {
	entries *ui.Signal[[]proto.FSEntry]
	err     *ui.Signal[string]
	busy    bool
	again   bool
}

type item struct {
	proto.FSEntry
	path   string
	rel    string
	parent string
	depth  int
	open   bool
	edit   bool
	err    string
}

func (it item) key() string {
	switch {
	case it.err != "":
		return it.rel + "/!"
	case it.edit && it.path == "":
		return it.rel + "/+"
	case it.Dir:
		return it.rel + "/"
	}
	return it.rel
}

type nameEdit struct {
	op     string
	dir    string
	rel    string
	path   string
	oldRel string
	dirEnt bool
	name   *ui.Signal[string]
	done   bool
}

const (
	opFile   = "file"
	opFolder = "folder"
	opRename = "rename"
)

type question struct {
	title, action string
	run           func()
}

// Tree is the Files tree. Make it with New and show it with View.
type Tree struct {
	o     Options
	c     *ui.Context
	dirs  map[string]*dirList
	open  map[string]bool
	ver   *ui.Signal[int]
	sel   *ui.Signal[string]
	edit  *ui.Signal[*nameEdit]
	ask   *ui.Signal[*question]
	note  *ui.Signal[string]
	items *ui.Memo[[]item]
	list  *ui.ListElement[item, string]
	icons map[string]*ui.SVG
	busy  bool
	held  []ui.KeyEvent
}

// New returns a Tree that reads through o.FS.
func New(o Options) *Tree {
	if o.Host == nil {
		o.Host = func() string { return "" }
	}
	if o.Git == nil {
		o.Git = func() bool { return false }
	}
	if o.Stamp == nil {
		o.Stamp = func() string { return "" }
	}
	if o.Remote == nil {
		o.Remote = func() bool { return false }
	}
	if o.Shown == nil {
		o.Shown = func() string { return "" }
	}
	return &Tree{o: o, dirs: map[string]*dirList{}, open: map[string]bool{}, ver: ui.NewSignal(0), sel: ui.NewSignal(""),
		edit: ui.NewSignal[*nameEdit](nil), ask: ui.NewSignal[*question](nil), note: ui.NewSignal(""), icons: map[string]*ui.SVG{}}
}

func (t *Tree) dir(p string) *dirList {
	d := t.dirs[p]
	if d == nil {
		d = &dirList{entries: ui.NewSignalFunc[[]proto.FSEntry](nil, slices.Equal), err: ui.NewSignal("")}
		t.dirs[p] = d
	}
	return d
}

func (t *Tree) fetch(p string) {
	d := t.dir(p)
	if d.busy {
		d.again = true
		return
	}
	d.busy = true
	fs, c, git := t.o.FS, t.c, t.o.Git()
	go func() {
		var res proto.FSList
		err := fs.Call("fs.list", proto.FSListParams{Dir: p, Hidden: true, Ignored: git}, &res)
		c.Post(func() {
			d.busy = false
			if err != nil {
				d.err.Set(err.Error())
			} else {
				d.err.Set("")
				d.entries.Set(res.Entries)
				if shown := t.o.Shown(); shown != "" && t.items != nil && t.dirs[p] == d && join(t.o.Root(), t.sel.Peek()) == shown {
					t.selectPath(shown)
				}
			}
			if d.again {
				d.again = false
				t.fetch(p)
			}
		})
	}()
}

func (t *Tree) reread() {
	root := t.o.Root()
	if root == "" {
		return
	}
	for p, d := range t.dirs {
		if p == root || t.open[p] && strings.HasPrefix(p, root) {
			t.fetch(p)
		} else if d.entries.Peek() != nil {
			delete(t.dirs, p)
		}
	}
	if t.dirs[root] == nil {
		t.fetch(root)
	}
}

func join(dir, name string) string {
	if strings.Contains(dir, "\\") && !strings.Contains(dir, "/") {
		return dir + "\\" + name
	}
	return joinSlash(dir, name)
}

func joinSlash(rel, name string) string {
	if rel == "" {
		return path.Clean(name)
	}
	return path.Clean(rel + "/" + name)
}

func (t *Tree) flatten() []item {
	t.ver.Get()
	root := t.o.Root()
	if root == "" {
		return nil
	}
	e := t.edit.Get()
	var out []item
	var walk func(dir, rel string, depth int)
	walk = func(dir, rel string, depth int) {
		d := t.dirs[dir]
		if d == nil {
			return
		}
		entries, err := d.entries.Get(), d.err.Get()
		if entries == nil {
			if err != "" {
				out = append(out, item{path: dir, rel: rel, depth: depth, err: err})
			}
			return
		}
		if e != nil && e.op != opRename && e.dir == dir {
			out = append(out, item{Dir: e.op == opFolder, rel: rel, parent: dir, depth: depth, edit: true})
		}
		out = slices.Grow(out, len(entries))
		for _, en := range entries {
			if en.Dir && en.Name == ".git" {
				continue
			}
			it := item{FSEntry: en, path: join(dir, en.Name), rel: joinSlash(rel, en.Name), parent: dir, depth: depth}
			it.open = en.Dir && t.open[it.path]
			it.edit = e != nil && e.op == opRename && e.path == it.path
			out = append(out, it)
			if it.open {
				walk(it.path, it.rel, depth+1)
			}
		}
	}
	walk(root, "", 0)
	return out
}

// View shows the tree. It fills its parent.
func (t *Tree) View() ui.Element {
	t.c = ui.Current()
	t.items = ui.NewMemoFunc(t.flatten, func(a, b []item) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	})
	ui.Watch(func() [3]string { return [3]string{t.o.Root(), t.o.Host(), t.o.Stamp()} }, func(k, prev [3]string) {
		if k[0] != prev[0] || k[1] != prev[1] {
			t.dirs, t.open = map[string]*dirList{}, map[string]bool{}
			t.sel.Set("")
			t.edit.Set(nil)
			t.ver.Set(t.ver.Peek() + 1)
		}
		t.reread()
	})
	col := ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	col.Label("Files").Children(func() {
		t.header()
		ui.Show(func() bool { return t.note.Get() != "" }, func() {
			ui.Text(t.note.Get).Style(s.FontSize(12), s.TextColor(theme.Text3), s.Padding(2, 16, 6, 16), s.MaxLines(3))
		})
		ui.DynamicOn(t.state, func(st string) {
			switch st {
			case "none":
				message("No folder", "Focus a pane to show its folder.")
			case "wait":
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Spinner() })
			case "err":
				message("The folder could not be read", t.dir(t.o.Root()).err.Peek())
			default:
				t.listView()
			}
		})
		ui.Show(func() bool { return t.ask.Get() != nil }, t.askBar)
	})
	return col
}

func (t *Tree) state() string {
	root := t.o.Root()
	switch {
	case root == "":
		return "none"
	case t.dirs[root] == nil:
		t.ver.Get()
		return "wait"
	}
	d := t.dirs[root]
	if d.entries.Get() == nil {
		if d.err.Get() != "" {
			return "err"
		}
		return "wait"
	}
	return "list"
}

func message(title, detail string) {
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Padding(24)).Children(func() {
		ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
		ui.Text(detail).Style(s.FontSize(12), s.TextColor(theme.Text3), s.TextAlign(s.Center), s.MaxLines(4))
	})
}

func (t *Tree) header() {
	ui.Row().Style(s.Height(30), s.NoShrink(true), s.Padding(0, 8, 4, 16), s.Gap(2), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
		ui.Text(func() string { return t.folderTitle() }).Style(s.FontSize(12), s.TextColor(theme.Text4), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).
			Tooltip(t.o.Root)
		b := ui.Row().Style(s.Height(24), s.Width(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Surface)))
		b.Label("Folder actions").Tooltip("Folder actions").Focusable().Role(ui.RoleButton).KeepFocus().Children(func() {
			ui.Text("⋯").Style(s.FontSize(15), s.TextColor(theme.Text3))
		})
		b.PopoverMenu(menu.Of(func(m *ui.Menu) {
			m.Item("New file").OnClick(func() { t.create(t.o.Root(), "", false) })
			m.Item("New folder").OnClick(func() { t.create(t.o.Root(), "", true) })
			m.Separator()
			m.Item("Close every folder").OnClick(t.closeAll)
		}))
	})
}

func (t *Tree) folderTitle() string {
	label := t.short(t.o.Root())
	if len([]rune(label)) <= 28 {
		return label
	}
	folder := path.Base(label)
	if folder == label {
		return label
	}
	return "…/" + folder
}

func (t *Tree) short(p string) string {
	if t.o.RootLabel != nil {
		if lbl := t.o.RootLabel(); lbl != "" {
			return lbl
		}
	}
	if t.o.Remote() {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if p == home {
			return "~"
		}
		if r, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
			return "~/" + filepath.ToSlash(r)
		}
	}
	return p
}

func (t *Tree) listView() {
	t.list = ui.List(t.items, item.key, t.row).RowHeight(rowH).Select(t.sel).OnActivate(t.activate).
		SelectionColor(s.Transparent).SelectionTextColor(s.Palette.Text)
	t.list.OnKey(t.key)
	if t.o.FocusOnOpen {
		t.list.Focus()
	}
	t.list.Label("Files and folders").RowLabel(func(it item) string { return it.Name }).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(0, 12, 16, 8))
}

func (t *Tree) icon(name string, dir, open, dark bool) *ui.SVG {
	id := fileicons.Name(name, dir, open)
	k := id
	if !dark {
		k += "_light"
	}
	if svg := t.icons[k]; svg != nil {
		return svg
	}
	svg, err := ui.ParseSVG(fileicons.SVG(id, dark))
	if err != nil {
		return nil
	}
	t.icons[k] = svg
	return svg
}

func (t *Tree) row(it item, _ ui.ListRow) {
	pad := float32(6 + 12*it.depth)
	r := ui.Row().Style(s.Height(rowH), s.Width(s.Fill), s.Padding(0, 8, 0, pad), s.Gap(5), s.Align(s.Center), s.Radius(6))
	switch {
	case it.err != "":
		r.Children(func() {
			ui.Text(it.err).Style(s.FontSize(12), s.TextColor(theme.Text4), s.SingleLine(true), s.MinWidth(0), s.PaddingLeft(28))
		})
		r.Tooltip(it.err)
		return
	case it.edit:
		t.nameRow(r, it)
		return
	}
	r.Tooltip(it.rel).ContextMenu(menu.Of(func(m *ui.Menu) { t.menu(m, it) }))
	r.Drag(FileDrag{Host: ui.Untrack(t.o.Host), Path: it.path, Name: it.Name, Dir: it.Dir})
	if it.Ignored {
		r.Style(s.Opacity(0.55))
	}
	key := it.key()
	r.Style(s.Background(func() s.Color {
		if t.sel.Get() == key || (!it.Dir && t.o.Shown() == it.path) {
			return theme.Sel()
		}
		return s.Transparent
	}))
	dark := func() bool { return ui.Current().Theme().Dark }
	name, dir, open := it.Name, it.Dir, it.open
	r.Children(func() {
		if dir {
			chev := "›"
			if open {
				chev = "⌄"
			}
			ui.Text(chev).Style(s.Width(9), s.FontSize(12), s.TextColor(theme.Text4), s.NoShrink(true), s.TextAlign(s.Center))
		} else {
			ui.Box().Style(s.Width(9), s.NoShrink(true))
		}
		ui.Image(func() ui.ImageSource { return t.icon(name, dir, open, dark()) }).Style(s.Width(16), s.Height(16), s.NoShrink(true))
		color, size := theme.Text, float32(13)
		if dir {
			color, size = theme.Text2, 12.5
		}
		ui.Text(name).Style(s.FontSize(size), s.TextColor(color), s.SingleLine(true), s.MinWidth(0))
	})
}

func (t *Tree) nameRow(r ui.Element, it item) {
	e := t.edit.Peek()
	if e == nil {
		return
	}
	dark := func() bool { return ui.Current().Theme().Dark }
	folder := e.op == opFolder || e.op == opRename && e.dirEnt
	r.Style(s.Background(theme.Sel))
	r.Children(func() {
		ui.Box().Style(s.Width(9), s.NoShrink(true))
		ui.Image(func() ui.ImageSource { return t.icon(strings.TrimSpace(e.name.Get()), folder, false, dark()) }).
			Style(s.Width(16), s.Height(16), s.NoShrink(true))
		label := "Name of the new file"
		switch e.op {
		case opFolder:
			label = "Name of the new folder"
		case opRename:
			label = "New name of " + it.Name
		}
		in := ui.TextInputBase(e.name).OnSubmit(t.commit)
		in.Label(label).AutoFocus().OnKey(func(k ui.KeyEvent) bool {
			if k.Key == ui.KeyEscape {
				t.cancel()
				return true
			}
			return false
		}).OnFocus(func(on bool) {
			if !on {
				t.commit()
			}
		})
		in.Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(theme.Text))
	})
}

func (t *Tree) activate(it item) {
	switch {
	case it.err != "" || it.edit:
	case it.Dir:
		t.toggle(it)
	case t.o.OnOpen != nil:
		t.o.OnOpen(it.path, true)
	}
}

func (t *Tree) toggle(it item) {
	if t.open[it.path] {
		delete(t.open, it.path)
	} else {
		t.open[it.path] = true
		if d := t.dirs[it.path]; d == nil || d.entries.Peek() == nil {
			t.fetch(it.path)
		}
	}
	t.ver.Set(t.ver.Peek() + 1)
}

func (t *Tree) closeAll() {
	clear(t.open)
	t.ver.Set(t.ver.Peek() + 1)
}

func (t *Tree) current() (item, int, bool) {
	k := t.sel.Peek()
	if k == "" || t.items == nil {
		return item{}, -1, false
	}
	for i, it := range t.items.Peek() {
		if it.key() == k {
			return it, i, true
		}
	}
	return item{}, -1, false
}

func (t *Tree) move(d int) {
	items := t.items.Peek()
	n := len(items)
	if n == 0 {
		return
	}
	_, i, ok := t.current()
	for range n {
		switch {
		case !ok:
			i, ok = 0, true
			if d < 0 {
				i = n - 1
			}
		default:
			i = min(max(i+d, 0), n-1)
		}
		if !items[i].edit && items[i].err == "" {
			break
		}
	}
	t.sel.Set(items[i].key())
	if t.list != nil {
		t.list.Reveal(i, 0, rowH)
	}
}

func (t *Tree) selectPath(p string) {
	for i, it := range t.items.Peek() {
		if it.path == p && !it.edit {
			t.sel.Set(it.key())
			if t.list != nil {
				t.list.Reveal(i, 0, rowH)
			}
			return
		}
	}
}

func (t *Tree) key(k ui.KeyEvent) bool {
	if t.edit.Peek() != nil {
		return false
	}
	if t.busy {
		t.held = append(t.held, k)
		return true
	}
	if q := t.ask.Peek(); q != nil {
		switch k.Key {
		case ui.KeyEnter:
			t.ask.Set(nil)
			q.run()
			return true
		case ui.KeyEscape:
			t.ask.Set(nil)
			return true
		}
		return false
	}
	shift := k.Mods&ui.Shift != 0
	plain := k.Mods&^ui.Shift == 0
	if !plain {
		return false
	}
	switch {
	case k.Key == ui.KeyM && !shift && t.o.CycleMachine != nil:
		t.o.CycleMachine()
		return true
	case k.Key == ui.KeyJ && !shift:
		t.move(1)
		return true
	case k.Key == ui.KeyK && !shift:
		t.move(-1)
		return true
	case k.Key == ui.KeyG && shift, k.Key == ui.KeyEnd && !shift:
		t.sel.Set("")
		t.move(-1)
		return true
	case k.Key == ui.KeyHome && !shift:
		t.sel.Set("")
		t.move(1)
		return true
	}
	it, _, ok := t.current()
	if !ok {
		return false
	}
	switch {
	case (k.Key == ui.KeyL || k.Key == ui.KeyRight) && !shift:
		if it.Dir && !it.open {
			t.toggle(it)
		}
	case (k.Key == ui.KeyH || k.Key == ui.KeyLeft) && !shift:
		if it.Dir && it.open {
			t.toggle(it)
		} else if it.parent != "" && it.parent != t.o.Root() {
			t.selectPath(it.parent)
		}
	case k.Key == ui.KeySpace && !shift:
		if it.Dir {
			t.toggle(it)
		} else if t.o.OnOpen != nil {
			t.o.OnOpen(it.path, false)
		}
	case k.Key == ui.KeyA && !shift:
		dir, rel := t.within(it)
		t.create(dir, rel, false)
	case k.Key == ui.KeyR && !shift:
		t.rename(it)
	case k.Key == ui.KeyD:
		t.askDelete(it, shift)
	case k.Key == ui.KeyY && shift:
		t.copyPath(it)
	case k.Key == ui.KeyO && !shift:
		t.openSystem(it)
	case k.Key == ui.KeyI && shift:
		if t.o.OnInsert == nil {
			return false
		}
		t.o.OnInsert(it.path)
	default:
		return false
	}
	return true
}

func (t *Tree) within(it item) (dir, rel string) {
	if it.Dir {
		return it.path, it.rel
	}
	return it.parent, path.Dir(it.rel)
}

func (t *Tree) menu(m *ui.Menu, it item) {
	dir, rel := t.within(it)
	m.Item("New file").OnClick(func() { t.create(dir, rel, false) })
	m.Item("New folder").OnClick(func() { t.create(dir, rel, true) })
	m.Separator()
	m.Item("Rename").OnClick(func() { t.rename(it) })
	del := "Move to trash"
	if t.o.Remote() {
		del = "Delete"
	}
	m.Item(del).Danger().OnClick(func() { t.askDelete(it, false) })
	m.Separator()
	m.Item("Copy path").OnClick(func() { t.copyPath(it) })
	if !t.o.Remote() {
		m.Item("Open with the system").OnClick(func() { t.openSystem(it) })
	}
	if t.o.OnInsert != nil {
		m.Item("Type the path in the terminal").OnClick(func() { t.o.OnInsert(it.path) })
	}
}

func (t *Tree) create(dir, rel string, folder bool) {
	op := opFile
	if folder {
		op = opFolder
	}
	if rel == "." {
		rel = ""
	}
	t.note.Set("")
	t.edit.Set(&nameEdit{op: op, dir: dir, rel: rel, name: ui.NewSignal("")})
	if dir != t.o.Root() && !t.open[dir] {
		t.open[dir] = true
		if d := t.dirs[dir]; d == nil || d.entries.Peek() == nil {
			t.fetch(dir)
		}
		t.ver.Set(t.ver.Peek() + 1)
	}
}

func (t *Tree) rename(it item) {
	t.note.Set("")
	t.edit.Set(&nameEdit{op: opRename, dir: it.parent, rel: path.Dir(it.rel), path: it.path, oldRel: it.rel, dirEnt: it.Dir,
		name: ui.NewSignal(it.Name)})
}

func (t *Tree) cancel() {
	if e := t.edit.Peek(); e != nil {
		e.done = true
	}
	t.edit.Set(nil)
	t.refocus()
}

func (t *Tree) refocus() {
	if t.list != nil {
		t.list.Focus()
	}
}

func (t *Tree) commit() {
	e := t.edit.Peek()
	if e == nil || e.done {
		return
	}
	e.done = true
	t.edit.Set(nil)
	t.refocus()
	name := strings.TrimSpace(e.name.Peek())
	if name == "" || e.op == opRename && name == path.Base(e.oldRel) {
		return
	}
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' })
	bad := len(parts) == 0 || e.op == opRename && len(parts) > 1
	for _, p := range parts {
		bad = bad || p == "." || p == ".."
	}
	if bad {
		t.note.Set("\"" + name + "\" is not a valid name.")
		return
	}
	to := e.dir
	for _, p := range parts {
		to = join(to, p)
	}
	fs, c := t.o.FS, t.c
	t.busy = true
	go func() {
		var err error
		if e.op == opRename {
			err = fs.Call("fs.rename", proto.FSRenameParams{From: e.path, To: to}, nil)
		} else {
			err = fs.Call("fs.create", proto.FSCreateParams{Path: to, Dir: e.op == opFolder}, nil)
		}
		c.Post(func() {
			if err != nil {
				if e.op == opRename {
					t.note.Set("guios could not rename " + path.Base(e.oldRel) + ": " + err.Error())
				} else {
					t.note.Set("guios could not make " + name + ": " + err.Error())
				}
				t.drop()
				return
			}
			if e.op == opRename && t.open[e.path] {
				delete(t.open, e.path)
				t.open[to] = true
			}
			if e.op == opFolder {
				t.open[to] = true
			}
			for d := path.Dir(to); ; d = path.Dir(d) {
				if d == e.dir || d == "." || d == "/" {
					break
				}
				t.open[d] = true
			}
			t.reread()
			t.ver.Set(t.ver.Peek() + 1)
			t.after(func() {
				t.selectPath(to)
				if e.op == opFile && t.o.OnOpen != nil {
					t.o.OnOpen(to, false)
				}
				t.release()
			})
		})
	}()
}

func (t *Tree) release() {
	keys := t.held
	t.busy, t.held = false, nil
	for i, k := range keys {
		if t.busy {
			t.held = append(t.held, keys[i:]...)
			return
		}
		t.key(k)
	}
}

func (t *Tree) drop() { t.busy, t.held = false, nil }

func (t *Tree) after(fn func()) {
	n := 0
	var try func()
	try = func() {
		n++
		for _, d := range t.dirs {
			if d.busy && n < 40 {
				t.c.After(25*time.Millisecond, try)
				return
			}
		}
		fn()
	}
	t.c.After(25*time.Millisecond, try)
}

func (t *Tree) askDelete(it item, forever bool) {
	what := "file"
	if it.Dir {
		what = "folder"
	}
	q := &question{title: "Move the " + what + " " + it.Name + " to the trash?", action: "Move to trash"}
	if forever || t.o.Remote() {
		q.title, q.action = "Delete the "+what+" "+it.Name+" for good?", "Delete"
	}
	fs, c := t.o.FS, t.c
	trash := !forever && !t.o.Remote()
	q.run = func() {
		next := ""
		if items := t.items.Peek(); len(items) > 0 {
			_, i, _ := t.current()
			for j := i + 1; j < len(items); j++ {
				if !strings.HasPrefix(items[j].path, it.path+"/") && items[j].err == "" && !items[j].edit {
					next = items[j].key()
					break
				}
			}
			if next == "" && i > 0 {
				next = items[i-1].key()
			}
		}
		t.refocus()
		t.busy = true
		go func() {
			var err error
			if trash {
				err = mygo.Shell.TrashItem(it.path)
			} else {
				err = fs.Call("fs.delete", proto.FSDeleteParams{Path: it.path}, nil)
			}
			c.Post(func() {
				if err != nil {
					t.note.Set("guios could not delete " + it.Name + ": " + err.Error())
					t.drop()
					return
				}
				delete(t.open, it.path)
				if t.sel.Peek() == it.key() {
					t.sel.Set(next)
				}
				t.reread()
				t.release()
			})
		}()
	}
	t.note.Set("")
	t.ask.Set(q)
}

func (t *Tree) askBar() {
	q := t.ask.Peek()
	if q == nil {
		return
	}
	ui.Column().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(10, 14), s.Gap(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(theme.Line2), s.Background(theme.Pane)).Children(func() {
		ui.Text(q.title).Style(s.FontSize(13), s.TextColor(theme.Text), s.MaxLines(3))
		ui.Row().Style(s.Gap(6), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
			b := ui.Row().Style(s.Height(26), s.Padding(0, 10), s.Radius(6), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Background(theme.Fill))
			b.Label("Cancel").Tooltip("Cancel (Esc)").Focusable().Role(ui.RoleButton).OnClick(func() { t.ask.Set(nil); t.refocus() }).Children(func() {
				ui.Text("Cancel").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
			})
			d := ui.Row().Style(s.Height(26), s.Padding(0, 10), s.Radius(6), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Background(s.Palette.Danger))
			d.Label(q.action).Tooltip(q.action + " (Enter)").Focusable().Role(ui.RoleButton).OnClick(func() { t.ask.Set(nil); q.run() }).Children(func() {
				ui.Text(q.action).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Base))
			})
		})
	})
}

func (t *Tree) copyPath(it item) {
	t.c.Clipboard().SetText(it.path)
	t.note.Set("Copied the path of " + it.Name + ".")
}

func (t *Tree) openSystem(it item) {
	if t.o.Remote() {
		t.note.Set("You can open only files on this machine with the system app. Copy the file here first.")
		return
	}
	if err := mygo.Shell.OpenPath(it.path); err != nil {
		t.note.Set("guios could not open " + it.Name + ": " + err.Error())
	}
}
