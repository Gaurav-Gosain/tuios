package main

import (
	"bytes"
	"path"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/mygo/ui/editor"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type filesState struct {
	dirs          map[string]*dirList
	open          map[string]bool
	places        map[string]*ui.ListState
	gen           int
	shown, showed bool
	edit          *nameEdit
	cursor        string
	at            *fileItem
	atSession     string
}

type dirList struct {
	entries []proto.FSEntry
	err     string
	busy    bool
	stamp   string
	gen     int
	fetched time.Time
}

type fileItem struct {
	proto.FSEntry
	path      string
	rel       string
	parent    string
	parentRel string
	depth     int
	open      bool
	err       string
	edit      bool
}

type fileView struct {
	pane                string
	path                string
	rel                 string
	st                  *editor.State
	hash                string
	edits               edited
	err                 string
	gone, large, binary bool
	busy                bool
	stamp               string
	fetched             time.Time
	look                *fileLook
}

const maxView = editMax

func filesKey(h *host, p string) string { return h.name + "\x00" + p }

func (a *App) filesRoot(s *proto.Session) (*proto.Pane, string) {
	p := withGit(s, s.PaneByID(a.focusOf(s)))
	switch {
	case p == nil:
		return nil, ""
	case p.Git != nil:
		return p, p.Git.Root
	case p.ProcessDir != "":
		return p, p.ProcessDir
	}
	return p, p.Dir
}

func (a *App) filesSide(c *ui.Context, pal *palette, s *proto.Session) {
	fs := &a.side.files
	if !fs.showed {
		fs.gen++
	}
	fs.shown, fs.showed = true, true
	p, root := a.filesRoot(s)
	if root == "" {
		a.sideEmpty(c, pal, folderIcon, locales.FilesNoFolder(), locales.FilesNoFolderDetail())
		return
	}
	h := a.hostOf(p.ID)
	if fs.dirs == nil || len(fs.dirs) > 2000 {
		fs.dirs = map[string]*dirList{}
	}
	if fs.open == nil {
		fs.open = map[string]bool{}
	}
	stamp := gitStamp(p.Git)
	working := sessionWorking(s)
	if working {
		c.After(5 * time.Second)
	}
	asking := 0
	for _, l := range fs.dirs {
		if l.busy {
			asking++
		}
	}
	list := func(dir string) *dirList {
		l := fs.dirs[filesKey(h, dir)]
		stale := l == nil || !l.busy && (l.stamp != stamp || l.gen != fs.gen || working && time.Since(l.fetched) > 5*time.Second)
		if stale && asking < 4 && h.cl != nil {
			asking++
			l = a.fetchDir(h, dir, p.Git != nil, stamp)
		}
		return l
	}
	var items []fileItem
	var walk func(dir, rel string, depth int)
	walk = func(dir, rel string, depth int) {
		l := list(dir)
		if l == nil || l.entries == nil && l.err == "" {
			return
		}
		if l.err != "" && l.entries == nil {
			items = append(items, fileItem{path: dir, rel: rel + "/!", depth: depth, err: l.err})
			return
		}
		if e := fs.edit; e != nil && e.op != editRename && e.host == h.name && e.dir == dir {
			items = append(items, fileItem{FSEntry: proto.FSEntry{Dir: e.op == editNewFolder}, rel: rel + "/+", parent: dir, parentRel: rel, depth: depth, edit: true})
		}
		for _, e := range l.entries {
			if e.Dir && e.Name == ".git" {
				continue
			}
			it := fileItem{FSEntry: e, path: h.joinPath(dir, e.Name), rel: path.Join(rel, e.Name), parent: dir, parentRel: rel, depth: depth}
			it.open = e.Dir && fs.open[filesKey(h, it.path)]
			it.edit = fs.edit != nil && fs.edit.op == editRename && fs.edit.host == h.name && fs.edit.path == it.path
			items = append(items, it)
			if it.open {
				walk(it.path, it.rel, depth+1)
			}
		}
	}
	walk(root, "", 0)

	ui.Row(c.Key("root")).Height(28).Shrink(0).Padding(0, 10, 6, 16).Gap(0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, h.shortDir(root)).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0).Grow(1).Tooltip(root)
		iconButton(c, "new-file", newFileIcon, locales.FilesNewFile(), pal, func() { a.startCreate(s, p.ID, root, "", false) })
		iconButton(c, "new-folder", newFolderIcon, locales.FilesNewFolder(), pal, func() { a.startCreate(s, p.ID, root, "", true) })
		iconButton(c, "fold-folders", collapseIcon, locales.FilesCollapseFolders(), pal, func() {
			prefix := filesKey(h, root)
			for k := range fs.open {
				if strings.HasPrefix(k, prefix) {
					delete(fs.open, k)
				}
			}
		})
	})
	if l := fs.dirs[filesKey(h, root)]; l == nil || l.entries == nil {
		switch {
		case l != nil && l.err != "" && !l.busy:
			a.sideMessage(c, pal, locales.FilesCantReadFolder(), l.err)
		case h.cl != nil:
			ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
		}
		return
	}

	if fs.places == nil {
		fs.places = map[string]*ui.ListState{}
	}
	ls := fs.places[filesKey(h, root)]
	if ls == nil {
		ls = &ui.ListState{}
		fs.places[filesKey(h, root)] = ls
	}
	ls.Key = func(i int) any { return treeKey{items[i].rel, items[i].Dir} }
	var shown string
	if v := a.viewOf(s); v != nil && v.kind == sideFiles && v.file != nil {
		shown = v.file.path
	}
	sid, pid := s.ID, p.ID
	open := func(it fileItem, focus bool) {
		s := a.session(sid)
		if s == nil {
			return
		}
		v := a.side.views[sid]
		if v != nil && v.file != nil && v.file.path == it.path {
			a.openView(s, sideFiles, nil)
			if focus {
				a.focusViewer()
			}
			return
		}
		var ts []editTarget
		if v != nil && v.file != nil {
			if t := a.fileTarget(v.file); t.dirty() {
				ts = append(ts, t)
			}
		}
		a.askToSave(ts, func() {
			if s := a.session(sid); s != nil {
				a.openView(s, sideFiles, &fileView{pane: pid, path: it.path, rel: it.rel})
				if focus {
					a.focusViewer()
				}
			}
		})
	}
	tree := ui.Column(c.Key("tree-keys")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Focusable().Bind(a.paneRef("files-tree"))
	focused := tree.FocusWithin()
	cur := -1
	for i := range items {
		if items[i].path == fs.cursor && !items[i].edit && items[i].err == "" {
			cur = i
		}
	}
	tree.Children(func() {
		ui.List(c.Key("files"), ls, len(items), func(i int) {
			it := items[i]
			var row ui.Element
			switch {
			case it.edit:
				a.nameRow(c, pal, it)
				return
			case it.err != "":
				ui.Text(c, it.err).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").Padding(4, 8, 4, 6+12*float32(it.depth)+28).Tooltip(it.err)
				return
			case it.Dir:
				key := filesKey(h, it.path)
				row = a.treeFolder(c, pal, it.Name, it.rel, it.depth, it.open, it.Ignored, func() {
					fs.cursor = it.path
					if it.open {
						delete(fs.open, key)
					} else {
						fs.open[key] = true
					}
				})
			default:
				row = a.treeEntry(c, pal, it, it.path == shown, func() {
					fs.cursor = it.path
					open(it, true)
				})
			}
			if focused && i == cur {
				row.Border(1, pal.accent.Alpha(0.75))
			}
			row.ContextMenu(func(m *ui.Menu) { a.entryMenu(m, s, pid, it) })
		}).Grow(1).MinHeight(0).Padding(0, 10, 16, 10)
	})
	if tree.Pressed() {
		a.paneRef("files-tree").Focus()
	}
	a.treeKeys(tree, ls, s, items, cur, shown, open)
}

func (a *App) treeKeys(tree ui.Element, ls *ui.ListState, s *proto.Session, items []fileItem, cur int, shown string, open func(fileItem, bool)) {
	fs := &a.side.files
	h := a.hostOf(s.ID)
	move := func(d int) {
		n := len(items)
		if n == 0 {
			return
		}
		i := cur
		for k := 0; k < n; k++ {
			if i < 0 {
				i = 0
				if d < 0 {
					i = n - 1
				}
			} else {
				i = min(max(i+d, 0), n-1)
			}
			if !items[i].edit && items[i].err == "" {
				break
			}
		}
		it := items[i]
		fs.cursor = it.path
		ls.ScrollIntoView(i)
		if v := a.viewOf(s); v != nil && v.kind == sideFiles && v.file != nil && !it.Dir && it.path != shown {
			if t := a.fileTarget(v.file); !t.dirty() {
				open(it, false)
			}
		}
	}
	if tree.Shortcut(0, ui.KeyJ) || tree.Shortcut(0, ui.KeyDown) {
		move(1)
	}
	if tree.Shortcut(0, ui.KeyK) || tree.Shortcut(0, ui.KeyUp) {
		move(-1)
	}
	if tree.Shortcut(0, ui.KeyHome) {
		fs.cursor = ""
		move(1)
	}
	if tree.Shortcut(ui.Shift, ui.KeyG) || tree.Shortcut(0, ui.KeyEnd) {
		fs.cursor = ""
		move(-1)
	}
	if cur < 0 {
		return
	}
	it := items[cur]
	fs.at, fs.atSession = &it, s.ID
	key := filesKey(h, it.path)
	a.fileRowTreeKeys(tree, s, it)
	switch {
	case tree.Shortcut(0, ui.KeyL) || tree.Shortcut(0, ui.KeyRight):
		if it.Dir {
			fs.open[key] = true
		}
	case tree.Shortcut(0, ui.KeyH) || tree.Shortcut(0, ui.KeyLeft):
		if it.Dir && it.open {
			delete(fs.open, key)
		} else if it.parent != "" {
			fs.cursor = it.parent
		}
	case a.viewHit(tree, config.TableSidebarFiles, "file_quick_look", keyChord{0, ui.KeySpace}):
		v := a.viewOf(s)
		switch {
		case it.Dir:
			if it.open {
				delete(fs.open, key)
			} else {
				fs.open[key] = true
			}
		case v != nil && v.kind == sideFiles && v.file != nil && v.file.path == it.path:
			a.closeView(s)
		default:
			quick := v == nil || v.kind != sideFiles
			open(it, false)
			if v := a.viewOf(s); v != nil && quick {
				v.full = true
			}
		}
	case a.viewHit(tree, config.TableSidebarFiles, "file_open", keyChord{0, ui.KeyEnter}):
		if it.Dir {
			if it.open {
				delete(fs.open, key)
			} else {
				fs.open[key] = true
			}
		} else {
			open(it, true)
		}
	}
	v := a.viewOf(s)
	if v == nil || v.kind != sideFiles || v.file == nil {
		return
	}
	l := v.file.look
	if tree.Shortcut(0, ui.KeyTab) {
		a.focusViewer()
	}
	if tree.Shortcut(0, ui.KeyEscape) {
		a.closeView(s)
	}
	if l == nil || !l.detected {
		return
	}
	if a.viewHit(tree, config.TableQuickLook, "seek_down", keyChord{ui.Shift, ui.KeyJ}, keyChord{ui.Shift, ui.KeyDown}) {
		a.lookSeek(l, 1)
	}
	if a.viewHit(tree, config.TableQuickLook, "seek_up", keyChord{ui.Shift, ui.KeyK}, keyChord{ui.Shift, ui.KeyUp}) {
		a.lookSeek(l, -1)
	}
	if a.viewHit(tree, config.TableQuickLook, "half_down", keyChord{ui.Ctrl, ui.KeyD}, keyChord{0, ui.KeyPageDown}) {
		a.lookHalf(l, 1)
	}
	if a.viewHit(tree, config.TableQuickLook, "half_up", keyChord{ui.Ctrl, ui.KeyU}, keyChord{0, ui.KeyPageUp}) {
		a.lookHalf(l, -1)
	}
	if a.viewHit(tree, config.TableQuickLook, "full_size", keyChord{0, ui.KeyF}) {
		v.full = !v.full
	}
	if a.viewHit(tree, config.TableQuickLook, "next_view", keyChord{0, ui.KeyV}) {
		a.setView(l, l.view+1)
	}
	if a.viewHit(tree, config.TableQuickLook, "filmstrip", keyChord{0, ui.KeyT}) && l.film != nil {
		l.film.strip = !l.film.strip
		if l.film.strip {
			a.readStrip(l)
		}
	}
}

func (a *App) treeEntry(c *ui.Context, pal *palette, it fileItem, current bool, open func()) ui.Element {
	row := treeRow(c, pal, it.depth, current).Tooltip(it.rel)
	if it.Ignored {
		row.Opacity(0.55)
	}
	if row.Clicked() {
		open()
	}
	row.Children(func() {
		ui.Box(c).Size(9, 9).Shrink(0)
		fileIconImage(c, pal, it.Name, false, false)
		ui.Text(c, it.Name).FontSize(fsBody).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0)
	})
	return row
}

func (a *App) fetchDir(h *host, dir string, ignored bool, stamp string) *dirList {
	fs := &a.side.files
	key := filesKey(h, dir)
	l := fs.dirs[key]
	if l == nil {
		l = &dirList{}
		fs.dirs[key] = l
	}
	l.busy = true
	gen, cl := fs.gen, h.cl
	go func() {
		var res proto.FSList
		err := cl.Call("fs.list", proto.FSListParams{Dir: dir, Hidden: true, Ignored: ignored}, &res)
		a.update(func() {
			l.busy, l.fetched, l.stamp, l.gen = false, time.Now(), stamp, gen
			if err != nil {
				l.err = err.Error()
				return
			}
			l.entries, l.err = res.Entries, ""
		})
	}()
	return l
}

func (a *App) fileViewer(c *ui.Context, pal *palette, s *proto.Session, fv *fileView, width float32) {
	h := a.hostOf(fv.pane)
	editing := fv.st != nil && (fv.st.Buffer.Modified() || fv.edits.saving)
	if old := fv.look; !h.remote() && (old == nil || old.changed && !editing) {
		fv.look = a.openLook(fv.path)
		fv.fetched = time.Time{}
		if old != nil {
			fv.look.view = old.view
			keepPlace(old, fv.look)
			old.close()
		}
	}
	l := fv.look
	if l != nil {
		l.viewPx = min(max(int(width*2), 1024), firstPx)
	}
	stamp := ""
	if p := withGit(s, s.PaneByID(fv.pane)); p != nil {
		stamp = gitStamp(p.Git)
	}
	working := sessionWorking(s)
	if working {
		c.After(3 * time.Second)
	}
	dir, name := path.Split(fv.rel)
	a.viewerHeader(c, pal, s, fileIcon, name, editing, func() {
		if dir = strings.TrimSuffix(dir, "/"); dir != "" {
			ui.Text(c, dir).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").Shrink(2).MinWidth(0).Tooltip(fv.path)
		}
	}, func() {
		if v := a.viewOf(s); v != nil {
			full, ic := locales.LookFillWindow(), zoomIcon
			if v.full {
				full, ic = locales.LookBesidePanes(), unzoomIcon
			}
			iconButton(c, "full", ic, full, pal, func() { v.full = !v.full })
		}
		if !h.remote() && !fv.gone {
			full := fv.path
			iconButton(c, "open", openFileIcon, locales.ChangesOpenFile(), pal, func() { a.openPath(full) })
		}
	})
	a.lookBar(c, pal, fv, width)
	text := l == nil || l.wantsText()
	a.refreshFile(fv, h, stamp, working, editing)
	if l != nil && !text {
		a.lookBody(c, pal, fv)
		return
	}
	switch {
	case fv.gone:
		a.sideMessage(c, pal, locales.FilesGone(), fv.rel)
	case fv.large:
		a.sideMessage(c, pal, locales.ChangesTooLarge(), "")
	case fv.binary:
		a.sideMessage(c, pal, locales.ChangesBinary(), "")
	case fv.st == nil && fv.err != "":
		a.sideMessage(c, pal, locales.FilesCantReadFile(), fv.err)
	case fv.st == nil:
		ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
	default:
		fv.st.Font = ui.Font{Family: a.termFamily(), Size: max(a.set.FontSize-1, 10)}
		fv.st.Theme = a.codeTheme(c, pal)
		fv.st.NoScrollPastEnd = true
		editor.View(c.Key("text-"+fv.path), fv.st).Grow(1).FillWidth().MinHeight(0)
	}
}

func (a *App) refreshFile(fv *fileView, h *host, stamp string, working, editing bool) {
	stale := func(last time.Time, previous string) bool {
		return last.IsZero() || previous != stamp || working && time.Since(last) > 3*time.Second
	}
	if l := fv.look; l != nil && !l.wantsText() {
		if l.detected && stale(l.checked, l.stamp) {
			l.checked, l.stamp = time.Now(), stamp
			a.checkLook(fv)
		}
		return
	}
	if fv.busy || editing || !stale(fv.fetched, fv.stamp) {
		return
	}
	if h.cl == nil {
		fv.err = locales.StatusDisconnected()
		return
	}
	a.loadFile(h.cl, fv, stamp)
}

func (a *App) loadFile(cl *client.Client, fv *fileView, stamp string) {
	fv.busy = true
	look := fv.look
	go func() {
		var st proto.FSStat
		var data []byte
		err := cl.Call("fs.stat", proto.FSStatParams{Path: fv.path}, &st)
		if err == nil && st.Exists && !st.Dir && st.Size <= maxView {
			var r proto.FSRead
			err = cl.Call("fs.read", proto.FSReadParams{Path: fv.path, Max: maxView}, &r)
			data = r.Data
		}
		a.update(func() {
			fv.busy = false
			if look != fv.look {
				return
			}
			fv.fetched, fv.stamp = time.Now(), stamp
			if err != nil {
				fv.err = err.Error()
				return
			}
			fv.err = ""
			fv.gone = !st.Exists || st.Dir
			fv.large = !fv.gone && st.Size > maxView
			fv.binary = !fv.gone && !fv.large && isBinary(data)
			if fv.gone || fv.large || fv.binary {
				return
			}
			if fv.st != nil && (fv.st.Buffer.Modified() || fv.edits.saving) {
				return
			}
			a.showFile(fv, data)
			if fv.look != nil {
				fv.look.mark("text shown")
			}
		})
	}()
}

func (a *App) showFile(fv *fileView, data []byte) {
	first := fv.st == nil
	fv.hash = git.Hash(data)
	showFileText(fv, string(data))
	if first {
		a.restoreEdit(sideFiles, a.hostOf(fv.pane), fv.path, fv.st.Buffer, &fv.hash)
	}
}

func showFileText(fv *fileView, text string) {
	if fv.st == nil {
		buf := editor.NewBuffer(text)
		buf.SetLanguage(editor.LanguageFor(path.Base(fv.rel)))
		fv.st = &editor.State{Buffer: buf}
		return
	}
	replaceText(fv.st.Buffer, text)
	fv.st.Buffer.MarkSaved()
}

func isBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0
}
