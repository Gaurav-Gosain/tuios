// Package changes is the Changes view of guios2: the files a repository
// changed since a base (the last agent turn, HEAD or the default branch),
// each with its diff, and the review of an agent's held edit.
package changes

import (
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/editor"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// FS calls the daemon's git methods for a pane, as *client.Client does.
type FS interface {
	Call(method string, params, out any) error
}

// Options tell a View which repository it shows.
type Options struct {
	FS FS
	// Here is the focused pane, with the git state of its repository.
	// Nil, or a pane with no Git, shows a note.
	Here func() *proto.Pane
	// Turn is the pane whose agent turn ended last, nil for none: its
	// turn is the first base.
	Turn func() *proto.Pane
	// Working tells that an agent works: the list is read again every 5
	// seconds and Revert and Keep wait.
	Working func() bool
	// Mono and FontSize are the font of the diffs.
	Mono     string
	FontSize float32
	// OnOpen opens a changed file.
	OnOpen func(path string)
}

const (
	headH     = 32
	gapH      = 6
	foldLines = 600
	asksMax   = 4
	splitMin  = 900
)

type file struct {
	f       proto.GitFile
	pane    string
	base    string
	root    string
	d       *editor.DiffState
	state   *ui.Signal[string]
	dirty   *ui.Signal[bool]
	hash    string
	patch   bool
	busy    bool
	writing bool
	stamp   string
}

type row struct {
	f    proto.GitFile
	diff bool
}

func (r row) key() string {
	if r.diff {
		return r.f.Path + "\x00diff"
	}
	return r.f.Path
}

// View is the Changes view. Make it with New and show it with View.
type View struct {
	o         Options
	c         *ui.Context
	base      *ui.Signal[string]
	layout    *ui.Signal[string]
	list      *ui.Signal[*proto.GitChanges]
	err       *ui.Signal[string]
	busy      bool
	scope     string
	stamp     string
	files     map[string]*file
	collapsed map[string]bool
	fold      *ui.Signal[int]
	width     ui.Reader[ui.Size]
	rows      *ui.Memo[[]row]
	lv        *ui.ListElement[row, string]
}

// New returns a View that reads through o.FS.
func New(o Options) *View {
	o.Mono = theme.CodeFont(o.Mono)
	if o.Turn == nil {
		o.Turn = func() *proto.Pane { return nil }
	}
	if o.Working == nil {
		o.Working = func() bool { return false }
	}
	if o.FontSize == 0 {
		o.FontSize = 12
	}
	return &View{o: o, base: ui.NewSignal(""), layout: ui.NewSignal("auto"), list: ui.NewSignal[*proto.GitChanges](nil),
		err: ui.NewSignal(""), files: map[string]*file{}, collapsed: map[string]bool{}, fold: ui.NewSignal(0)}
}

type baseOpt struct{ id, label, tip string }

func (v *View) bases() []baseOpt {
	here, turn := v.o.Here(), v.o.Turn()
	var out []baseOpt
	if turn != nil && turn.Turn != nil {
		out = append(out, baseOpt{git.BaseTurn, "Last turn", "What the last agent turn changed"})
	}
	if here != nil && here.Git != nil {
		out = append(out, baseOpt{git.BaseHead, "Uncommitted", "What is not committed"})
		if d := here.Git.Default; d != "" {
			out = append(out, baseOpt{git.BaseBranch, "Branch", "What this branch changed since " + d})
		}
	}
	return out
}

func (v *View) chosen() (string, *proto.Pane) {
	bs := v.bases()
	if len(bs) == 0 {
		return "", nil
	}
	b := v.base.Get()
	if !slices.ContainsFunc(bs, func(o baseOpt) bool { return o.id == b }) {
		b = bs[0].id
	}
	if b == git.BaseTurn {
		return b, v.o.Turn()
	}
	return b, v.o.Here()
}

func stampOf(p *proto.Pane, base string) (scope, stamp string) {
	if base == git.BaseTurn && p.Turn != nil {
		return p.Turn.Root + "|" + p.Turn.Tree + "|" + base, p.Turn.Tree
	}
	if g := p.Git; g != nil {
		return g.Root + "|" + base, strings.Join([]string{g.Root, g.Head, g.Branch, strconv.Itoa(g.Files), strconv.Itoa(g.Added), strconv.Itoa(g.Removed)}, "|")
	}
	return p.ID + "|" + base, ""
}

// View shows the changes. It fills its parent.
func (v *View) View() ui.Element {
	v.c = ui.Current()
	col := ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	v.width = col.Size()
	v.rows = ui.NewMemoFunc(v.rowsOf, slices.Equal[[]row])
	ui.Watch(func() [3]string {
		b, p := v.chosen()
		if p == nil {
			return [3]string{}
		}
		scope, stamp := stampOf(p, b)
		return [3]string{scope, stamp, p.ID + "|" + b}
	}, func(k, _ [3]string) {
		if k[0] == "" {
			return
		}
		if k[0] != v.scope {
			v.list.Set(nil)
			v.err.Set("")
		}
		pb := strings.SplitN(k[2], "|", 2)
		v.fetch(k[0], k[1], pb[0], pb[1])
	})
	ui.Watch(v.o.Working, func(on, _ bool) {
		if on {
			v.poll()
		}
	})
	col.Label("Changes").Children(func() {
		v.header()
		ui.DynamicOn(v.state, func(st string) {
			switch st {
			case "norepo":
				message("No repository", "Focus a pane in a git repository to show its changes.")
			case "wait":
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Spinner() })
			case "err":
				message("The changes could not be read", v.err.Peek())
			case "none":
				b, _ := v.chosen()
				detail := map[string]string{git.BaseTurn: "The last turn changed no files.", git.BaseHead: "Every change is committed.",
					git.BaseBranch: "This branch has no changes."}[b]
				message("No changes", detail)
			default:
				v.listView()
			}
		})
	})
	return col
}

func (v *View) poll() {
	v.c.After(5*time.Second, func() {
		if !v.o.Working() {
			return
		}
		if b, p := v.chosen(); p != nil && !v.busy {
			v.fetch(v.scope, v.stamp, p.ID, b)
		}
		v.poll()
	})
}

func (v *View) state() string {
	b, p := v.chosen()
	switch {
	case b == "" || p == nil:
		return "norepo"
	case v.list.Get() == nil && v.err.Get() != "":
		return "err"
	case v.list.Get() == nil:
		return "wait"
	case len(v.list.Get().Files) == 0:
		return "none"
	}
	return "list"
}

func message(title, detail string) {
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Padding(24)).Children(func() {
		ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
		ui.Text(detail).Style(s.FontSize(12), s.TextColor(theme.Text3), s.TextAlign(s.Center), s.MaxLines(4))
	})
}

func (v *View) fetch(scope, stamp, pane, base string) {
	v.busy = true
	fs, c := v.o.FS, v.c
	go func() {
		var res proto.GitChanges
		err := fs.Call("git.changes", proto.GitParams{Pane: pane, Base: base}, &res)
		c.Post(func() {
			v.busy = false
			if err != nil {
				v.err.Set(err.Error())
				v.list.Set(nil)
				return
			}
			if scope != v.scope {
				v.files = map[string]*file{}
			}
			v.scope, v.stamp = scope, stamp
			v.err.Set("")
			v.list.Set(&res)
			v.sync(pane, base, &res)
		})
	}()
}

func (v *View) isCollapsed(f proto.GitFile) bool {
	if c, ok := v.collapsed[f.Path]; ok {
		return c
	}
	return f.Binary || f.Added+f.Removed > foldLines
}

func (v *View) sync(pane, base string, res *proto.GitChanges) {
	asking := 0
	for _, sf := range v.files {
		if sf.busy {
			asking++
		}
	}
	for _, f := range res.Files {
		sf := v.files[f.Path]
		if sf == nil {
			sf = &file{f: f, pane: pane, base: base, state: ui.NewSignal("wait"), dirty: ui.NewSignal(false)}
			v.files[f.Path] = sf
		}
		sf.root = res.Root
		if v.isCollapsed(f) || sf.busy || sf.writing || sf.dirty.Peek() {
			continue
		}
		known := sf.hash
		switch {
		case sf.d == nil && sf.state.Peek() == "wait":
			known = ""
		case sf.stamp != v.stamp && base != git.BaseTurn:
		case sf.f != f:
		default:
			continue
		}
		if asking >= asksMax {
			v.c.After(50*time.Millisecond, func() { v.sync(pane, base, res) })
			return
		}
		asking++
		sf.f, sf.stamp = f, v.stamp
		v.read(sf, known)
	}
}

func (v *View) read(sf *file, known string) {
	sf.busy = true
	fs, c := v.o.FS, v.c
	go func() {
		var t proto.GitText
		err := fs.Call("git.file", proto.GitParams{Pane: sf.pane, Base: sf.base, Path: sf.f.Path, OldPath: sf.f.OldPath, Known: known}, &t)
		c.Post(func() {
			sf.busy = false
			if err != nil {
				sf.state.Set("err:" + err.Error())
				return
			}
			if !t.Same {
				v.show(sf, t)
			}
		})
	}()
}

func (v *View) show(sf *file, t proto.GitText) {
	sf.hash = t.Hash
	switch {
	case t.Binary:
		sf.d = nil
		sf.state.Set("binary")
	case t.Large && t.Patch == "":
		sf.d = nil
		sf.state.Set("large")
	case t.Large:
		sf.d, sf.patch = &editor.DiffState{}, true
		if files, err := editor.ParsePatch(t.Patch); err == nil && len(files) > 0 {
			sf.d.SetPatch(files[0])
		}
		sf.state.Set("ready:" + t.Hash)
	case sf.d == nil || sf.patch:
		lang := editor.LanguageFor(path.Base(sf.f.Path))
		old, now := editor.NewBuffer(t.Old), editor.NewBuffer(t.New)
		old.SetLanguage(lang)
		now.SetLanguage(lang)
		sf.d, sf.patch = &editor.DiffState{Old: old, New: now}, false
		sf.state.Set("ready:" + t.Hash)
	default:
		replaceText(sf.d.Old, t.Old)
		replaceText(sf.d.New, t.New)
		sf.d.New.MarkSaved()
		sf.dirty.Set(false)
	}
}

func replaceText(b *editor.Buffer, text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	cur := b.String()
	if cur == text {
		return
	}
	p := 0
	for p < len(cur) && p < len(text) && cur[p] == text[p] {
		p++
	}
	for p > 0 && p < len(cur) && !utf8.RuneStart(cur[p]) {
		p--
	}
	q := 0
	for q < len(cur)-p && q < len(text)-p && cur[len(cur)-1-q] == text[len(text)-1-q] {
		q++
	}
	for q > 0 && !utf8.RuneStart(cur[len(cur)-q]) {
		q--
	}
	b.Edit(editor.Edit{Start: p, End: len(cur) - q, Text: text[p : len(text)-q]})
}

func (v *View) rowsOf() []row {
	l := v.list.Get()
	v.fold.Get()
	if l == nil {
		return nil
	}
	out := make([]row, 0, 2*len(l.Files))
	for _, f := range l.Files {
		out = append(out, row{f: f})
		if sf := v.files[f.Path]; sf != nil && !v.isCollapsed(f) {
			sf.state.Get()
			out = append(out, row{f: f, diff: true})
		}
	}
	return out
}

func (v *View) header() {
	ui.Column().Style(s.NoShrink(true), s.Width(s.Fill), s.Padding(4, 12, 8, 12), s.Gap(6)).Children(func() {
		ui.DynamicOn(func() string {
			var ids []string
			for _, b := range v.bases() {
				ids = append(ids, b.id)
			}
			return strings.Join(ids, ",")
		}, func(string) {
			bs := v.bases()
			if len(bs) < 2 {
				return
			}
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				ui.Row().Style(s.Gap(2), s.Padding(2), s.Radius(8), s.Background(theme.Fill), s.Align(s.Center)).Children(func() {
					for _, b := range bs {
						on := func() bool { cur, _ := v.chosen(); return cur == b.id }
						chip := ui.Row().Style(s.Height(24), s.Padding(0, 10), s.Radius(6), s.Align(s.Center), s.Cursor(s.CursorPointer),
							s.Background(func() s.Color {
								if on() {
									return theme.Pane()
								}
								return s.Transparent
							}))
						chip.Label(b.label).Tooltip(b.tip).Focusable().Role(ui.RoleTab).KeepFocus().OnClick(func() { v.base.Set(b.id) }).Children(func() {
							ui.Text(b.label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true), s.TextColor(func() s.Color {
								if on() {
									return theme.Text()
								}
								return theme.Text3()
							}))
						})
					}
				})
				ui.Box().Style(s.Grow(1))
			})
		})
		ui.Row().Style(s.Height(26), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Text(v.summary).Style(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.MinWidth(0))
			ui.Row().Style(s.Gap(5), s.NoShrink(true)).Children(func() {
				ui.Text(func() string { a, _ := v.counts(); return plus(a) }).Style(s.FontSize(12), s.TextColor(theme.Ok), s.SingleLine(true))
				ui.Text(func() string { _, r := v.counts(); return minus(r) }).Style(s.FontSize(12), s.TextColor(theme.Err), s.SingleLine(true))
			})
			ui.Box().Style(s.Grow(1))
			button(func() string {
				if v.anyOpen() {
					return "Collapse all"
				}
				return "Expand all"
			}, v.foldAll)
			button(func() string {
				if v.split() {
					return "Unified"
				}
				return "Split"
			}, func() {
				if v.split() {
					v.layout.Set("unified")
				} else {
					v.layout.Set("split")
				}
			})
		})
	})
}

func plus(n int) string {
	if n == 0 {
		return ""
	}
	return "+" + strconv.Itoa(n)
}

func minus(n int) string {
	if n == 0 {
		return ""
	}
	return "−" + strconv.Itoa(n)
}

func button(label func() string, fn func()) {
	b := ui.Row().Style(s.Height(24), s.Padding(0, 8), s.Radius(6), s.Align(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.Surface)))
	b.Label(label).Focusable().Role(ui.RoleButton).KeepFocus().OnClick(fn).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Text3), s.SingleLine(true))
	})
}

func (v *View) summary() string {
	l := v.list.Get()
	if l == nil || len(l.Files) == 0 {
		return ""
	}
	n := strconv.Itoa(len(l.Files)) + " files"
	if len(l.Files) == 1 {
		n = "1 file"
	}
	if b, _ := v.chosen(); b == git.BaseBranch && l.BaseName != "" {
		n += " since " + l.BaseName
	}
	return n
}

func (v *View) counts() (added, removed int) {
	if l := v.list.Get(); l != nil {
		for _, f := range l.Files {
			added, removed = added+f.Added, removed+f.Removed
		}
	}
	return added, removed
}

func (v *View) anyOpen() bool {
	v.fold.Get()
	l := v.list.Get()
	return l != nil && slices.ContainsFunc(l.Files, func(f proto.GitFile) bool { return !v.isCollapsed(f) })
}

func (v *View) foldAll() {
	l := v.list.Peek()
	if l == nil {
		return
	}
	fold := slices.ContainsFunc(l.Files, func(f proto.GitFile) bool { return !v.isCollapsed(f) })
	for _, f := range l.Files {
		v.collapsed[f.Path] = fold
	}
	v.fold.Set(v.fold.Peek() + 1)
	if !fold {
		if b, p := v.chosen(); p != nil {
			v.sync(p.ID, b, l)
		}
	}
}

func (v *View) toggle(f proto.GitFile) {
	v.collapsed[f.Path] = !v.isCollapsed(f)
	v.fold.Set(v.fold.Peek() + 1)
	if l := v.list.Peek(); l != nil && !v.collapsed[f.Path] {
		if b, p := v.chosen(); p != nil {
			v.sync(p.ID, b, l)
		}
	}
}

func (v *View) split() bool {
	switch v.layout.Get() {
	case "split":
		return true
	case "unified":
		return false
	}
	return v.width.Get().Width >= splitMin
}

func (v *View) listView() {
	v.lv = ui.List(v.rows, row.key, func(r row, _ ui.ListRow) {
		if r.diff {
			v.diffRow(r.f)
			return
		}
		v.headRow(r.f)
	})
	v.lv.Label("Changed files").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(0, 0, 16, 0))
}

func status(st string) (string, func() s.Color) {
	switch st {
	case "added":
		return "A", theme.Ok
	case "deleted":
		return "D", theme.Err
	case "renamed":
		return "R", theme.AccentText
	case "type":
		return "T", theme.AccentText
	}
	return "M", theme.AccentText
}

func (v *View) headRow(f proto.GitFile) {
	sf := v.files[f.Path]
	tip := f.Path
	if f.OldPath != "" {
		tip = f.OldPath + " → " + f.Path
	}
	hdr := ui.Row().Style(s.Height(headH), s.Width(s.Fill), s.Padding(0, 10, 0, 12), s.Gap(8), s.Align(s.Center), s.Background(theme.Fill),
		s.Cursor(s.CursorPointer), s.MarginBottom(func() float32 {
			if v.isCollapsed(f) || v.fold.Get() < 0 {
				return gapH
			}
			return 0
		}))
	hdr.Label(f.Path).Tooltip(tip).OnClick(func() { v.toggle(f) }).Children(func() {
		ui.Text(func() string {
			v.fold.Get()
			if v.isCollapsed(f) {
				return "›"
			}
			return "⌄"
		}).Style(s.Width(10), s.FontSize(12), s.TextColor(theme.Text4), s.NoShrink(true))
		letter, col := status(f.Status)
		ui.Box().Style(s.Width(18), s.Height(18), s.Radius(4), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
			s.Background(func() s.Color { return col().Alpha(0.14) })).Children(func() {
			ui.Text(letter).Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(col))
		})
		dir, name := path.Split(f.Path)
		fg := theme.Text
		if f.Status == "deleted" {
			fg = theme.Text3
		}
		ui.Text(name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(fg), s.SingleLine(true), s.NoShrink(true), s.MaxWidth(260))
		if sf != nil {
			ui.Show(sf.dirty.Get, func() {
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.NoShrink(true), s.Background(theme.Text3)).Label("Not saved")
			})
		}
		ui.Text(strings.TrimSuffix(dir, "/")).Style(s.FontSize(12), s.TextColor(theme.Text4), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		if f.Binary {
			ui.Text("Binary").Style(s.FontSize(12), s.TextColor(theme.Text4), s.SingleLine(true))
		} else {
			ui.Text(plus(f.Added)).Style(s.FontSize(12), s.TextColor(theme.Ok), s.SingleLine(true), s.NoShrink(true))
			ui.Text(minus(f.Removed)).Style(s.FontSize(12), s.TextColor(theme.Err), s.SingleLine(true), s.NoShrink(true))
		}
		if f.Status != "deleted" && v.o.OnOpen != nil && sf != nil {
			root := sf.root
			button(func() string { return "Open" }, func() { v.o.OnOpen(filepath.Join(root, filepath.FromSlash(f.Path))) })
		}
	})
}

func note(text string) {
	ui.Text(text).Style(s.FontSize(12), s.TextColor(theme.Text3), s.Padding(10, 12), s.LineHeight(1.4))
}

func (v *View) diffRow(f proto.GitFile) {
	sf := v.files[f.Path]
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 0, gapH, 0)).Children(func() {
		ui.DynamicOn(func() [2]string {
			st := sf.state.Get()
			lay := "unified"
			if v.split() {
				lay = "split"
			}
			return [2]string{st, lay}
		}, func(k [2]string) {
			switch st := k[0]; {
			case strings.HasPrefix(st, "err:"):
				note("The file could not be read: " + strings.TrimPrefix(st, "err:"))
			case st == "binary":
				note("Binary file. guios shows no diff of it.")
			case st == "large":
				note("The file is too large to show.")
			case st == "wait" || sf.d == nil:
				ui.Column().Style(s.Height(48), s.Align(s.Center), s.Justify(s.Center), s.Width(s.Fill)).Children(func() { ui.Spinner() })
			default:
				v.diff(sf, k[1] == "split")
			}
		})
	})
}

func (v *View) theme() *editor.Theme {
	c := ui.Current()
	t := editor.DefaultTheme(c.Theme())
	t.Tokens[editor.TokenType].Color = theme.SyntaxColor(diffview.Type)
	light, dark := theme.Palettes(theme.Hue.Peek())
	p := light
	if c.Theme().Dark {
		p = dark
	}
	t.Background, t.Added, t.Deleted, t.Modified = p.Pane, p.Ok, p.Err, p.Accent
	return t
}

func (v *View) diff(sf *file, split bool) {
	d := sf.d
	d.FitContent = true
	d.Font = editor.Font{Family: v.o.Mono, Size: v.o.FontSize}
	d.Theme = v.theme()
	d.Layout = editor.DiffUnified
	if split {
		d.Layout = editor.DiffSplit
	}
	d.Editable = !sf.patch && !sf.writing && sf.f.Status != "deleted"
	d.HunkActions = sf.base == git.BaseTurn && !sf.patch && !v.o.Working()
	d.RenderHunkActions = func(bar ui.Element, h *editor.DiffHunkActions) {
		bar.Style(s.Direction(s.Horizontal), s.Gap(2), s.Padding(3), s.Radius(8), s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2))
		bar.Children(func() {
			hunkButton("Revert", "Put the old lines back in the file", func() {
				h.Revert()
				v.write(sf)
			})
			hunkButton("Keep", "Keep these lines and hide the change", h.Keep)
		})
	}
	ui.Watch(func() uint64 { return d.New.Version() }, func(uint64, uint64) { sf.dirty.Set(d.New.Modified() && !sf.writing) })
	el := editor.DiffView(d)
	el.OnKey(func(k ui.KeyEvent) bool {
		if k.Key == ui.KeyS && k.Mods&(ui.Ctrl|ui.Super) != 0 && d.New.Modified() {
			v.save(sf)
			return true
		}
		return false
	})
}

func hunkButton(label, tip string, fn func()) {
	b := ui.Row().Style(s.Height(24), s.Padding(0, 8), s.Radius(6), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.Surface)))
	b.Label(label).Tooltip(tip).Focusable().Role(ui.RoleButton).OnClick(fn).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.SingleLine(true))
	})
}

func (v *View) write(sf *file) {
	text, ver := sf.d.New.String(), sf.d.New.Version()
	sf.writing = true
	fs, c := v.o.FS, v.c
	go func() {
		var hash string
		err := fs.Call("git.revert", proto.GitWriteParams{Pane: sf.pane, Base: sf.base, Path: sf.f.Path, Hash: sf.hash, Text: text}, &hash)
		c.Post(func() {
			sf.writing = false
			if err != nil {
				sf.state.Set("err:" + err.Error())
				sf.d.New.MarkSaved()
				v.read(sf, "")
				return
			}
			sf.hash = hash
			if sf.d.New.Version() == ver {
				sf.d.New.MarkSaved()
				sf.dirty.Set(false)
			}
		})
	}()
}

func (v *View) save(sf *file) {
	text, ver := sf.d.New.String(), sf.d.New.Version()
	full := filepath.Join(sf.root, filepath.FromSlash(sf.f.Path))
	sf.writing = true
	fs, c := v.o.FS, v.c
	go func() {
		var hash string
		err := fs.Call("fs.write", proto.FSWriteParams{Path: full, Hash: sf.hash, Text: text}, &hash)
		c.Post(func() {
			sf.writing = false
			if err != nil {
				sf.state.Set("err:" + err.Error())
				return
			}
			if hash != "" {
				sf.hash = hash
			}
			if sf.d.New.Version() == ver {
				sf.d.New.MarkSaved()
				sf.dirty.Set(false)
			}
		})
	}()
}
