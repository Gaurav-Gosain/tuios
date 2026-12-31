package phone

import (
	"cmp"
	"context"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// Files is the files of the machines and of this device, as the screens use
// them. A files.Store has the first part. Calls can block.
type Files interface {
	Open(machine, dir string, offset int, hidden bool) (files.Folder, error)
	Find(machine, dir, what, query string, hidden bool) (files.Found, error)
	View(machine, file string, page, maxPx int) (files.View, error)
	Text(machine, file string, offset int64) (text string, next int64, err error)
	Diff(machine, file string) (git, diff string, err error)
	Bytes(ctx context.Context, machine, file string, most int64) ([]byte, error)
	Part(ctx context.Context, machine, file string, offset int64, length int) (part []byte, size int64, err error)
	Has(machine, file string) bool
	MakeFolder(machine, dir, name string) (string, error)
	Receive(machine string) (string, error)
	Rename(machine, file, name string) error
	Trash(machine string, paths ...string) ([]files.Trashed, error)
	Untrash(machine string, list []files.Trashed) error

	Get(machine, file string, p files.Purpose) (files.Copy, error)
	Between(from, file, to, dir string) (files.Copy, error)
	Put(machine, dir string, list []files.Taken) ([]files.Copy, error)
	Give(a files.Agent, say string, list []files.Taken) ([]files.Copy, error)
	Hand(a files.Agent, say, from, file string, size int64) (files.Copy, error)
	Elsewhere(id, machine, dir string) error
	Given(group string) (a files.Agent, paths []string, ready bool)
	MarkTaken(idOrGroup string)
	MarkTried(group string)
	Copies() []files.Copy
	Drop(list []files.Taken)
	// Keep moves files to where they stay until their message is sent, KeepOnly
	// removes the kept files that are not in paths, and Local is the full path
	// of one. Carry copies the files of the message group to the machine of its
	// agent, and Carried ends that and removes the files from this device.
	Keep(list []files.Taken) ([]files.Taken, error)
	KeepOnly(paths []string)
	Local(p string) string
	Carry(a files.Agent, group string, list []files.Taken) error
	Carried(group string, list []files.Taken)
	Pause(id string) error
	Resume(id string) error
	Cancel(id string) error
	Answer(id, choice string) error
	Clear(id string)

	// PickFiles and TakePhoto ask the person for files of this device. They
	// return nothing when the person closes the picker.
	PickFiles() ([]files.Taken, error)
	TakePhoto() ([]files.Taken, error)
	// Save asks the person where this device keeps the copy. It reports
	// whether they chose a place.
	Save(c files.Copy) (bool, error)
	// Share gives the copy to another app.
	Share(c files.Copy) error
	// OpenWith shows the copy in the viewer of the system or in another app.
	OpenWith(c files.Copy) error
}

const (
	rowHeight  = 64
	mostRows   = 5000
	typingRest = 250 * time.Millisecond
	askWait    = 2 * time.Minute
	askEvery   = 3 * time.Second
)

func (a *App) openFiles(machine, dir string) {
	if !dc.WholePath(dir) && !strings.HasPrefix(dir, "~/") {
		dir = ""
	}
	a.Open(Route{Kind: routeFiles, Machine: machine, Label: dir, Title: folderName(dir)}, false)
}

func folderName(dir string) string {
	if dir == "" {
		return "Home folder"
	}
	return path.Base(dir)
}

type fileRow struct {
	Path, Name, Line, Git string
	Folder, HasPath       bool
	Size, Modified        int64
}

func (r fileRow) icon() string {
	if r.Folder {
		return "folder"
	}
	switch strings.ToLower(path.Ext(r.Name)) {
	case ".go", ".py", ".js", ".ts", ".rs", ".sh", ".tsx", ".jsx", ".swift", ".rb", ".c", ".cpp":
		return "terminal"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".heic", ".avif", ".apng", ".jfif":
		return "image"
	}
	return "file-text"
}

func gitWord(git string) (string, s.Color) {
	switch git {
	case "":
		return "", tone.Text3
	case "added", "untracked":
		return "New", tone.Ok
	case "deleted":
		return "Removed", tone.Err
	}
	return "Changed", tone.Text2
}

type listing struct {
	Dir, Home string
	Rows      []fileRow
	Access    files.Access
	Known     bool
	Note      string
	Problem   files.Problem
}

func (a *App) rowOf(e files.Entry, below bool) fileRow {
	r := fileRow{Path: e.Path, Name: e.Name, Git: e.Git, Folder: e.Folder(), Size: e.Size, Modified: e.MTime}
	var parts []string
	if dir := path.Dir(e.Rel); below && e.Rel != "" && dir != "." {
		r.HasPath = true
		parts = append(parts, dir)
	} else if !r.Folder && e.Git != "deleted" {
		parts = append(parts, sizeWords(e.Size))
	}
	if e.MTime > 0 && (e.Git == "" || len(parts) == 0 || !below) {
		parts = append(parts, whenWords(a.workerNow(), time.UnixMilli(e.MTime)))
	}
	r.Line = strings.Join(parts, ", ")
	return r
}

type listAsk struct {
	What, Query string
	Hidden      bool
	Again       int
}

func (a *App) readList(ctx context.Context, machine, dir string, q listAsk) listing {
	if q.What == "" {
		return a.readFolder(ctx, machine, dir, q.Hidden)
	}
	var l listing
	if q.What == files.ByName {
		if strings.TrimSpace(q.Query) == "" {
			return l
		}
		if !a.waitFor(ctx, typingRest) {
			return l
		}
	}
	f, err := a.Hooks.Files.Find(machine, dir, q.What, q.Query, q.Hidden)
	if err != nil {
		l.Problem = a.explain(machine, err)
		return l
	}
	l.Dir = f.Dir
	for _, e := range f.Entries {
		l.Rows = append(l.Rows, a.rowOf(e, true))
	}
	switch {
	case f.OneFolder:
		l.Note = "This list has only this folder. Update tuios on " + machine + " to look in the folders below it."
	case f.Capped:
		l.Note = "This folder is big. More files can match."
	}
	switch {
	case len(l.Rows) > 0:
	case q.What == files.ByName:
		l.Problem.Text = "No file has this name here. Try fewer letters."
	case q.What == files.Recent:
		l.Problem.Text = "No files here."
	case !f.Git:
		l.Problem.Text = "This folder is not in a git repository, so tuios does not know what changed."
	default:
		l.Problem.Text = "Nothing changed since the last commit."
	}
	return l
}

func (a *App) explain(machine string, err error) files.Problem {
	if m := a.B.Snapshot().machine(machine); m != nil && !m.Up() {
		return files.Problem{Text: machine + " does not answer. This page opens when it is back."}
	}
	return files.Explain(machine, err)
}

func (a *App) readFolder(ctx context.Context, machine, dir string, hidden bool) listing {
	var l listing
	for at := 0; ctx.Err() == nil; {
		f, err := a.Hooks.Files.Open(machine, dir, at, hidden)
		if err != nil {
			if l.Problem = a.explain(machine, err); dc.VerbErrCode(err) == session.ErrVerbNoFile {
				l.Problem.Text = "This folder is not on " + machine + ". Make it there, or open another folder."
			}
			return l
		}
		l.Dir, l.Home = f.Dir, f.Home
		if f.Access != nil {
			l.Access, l.Known = *f.Access, true
		}
		for _, e := range f.Entries {
			l.Rows = append(l.Rows, a.rowOf(e, false))
		}
		if f.Denied > 0 {
			l.Note = machine + " keeps " + countOf(f.Denied, "name", "names") + " here from this device."
		}
		if f.Next <= at || len(l.Rows) >= mostRows {
			if f.Next > at || f.Capped {
				l.Note = "This list has the first " + strconv.Itoa(len(l.Rows)) + " names. Use the search for the others."
			}
			break
		}
		at = f.Next
	}
	if len(l.Rows) == 0 {
		l.Problem.Text = "This folder is empty."
	}
	return l
}

func (a *App) noFiles(r Route) {
	a.sub(fixed(cmp.Or(r.Title, "Files")), func() {
		txt("Files did not start on this device. Close the app and open it again.", font.Body, tone.Text2).Style(s.PaddingTop(24))
	})
}

func (a *App) filesPage(r Route) {
	if a.Hooks.Files == nil {
		a.noFiles(r)
		return
	}
	if r.Machine == "" {
		a.placesPage()
		return
	}
	if r.Label == "" && r.Session != "" {
		a.projectFiles(r)
		return
	}
	a.folderAt(r)
}

func (a *App) folderAt(r Route) {
	first := listAsk{}
	if r.N == findIn {
		first.What = files.ByName
	}
	p := &folderPage{a: a, r: r, find: r.N == findIn, ask: ui.NewSignal(first), sel: ui.NewSignal(fileRow{}), asked: ui.NewSignal(""), place: ui.NewSignal(filePlace{})}
	p.view()
}

// ProjectFolder is the folder that a session works in now: of the pane window,
// or of the pane in use. It asks the machine, because the shell may have gone
// to another folder since the last list.
func (a *App) ProjectFolder(machine, session, window string) (string, error) {
	ws, err := a.B.Windows(machine, session)
	if err != nil {
		return "", err
	}
	best, at := "", 0
	for _, w := range ws {
		rank := 1
		switch {
		case w.Host != "" || !dc.WholePath(w.Cwd):
			continue
		case window != "" && w.ID == window:
			rank = 4
		case w.Focused:
			rank = 3
		case !w.Scratch && !w.Popup && w.Rail == "":
			rank = 2
		}
		if rank > at {
			best, at = w.Cwd, rank
		}
	}
	if best != "" {
		return best, nil
	}
	if m := a.B.Snapshot().machine(machine); m != nil {
		for _, ss := range m.State.Sessions {
			if dir := ss.Folder(); dir != "" && ss.Name == session {
				return dir, nil
			}
		}
	}
	var info struct {
		Dir string `json:"start_dir"`
	}
	if err := a.B.Call(machine, "session-info", map[string]any{"session": session}, &info); err != nil {
		return "", err
	}
	if !dc.WholePath(info.Dir) {
		return "", nil
	}
	return info.Dir, nil
}

func (a *App) projectFiles(r Route) {
	type found struct {
		dir     string
		problem files.Problem
		ok      bool
	}
	again := ui.NewSignal(0)
	got := ui.NewAsync(again.Get, func(context.Context, int) (found, error) {
		dir, err := a.ProjectFolder(r.Machine, r.Session, r.Window)
		if err != nil {
			return found{problem: a.explain(r.Machine, err)}, nil
		}
		return found{dir: dir, ok: true}, nil
	})
	a.eachLink(r.Machine, func() {
		if !got.Peek().ok {
			again.Update(func(n int) int { return n + 1 })
		}
	})
	ui.Loading(func() { a.sub(fixed(r.Title), func() {}) }, func() {
		ui.DynamicOn(got.Get, func(f found) {
			to := r
			switch {
			case f.problem.Text != "":
				a.sub(fixed(r.Title), func() {
					txt(f.problem.Text, font.Body, tone.Text2).Style(s.PaddingY(16))
					row(s.Gap(8)).Children(func() {
						button("Try again", lookMain, func() { again.Update(func(n int) int { return n + 1 }) })
						button("Open the home folder", lookPlain, func() { a.openFiles(r.Machine, "") })
					})
				})
				return
			case f.dir == "":
				to.Title = "Home folder"
			}
			to.Label = f.dir
			a.folderAt(to)
		})
	})
}

const findIn = 1

type folderPage struct {
	a     *App
	r     Route
	find  bool
	ask   *ui.Signal[listAsk]
	sel   *ui.Signal[fileRow]
	asked *ui.Signal[string]
	place *ui.Signal[filePlace]
	list  *ui.Async[listing]
}

type filePlace struct {
	Dir                 string
	Known, Files, Write bool
	Root                string
}

func (p *folderPage) again() {
	p.ask.Update(func(q listAsk) listAsk { q.Again++; return q })
}

func (p *folderPage) view() {
	a := p.a
	p.list = ui.NewAsync(p.ask.Get, func(ctx context.Context, q listAsk) (listing, error) {
		l := a.readList(ctx, p.r.Machine, p.r.Label, q)
		if p.find && q.Query == "" {
			p.arrive(a.readFolder(ctx, p.r.Machine, p.r.Label, false))
		}
		p.arrive(l)
		return l, nil
	})
	ui.Watch(func() bool { return a.hasList() || p.sel.Get().Path == "" }, func(ok, _ bool) {
		if ok {
			return
		}
		r := p.sel.Peek()
		p.sel.Set(fileRow{})
		p.open(r)
	})
	row(s.Grow(1), s.Basis(0), s.Align(s.Stretch)).Children(func() {
		column(s.MinWidth(0), s.Dynamic(func() s.Attr {
			if a.hasList() {
				return s.Of(s.Width(a.listWidth()), s.NoShrink(true))
			}
			return s.Of(s.Grow(1), s.Basis(0))
		})).Children(p.left)
		ui.Show(a.hasList, func() {
			ui.Box().Style(s.Width(1), s.NoShrink(true), s.Background(tone.Line))
			column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				type preview struct {
					row   fileRow
					first *fileShown
				}
				ready := ui.NewAsync(p.sel.Get, func(ctx context.Context, r fileRow) (preview, error) {
					v := preview{row: r}
					if r.Git != "deleted" && r.icon() == "image" {
						first := a.firstPicture(ctx, p.r.Machine, r)
						if ctx.Err() != nil {
							first.picture.Close()
							return preview{}, ctx.Err()
						}
						v.first = &first
					}
					return v, nil
				})
				ui.DynamicOn(func() preview { ui.IsPending(func() { ready.Get() }); return ready.Peek() }, func(v preview) {
					r := v.row
					if r.Path == "" {
						column(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(24)).Children(func() {
							txt("Choose a file to read it here.", font.Body, tone.Text2)
						})
						return
					}
					a.fileView(p.r.Machine, r, true, v.first)
				})
			})
		})
	})
}

func (p *folderPage) arrive(l listing) {
	if l.Dir == "" || !l.Known {
		return
	}
	at := filePlace{Dir: l.Dir, Known: true, Files: l.Access.Files, Write: l.Access.Write}
	if len(l.Access.Roots) > 0 {
		at.Root = l.Access.Roots[0]
	}
	p.a.later(func() {
		p.a.fs.setHome(p.r.Machine, l.Home)
		p.place.Set(at)
	})
}

func (p *folderPage) open(r fileRow) {
	switch a := p.a; {
	case r.Folder:
		a.openFiles(p.r.Machine, r.Path)
	case ui.Untrack(a.hasList):
		p.sel.Set(r)
	default:
		to := Route{Kind: routeFile, Machine: p.r.Machine, Label: r.Path, Title: r.Name}
		if r.Git == "deleted" {
			to.N = fileGone
		}
		a.Open(to, false)
	}
}

func (p *folderPage) left() {
	a := p.a
	title := fixed(p.r.Title)
	if p.find {
		title = fixed("Find in " + p.r.Title)
	}
	a.fileHeading(title, nil, func() {
		if !p.find {
			iconButton("search", "Find a file in "+p.r.Title, func() {
				a.Open(Route{Kind: routeFiles, Machine: p.r.Machine, Label: p.r.Label, Title: p.r.Title, N: findIn}, false)
			})
		}
		iconButton("ellipsis", "More for "+p.r.Title, func() { a.fs.show(p.menu()) })
	})
	tight := shortFileView()
	ui.Show(func() bool { return !tight() }, func() {
		row(s.NoShrink(true), s.Gap(4), s.Padding(0, margin, 8, margin)).Children(func() {
			ui.Show(func() bool { return a.scale() < largeText }, func() {
				Icon("laptop", 18, tone.Text2).Style(s.MarginRight(4))
				pathLine(p.r.Machine, font.Line, tone.Text2).Style(s.MaxWidth(s.Percent(35)))
			}, func() {
				pathLine(p.r.Machine, font.Small, tone.Text2).Style(s.MaxWidth(s.Percent(40)))
			})
			Icon("chevron-right", 16, tone.Text3)
			locationPath(func() string { return a.fs.short(p.r.Machine, cmp.Or(p.place.Get().Dir, p.r.Label)) }).Style(s.Grow(1), s.Basis(0))
		})
	})
	if p.find {
		query := ui.NewSignal("")
		column(s.Padding(4, margin, 8, margin), s.NoShrink(true)).Children(func() { field(query, "Type a part of the name", "search").Focus() })
		ui.Watch(query.Get, func(v, _ string) { p.ask.Update(func(q listAsk) listAsk { q.Query = v; return q }) })
	} else {
		p.modes()
	}
	ui.Loading(func() { p.waits() }, func() {
		column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(p.rows)
	})
	a.awayNote(p.r.Machine, margin, func() bool { return p.list.Get().Dir != "" }, p.again)
	p.foot()
}

func locationPath(where func() string) ui.Element {
	return withMark(mono(where, font.Command, tone.Text2).Style(s.MinWidth(0), s.SingleLine(true), s.MaxLines(1)).TruncateMiddle(), MarkPath)
}

func (p *folderPage) waits() {
	name := "Reading the folder"
	switch p.ask.Peek().What {
	case files.ByName:
		name = "Looking for files"
	case files.Changed:
		name = "Asking git what changed"
	}
	slow := ui.NewSignal(false)
	ui.OnCleanup(ui.Current().After(waitsAfter, func() { slow.Set(true) }))
	column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip), s.PaddingX(margin)).Children(func() {
		ui.Show(slow.Get, func() {
			ui.Box().Label(name).Role(ui.RoleStatus).Style(s.Grow(1), ui.Animate(colorMove), s.Enter(s.Opacity(0))).Draw(func(paint *ui.Painter, r ui.Rect) {
				step := max(rowHeight, 17+(font.Name.Line+font.Line.Line)*p.a.scale())
				for i, width := range skeletonBars {
					y := r.Y + (float32(i)+0.5)*step
					if y-10 >= r.Y+r.H {
						break
					}
					paint.Fill(ui.Rect{X: r.X, Y: y - 10, W: 20, H: 20}, tone.Fill2, 4)
					for j, w := range width {
						paint.Fill(ui.Rect{X: r.X + 32, Y: y - 16 + float32(j)*20, W: (r.W - 80) * w, H: 12}, tone.Fill2, 6)
					}
				}
			})
		})
	})
}

func (p *folderPage) modes() {
	row(s.Gap(4), s.Wrap(true), s.Padding(4, margin, 8, margin), s.NoShrink(true)).Role(ui.RoleTabList).Children(func() {
		for _, m := range []struct{ what, name string }{{"", "Folder"}, {files.Recent, "Recent"}, {files.Changed, "Changed"}} {
			p.a.chip(m.name, nil, func() bool { return p.ask.Get().What == m.what }, func() {
				p.ask.Update(func(q listAsk) listAsk { q.What = m.what; return q })
			})
		}
	})
}

func (a *App) chip(name string, more func(), on func() bool, fn func()) ui.Element {
	return tap(name, fn).Role(ui.RoleTab).AccessSelected(on).Style(s.Direction(s.Horizontal), s.Position(s.Relative), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Grow(func() float32 {
		if a.scale() > 1 {
			return 0
		}
		return 1
	}), s.MinHeight(touch), s.Padding(8), s.Radius(12)).Children(func() {
		ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Left(8), s.Right(8), s.Bottom(0), s.Height(2), s.Radius(1), ui.Animate(colorMove), s.Background(func() s.Color {
			if on() {
				return tone.Accent
			}
			return s.Transparent
		}))
		txt(name, font.Line, tone.Text).Style(s.NoWrap(true), s.FontWeight(500), s.TextColor(tabInk(on)))
		if more != nil {
			more()
		}
	})
}

func (p *folderPage) rows() {
	list := func() listing { return p.list.Get() }
	ui.Show(func() bool { return p.locked() && list().Problem.Text != "" }, p.lock)
	ui.Show(func() bool { l := list(); return l.Problem.Text != "" }, func() {
		column(s.Padding(24, margin), s.Gap(16)).Children(func() {
			txt(func() string { return list().Problem.Text }, font.Body, tone.Text2)
			ui.Show(func() bool { l := list(); return l.Problem.Text != "" && l.Dir == "" && l.Problem.Right == "" }, func() {
				button("Try again", lookPlain, p.again)
			})
			ui.Show(func() bool { return list().Problem.Right != "" }, func() { p.askButtons(func() string { return list().Problem.Right }) })
		})
	}, func() {
		rows := ui.NewMemoFunc(func() []fileRow {
			items := list().Rows
			if p.locked() {
				return append([]fileRow{{}}, items...)
			}
			return items
		}, slices.Equal)
		l := ui.List(rows, func(r fileRow) string { return r.Path }, func(r fileRow, _ ui.ListRow) {
			if r == (fileRow{}) {
				column(s.MarginX(12 - margin)).Children(p.lock)
				return
			}
			p.row(r)
		})
		l.EstimatedRowHeight(rowHeight).Label("Files").Style(s.Grow(1), s.Basis(0), s.PaddingX(margin-12), s.PaddingBottom(12))
		p.a.pageEdges(l.Element, transientScroll(l.Element, false))
		c, pull := ui.Current(), ui.NewSignal(false)
		l.PullToRefresh(pull, func() {
			p.again()
			c.After(600*time.Millisecond, func() { pull.Set(false) })
		})
	})
	ui.Show(func() bool { return list().Note != "" }, func() {
		txt(func() string { return list().Note }, font.Small, tone.Text2).Style(s.Padding(8, margin), s.NoShrink(true))
	})
}

func (p *folderPage) locked() bool {
	at := p.place.Get()
	return at.Known && !at.Files
}

func (p *folderPage) row(r fileRow) {
	a := p.a
	shut := func() bool { return !r.Folder && p.locked() }
	selected := func() bool {
		if menu := a.fs.menu.Get(); a.fs.open.Get() && menu != nil && menu.source != "" {
			return menu.source == r.Path
		}
		return a.hasList() && p.sel.Get().Path == r.Path
	}
	word, color := gitWord(r.Git)
	label := func() string {
		w := r.Name + ", " + r.Line
		if word != "" {
			w += ", " + word
		}
		if shut() {
			w += ", " + p.r.Machine + " does not let this device open it"
		}
		return w
	}
	row(s.Position(s.Relative), s.MinHeight(rowHeight), s.Radius(12), s.Background(func() s.Color {
		if selected() {
			return tone.Sel
		}
		return s.Transparent
	})).Children(func() {
		ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Bottom(0), s.Left(44), s.Right(12), s.Height(1), s.Background(tone.Line))
		tap(label, func() { p.open(r) }).Disabled(shut).AccessSelected(selected).Style(s.Disabled(s.Opacity(1)), s.Direction(s.Horizontal), s.Align(s.Center), s.Grow(1), s.Basis(0), s.Shrink(1), s.MinWidth(0), s.MinHeight(rowHeight), s.PaddingY(8), s.Gap(12), s.PaddingLeft(12), s.Radius(12)).Children(func() {
			ink := tone.Text2
			if r.Folder {
				ink = tone.Accent
			}
			ui.Show(selected, func() { Icon("check", 20, tone.Accent) }, func() {
				Icon(r.icon(), 20, ink).Style(s.Opacity(func() float32 {
					if shut() {
						return 0.45
					}
					return 1
				}))
			})
			column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
				pathLine(r.Name, font.Name, tone.Text)
				if word != "" || r.Line != "" {
					row(s.Gap(8), s.Wrap(true)).Children(func() {
						if word != "" {
							txt(word, font.Small, color).Style(s.NoShrink(true))
						}
						if r.HasPath {
							pathLine(r.Line, font.Line, tone.Text2).Style(tabular, s.Shrink(1), s.MinWidth(0))
						} else if r.Line != "" {
							line(r.Line, font.Line, tone.Text2).Style(tabular, s.Shrink(1))
						}
					})
				}
			})
			if r.Git == "deleted" {
				row(s.Width(48), s.MarginLeft(-12), s.Justify(s.Center), s.NoShrink(true)).Children(func() { Icon("chevron-right", 18, tone.Text3) })
			}
		})
		ui.Show(func() bool { return !shut() && r.Git != "deleted" }, func() {
			tap("More for "+r.Name, func() { a.fs.show(p.rowMenu(r)) }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("ellipsis", 20, tone.Text3)
			})
		})
	})
}

func (p *folderPage) lock() {
	column(s.Padding(4, margin, 12, margin), s.NoShrink(true)).Children(func() {
		card(func() {
			column(s.Padding(18), s.Gap(12)).Children(func() {
				txt("You see names, not content", font.Header, tone.Text)
				txt(p.r.Machine+" does not let this device open, save or send files. Folders still open.", font.Line, tone.Text2)
				p.askButtons(fixed("files"))
			})
		})
	})
}

func (p *folderPage) askButtons(right func() string) {
	a, m := p.a, p.r.Machine
	setting := ui.NewSignal(a.Hooks.AskAccess == nil)
	ui.Show(func() bool { return p.asked.Get() != "" }, func() { txt(p.asked, font.Line, tone.Text) })
	if a.Hooks.AskAccess != nil {
		button("Ask "+m+" to allow it", lookMain, func() { p.askFor(right()) })
	}
	ui.Show(setting, func() {
		column(s.Gap(8)).Children(func() {
			txt("Or change it on "+m+". Run tuios config edit, and add the right to this list:", font.Line, tone.Text2)
			column(s.Padding(12, 14), s.Radius(14), s.Background(tone.Well)).Children(func() {
				mono(func() string { return a.rightsTable(m) + "\nallow = [..., \"" + right() + "\"]" }, font.Line, tone.Text)
			})
			txt("Then run tuios config apply.", font.Line, tone.Text2)
		})
	}, func() {
		button("Show the setting", lookQuiet, func() { setting.Set(true) })
	})
}

func (a *App) rightsTable(machine string) string {
	a.on()
	if m := a.machineOf(machine); m != nil && m.Rights.Table != "" {
		return m.Rights.Table
	}
	return "[hosts.\"*\"]"
}

func (p *folderPage) askFor(right string) {
	a, m := p.a, p.r.Machine
	p.asked.Set("Asking " + m)
	say := func(words string) { a.later(func() { p.asked.Set(words) }) }
	got := func() {
		a.later(func() {
			p.asked.Set("")
			p.again()
		})
		a.Toast(m + " allows it now.")
	}
	go func() {
		st, err := a.Hooks.AskAccess(m, right)
		switch {
		case err != nil:
			say("The request did not reach " + m + ". " + files.Explain(m, err).Text)
			return
		case st == "allowed":
			got()
			return
		case st == "refused":
			say("The answer on " + m + " was No. To change it, open Settings, Daemon, Access in tuios on " + m + ".")
			return
		}
		say("tuios shows the request on " + m + ". Choose Yes there.")
		for end := a.workerNow().Add(askWait); a.workerNow().Before(end); {
			if rights := a.B.AskRights(m); rights.May[right] {
				got()
				return
			}
			if !a.waitFor(context.Background(), askEvery) {
				return
			}
		}
		say("No answer on " + m + " yet. Ask again when somebody is there.")
	}()
}

func (p *folderPage) foot() {
	a := p.a
	column(s.Padding(8, margin, 12, margin), s.Gap(10), s.NoShrink(true)).Children(func() {
		a.copyCard()
		if p.find {
			return
		}
		ui.DynamicOn(p.place.Get, func(at filePlace) {
			switch {
			case !at.Known || !at.Files:
			case at.Write:
				a.arrowButton(fixed("Send files here"), lookPlain, func() { a.fs.show(a.sourceMenu(p.r.Machine, at.Dir)) })
			}
		})
	})
}

func (a *App) toReceive(machine, label string, open func(dir string)) {
	busy, why := ui.NewSignal(false), ui.NewSignal("")
	ui.Show(func() bool { return why.Get() != "" }, func() { txt(why, font.Line, tone.Err) })
	button(label, lookPlain, func() {
		busy.Set(true)
		go func() {
			dir, err := a.Hooks.Files.Receive(machine)
			a.later(func() {
				busy.Set(false)
				if err != nil {
					why.Set(a.explain(machine, err).Text)
					return
				}
				why.Set("")
				open(dir)
			})
		}()
	}).Disabled(busy.Get)
}

func (a *App) arrowButton(label func() string, k look, fn func()) ui.Element {
	bg, fg := k.colors()
	return tap(label, fn).Style(s.Direction(s.Horizontal), s.MinHeight(48), s.Radius(controlRadius), s.PaddingX(16), s.Gap(8), s.Background(bg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		Icon("arrow-up", 19, fg)
		txt(label, font.Button, fg).Style(s.Shrink(1), s.MinWidth(0))
	})
}

func shortFileView() func() bool {
	win, safe, scale := ui.Current().Size(), ui.Current().SafeArea(), textScale()
	return func() bool {
		in := safe.Get()
		return in.Bottom >= keyboardRoom && win.Get().Height-in.Top-in.Bottom < max(tightRoom, 180*scale())
	}
}

func (a *App) fileHead(title, where func() string, end func()) {
	a.fileHeading(title, func() { pathLine(where, font.Line, tone.Text2) }, end)
}

func (a *App) fileHeading(title func() string, subtitle, end func()) {
	tight := shortFileView()
	row(s.Gap(8), s.MinHeight(64), s.NoShrink(true), s.Padding(8, margin, 4, 8)).Children(func() {
		tap("Back", func() { a.back() }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("chevron-left", 22, tone.Text)
		})
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Show(func() bool { return a.scale() >= largeText && !tight() }, func() {
				txt(title, font.Sheet, tone.Text).Role(ui.RoleHeading).Style(s.FontSize(titleSize()), s.MaxLines(2))
			}, func() {
				pathLine(title, font.Sheet, tone.Text).Role(ui.RoleHeading)
			})
			if subtitle != nil {
				ui.Show(func() bool { return !tight() }, subtitle)
			}
		})
		end()
	})
}

func (a *App) awayOf(machine string) func() bool {
	return func() bool {
		a.on()
		m := a.machineOf(machine)
		return m != nil && !m.Up()
	}
}

func (a *App) awayNote(machine string, side float32, full func() bool, again func()) {
	away := a.awayOf(machine)
	a.eachLink(machine, again)
	ui.Show(func() bool { return away() && full() }, func() {
		txt(machine+" is offline. Showing the last copy.", font.Line, tone.Text2).Role(ui.RoleStatus).Style(s.Padding(4, side, 8, side), s.NoShrink(true))
	})
}

func locationRow(machine, name string, where func() string, first bool, open func()) {
	if !first {
		hairline(64)
	}
	label := func() string {
		if where != nil {
			return inWords(name, where())
		}
		return name + " on " + machine
	}
	tap(label, open).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(10, 16), s.MinHeight(56)).Children(func() {
		icon, ink, fill := "folder", tone.Accent, tone.Accent.Alpha(0.08)
		if where == nil {
			icon, ink, fill = "house", tone.Text2, tone.Fill
		}
		ui.Box().Style(s.Size(s.Px(36)), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(12), s.Background(fill)).Children(func() {
			Icon(icon, 20, ink)
		})
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			if where == nil {
				txt(name, font.Name, tone.Text)
				return
			}
			pathLine(name, font.Name, tone.Text)
			locationPath(where)
		})
		Icon("chevron-right", 18, tone.Text3)
	})
}

func (a *App) placesPage() {
	type start struct{ Machine, Session, Dir string }
	names := ui.NewMemoFunc(func() []string {
		a.on()
		var out []string
		for _, m := range a.snap.Machines {
			out = append(out, m.Name)
		}
		return out
	}, slices.Equal)
	a.sub(fixed("Files"), func() {
		a.copyCard()
		ui.Show(func() bool { return len(names.Get()) == 0 }, func() {
			a.emptyPage("No machine yet", "Files shows the folders of your machines. Add a machine first.", func() {
				button("Add a machine", lookMain, a.goTo(routePair, "Add a machine"))
			})
		})
		group := func(name string) {
			row(s.Gap(8), s.Padding(20, 0, 8, 0)).Role(ui.RoleHeading).Label(name).Children(func() {
				Icon("laptop", 20, tone.Text2)
				pathLine(name, font.Header, tone.Text).AccessHidden(true).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			})
			ui.Show(func() bool {
				a.on()
				m := a.machineOf(name)
				return m != nil && !m.Up()
			}, func() { txt(name+" does not answer.", font.Line, tone.Text2).Style(s.PaddingBottom(8)) })
			places := ui.NewMemoFunc(func() []start {
				a.on()
				var out []start
				if m := a.machineOf(name); m != nil {
					for _, ss := range m.State.Sessions {
						out = append(out, start{name, ss.Name, ss.Folder()})
					}
				}
				return append(out, start{name, "", ""})
			}, slices.Equal)
			card(func() {
				ui.For(places, func(p start) string { return p.Session + "\x00" + p.Dir }, func(p start) {
					first := ui.Untrack(places.Get)[0] == p
					if p.Session == "" {
						locationRow(p.Machine, "Home folder", nil, first, func() { a.openFiles(p.Machine, "") })
						return
					}
					dir := ui.NewSignal(p.Dir)
					if p.Dir == "" {
						c := ui.Current()
						go func() {
							if at, err := a.ProjectFolder(p.Machine, p.Session, ""); err == nil && at != "" {
								c.Post(func() { dir.Set(at) })
							}
						}()
					}
					where := func() string {
						a.fs.found.Get()
						if dir.Get() == "" {
							return ""
						}
						return a.fs.short(p.Machine, dir.Get())
					}
					ui.Watch(dir.Get, func(d, _ string) { a.fs.findHome(p.Machine, d) })
					a.fs.findHome(p.Machine, p.Dir)
					locationRow(p.Machine, p.Session, where, first, func() {
						a.Open(Route{Kind: routeFiles, Machine: p.Machine, Session: p.Session, Title: p.Session}, false)
					})
				})
			})
		}
		side := func(odd int) func() {
			return func() {
				mine := ui.NewMemoFunc(func() []string {
					var out []string
					if a.lay.Get().Width < appui.Expanded {
						if odd == 0 {
							return names.Get()
						}
						return nil
					}
					for i, n := range names.Get() {
						if i%2 == odd {
							out = append(out, n)
						}
					}
					return out
				}, slices.Equal)
				ui.For(mine, func(n string) string { return n }, group)
			}
		}
		a.columns(side(0), side(1))
	})
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func sizeWords(n int64) string {
	if n < 1000 {
		return countOf(int(n), "byte", "bytes")
	}
	v, unit := float64(n)/1000, "KB"
	for _, u := range []string{"MB", "GB", "TB"} {
		if v < 999.5 {
			break
		}
		v, unit = v/1000, u
	}
	if v < 9.95 && unit != "KB" {
		return strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0") + " " + unit
	}
	return strconv.FormatFloat(max(1, v), 'f', 0, 64) + " " + unit
}

func whenWords(now, t time.Time) string {
	t = t.In(now.Location())
	day := func(t time.Time) int {
		return int(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400)
	}
	d, days := now.Sub(t), day(now)-day(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return countOf(int(d.Minutes()), "minute ago", "minutes ago")
	case days == 0 || d < 6*time.Hour:
		return countOf(int(d.Hours()), "hour ago", "hours ago")
	case days == 1:
		return "yesterday"
	case days < 7:
		return t.Weekday().String()
	case t.Year() == now.Year():
		return t.Format("2 January")
	}
	return t.Format("2 January 2006")
}
