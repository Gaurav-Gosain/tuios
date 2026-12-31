package files

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/mdview"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// MachineSource describes one machine whose files can be browsed and copied.
type MachineSource struct {
	Host        string
	Label       string
	Root        string
	DisplayRoot string
	FS          FS
	Git         bool
}

// ScreenOptions configures the Iris Files screen.
type ScreenOptions struct {
	LocalName    string
	MonoFont     string
	TabWidth     func() int
	OnBack       func()
	OnFind       func(ui.KeyEvent, MachineSource) bool
	OnInsert     func(path string)
	OnOpenInPane func(host, filePath string) error
	OnSaveFile   func(host, filePath, baseHash, content string, force bool) (newHash string, diskText string, err error)
	OnQuickLook  func(filePath string)
	OnCopy       func(fromHost, srcPath, toHost string)
	Post         func(func())
	Notify       func(text string)
}

func (sc *Screen) post(fn func()) {
	if sc.opts.Post != nil {
		sc.opts.Post(fn)
		return
	}
	if sc.ctx != nil {
		sc.ctx.Post(fn)
		return
	}
	fn()
}

type previewData struct {
	host    string
	path    string
	name    string
	loading bool
	err     string
	kind    preview.Kind
	size    int
	hash    string
	text    string
	lines   []string
	spans   [][]diffview.Span
	bm      *ui.Bitmap
	imgW    int
	imgH    int
}

// Screen is the Iris two-column Files view: machine switcher + file tree on
// the left, syntax-highlighted text/image/Markdown preview and actions on the
// right.
type Screen struct {
	Open      *ui.Signal[bool]
	Machines  *ui.Signal[[]MachineSource]
	Active    *ui.Signal[string]
	Selected  *ui.Signal[string]
	MDSource  *ui.Signal[bool]
	Editing   *ui.Signal[bool]
	EditText  *ui.Signal[string]
	Status    *ui.Signal[string]
	StatusErr *ui.Signal[bool]

	opts             ScreenOptions
	ctx              *ui.Context
	preview          *ui.Signal[previewData]
	editOrig         *ui.Signal[string]
	editBaseHash     string
	undoStack        []string
	undoLast         string
	undoRev          *ui.Signal[int]
	discardPending   *ui.Signal[discardAction]
	conflictDisk     *ui.Signal[string]
	conflictShowBoth *ui.Signal[bool]
	conflictAllLines *ui.Signal[bool]
	tree             *Tree
	fsProxy          *proxyFS
	loadSeq          int
	previous         previewData
}

type proxyFS struct {
	mu sync.RWMutex
	fs FS
}

func (p *proxyFS) set(fs FS) {
	p.mu.Lock()
	p.fs = fs
	p.mu.Unlock()
}

func (p *proxyFS) Call(method string, params, out any) error {
	p.mu.RLock()
	fs := p.fs
	p.mu.RUnlock()
	if fs == nil {
		return fmt.Errorf("machine is not connected")
	}
	return fs.Call(method, params, out)
}

// NewScreen creates an Iris Files screen.
func NewScreen(opts ScreenOptions) *Screen {
	if opts.LocalName == "" {
		opts.LocalName = "This machine"
	}
	opts.MonoFont = theme.CodeFont(opts.MonoFont)
	sc := &Screen{
		Open:             ui.NewSignal(false),
		Machines:         ui.NewSignalFunc[[]MachineSource](nil, sameMachines),
		Active:           ui.NewSignal(""),
		Selected:         ui.NewSignal(""),
		MDSource:         ui.NewSignal(false),
		Editing:          ui.NewSignal(false),
		EditText:         ui.NewSignal(""),
		Status:           ui.NewSignal(""),
		StatusErr:        ui.NewSignal(false),
		opts:             opts,
		preview:          ui.NewSignalFunc(previewData{}, func(a, b previewData) bool { return false }),
		editOrig:         ui.NewSignal(""),
		undoRev:          ui.NewSignal(0),
		discardPending:   ui.NewSignal(discardAction{}),
		conflictDisk:     ui.NewSignal(""),
		conflictShowBoth: ui.NewSignal(false),
		conflictAllLines: ui.NewSignal(false),
	}
	sc.fsProxy = &proxyFS{}
	sc.tree = New(Options{
		FS:           sc.fsProxy,
		FocusOnOpen:  true,
		CycleMachine: sc.CycleMachine,
		Host:         func() string { return sc.Active.Get() },
		Root: func() string {
			if m, ok := sc.activeMachine(); ok {
				return m.Root
			}
			return ""
		},
		RootLabel: func() string {
			if m, ok := sc.activeMachine(); ok {
				return m.DisplayRoot
			}
			return ""
		},
		Git: func() bool {
			if m, ok := sc.activeMachine(); ok {
				return m.Git
			}
			return false
		},
		Remote:   func() bool { return sc.Active.Get() != "" },
		Shown:    sc.Selected.Get,
		OnInsert: sc.opts.OnInsert,
		OnOpen:   func(p string, _ bool) { sc.OpenFile(p) },
	})
	return sc
}

func sameMachines(a, b []MachineSource) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Host != b[i].Host || a[i].Label != b[i].Label || a[i].Root != b[i].Root || a[i].Git != b[i].Git {
			return false
		}
	}
	return true
}

func (sc *Screen) activeMachine() (MachineSource, bool) {
	ms := sc.Machines.Get()
	if len(ms) == 0 {
		sc.fsProxy.set(nil)
		return MachineSource{}, false
	}
	want := sc.Active.Get()
	for _, m := range ms {
		if m.Host == want {
			sc.fsProxy.set(m.FS)
			return m, true
		}
	}
	if want != "" {
		sc.fsProxy.set(nil)
		return MachineSource{}, false
	}
	sc.fsProxy.set(ms[0].FS)
	return ms[0], true
}

// SelectMachine switches the active machine and clears the current preview.
func (sc *Screen) SelectMachine(host string) {
	if sc.Active.Peek() == host {
		return
	}
	if sc.IsDirty() {
		sc.discardPending.Set(discardAction{kind: "machine", arg: host})
		return
	}
	sc.selectMachineNow(host)
}

func (sc *Screen) selectMachineNow(host string) {
	sc.loadSeq++
	sc.previous = previewData{}
	sc.clearEditorState()
	sc.tree.note.Set("")
	sc.Active.Set(host)
	sc.Selected.Set("")
	sc.MDSource.Set(false)
	sc.Status.Set("")
	sc.StatusErr.Set(false)
	sc.preview.Set(previewData{})
}

// CycleMachine switches to the next configured machine.
func (sc *Screen) CycleMachine() {
	ms := sc.Machines.Peek()
	if len(ms) < 2 {
		return
	}
	cur := sc.Active.Peek()
	for i, m := range ms {
		if m.Host == cur {
			next := ms[(i+1)%len(ms)]
			sc.SelectMachine(next.Host)
			return
		}
	}
	sc.SelectMachine(ms[0].Host)
}

// OpenResult reveals a file below the machine root and opens its preview.
func (sc *Screen) OpenResult(m MachineSource, rel string) {
	current, ok := sc.activeMachine()
	if !ok || current.Host != m.Host || current.Root != m.Root || !filepath.IsLocal(rel) {
		return
	}
	target := join(m.Root, rel)
	sc.OpenFile(target)
	if sc.Selected.Peek() != target {
		return
	}
	tree := sc.tree
	tree.sel.Set(rel)
	dir := m.Root
	for part := range strings.SplitSeq(path.Dir(rel), "/") {
		if part == "." {
			break
		}
		dir = join(dir, part)
		tree.open[dir] = true
		if tree.dirs[dir] == nil {
			tree.fetch(dir)
		}
	}
	tree.ver.Set(tree.ver.Peek() + 1)
	tree.selectPath(target)
}

// OpenFile loads and previews path from the currently active machine.
func (sc *Screen) OpenFile(filePath string) {
	if filePath == "" {
		return
	}
	if sc.IsDirty() {
		if filePath != sc.Selected.Peek() {
			sc.discardPending.Set(discardAction{kind: "open", arg: filePath})
		}
		return
	}
	sc.openFileNow(filePath)
}

func (sc *Screen) openFileNow(filePath string) {
	m, ok := sc.activeMachine()
	if !ok || filePath == "" {
		return
	}
	if pd := sc.preview.Peek(); !pd.loading {
		sc.previous = previewData{}
		if pd.host == m.Host && pd.err == "" {
			sc.previous = pd
		}
	}
	sc.clearEditorState()
	sc.tree.note.Set("")
	sc.Selected.Set(filePath)
	sc.MDSource.Set(false)
	sc.Status.Set("")
	sc.StatusErr.Set(false)
	sc.loadSeq++
	seq := sc.loadSeq
	name := path.Base(strings.ReplaceAll(filePath, "\\", "/"))
	sc.preview.Set(previewData{host: m.Host, path: filePath, name: name, loading: true})
	fs := m.FS
	go func() {
		var res proto.FSRead
		err := fs.Call("fs.read", proto.FSReadParams{Path: filePath, Max: 4 << 20}, &res)
		pd := decodePreview(m.Host, filePath, name, res.Data, err)
		apply := func() {
			if sc.loadSeq != seq {
				return
			}
			previous := sc.previous
			sc.previous = previewData{}
			if err != nil && previous.path != "" && previous.host == m.Host {
				sc.preview.Set(previous)
				sc.Selected.Set(previous.path)
				sc.reportFileResult("Could not read "+name+". "+err.Error(), true)
				return
			}
			sc.preview.Set(pd)
		}
		sc.post(apply)
	}()
}

// SetLoading places the preview pane into its loading state for filePath.
func (sc *Screen) SetLoading(filePath string) {
	m, _ := sc.activeMachine()
	name := path.Base(strings.ReplaceAll(filePath, "\\", "/"))
	sc.Selected.Set(filePath)
	sc.preview.Set(previewData{host: m.Host, path: filePath, name: name, loading: true})
}

func decodePreview(host, filePath, name string, data []byte, err error) previewData {
	if err != nil {
		return previewData{host: host, path: filePath, name: name, err: err.Error()}
	}
	pd := previewData{host: host, path: filePath, name: name, size: len(data), hash: git.Hash(data)}
	pd.kind = preview.Detect(name, data)
	if pd.kind == preview.Image {
		if img, _, decErr := image.Decode(bytes.NewReader(data)); decErr == nil {
			b := img.Bounds()
			pd.bm = ui.NewBitmap(img)
			pd.imgW, pd.imgH = b.Dx(), b.Dy()
			return pd
		}
		pd.kind = preview.Binary
	}
	pd.text = string(data)
	if pd.text == "" {
		return pd
	}
	pd.lines = strings.Split(strings.ReplaceAll(pd.text, "\r\n", "\n"), "\n")
	if len(pd.lines) > 0 && pd.lines[len(pd.lines)-1] == "" {
		pd.lines = pd.lines[:len(pd.lines)-1]
	}
	if pd.kind != preview.Binary && len(pd.lines) > 0 {
		pd.spans = diffview.Highlight(name, pd.lines)
	}
	return pd
}

func (sc *Screen) handleDrop(d FileDrag, targetHost string) {
	if d.Path == "" || d.Host == targetHost {
		return
	}
	if sc.opts.OnCopy == nil {
		return
	}
	sc.opts.OnCopy(d.Host, d.Path, targetHost)
	dest := sc.opts.LocalName
	if targetHost != "" {
		dest = targetHost
	}
	sc.StatusErr.Set(false)
	sc.tree.note.Set("")
	sc.Status.Set("")
	msg := "Started copying " + d.Name + " to " + dest + "."
	if sc.opts.Notify != nil && (!sc.Open.Peek() || sc.preview.Peek().path == "") {
		sc.opts.Notify(msg)
	} else {
		sc.Status.Set(msg)
	}
}

func (sc *Screen) reportFileResult(msg string, failed bool) {
	sc.StatusErr.Set(failed)
	sc.Status.Set(msg)
	if !sc.Open.Peek() && sc.opts.Notify != nil {
		sc.opts.Notify(msg)
	}
}

func (sc *Screen) openSelectedInPane() {
	pd := sc.preview.Peek()
	if pd.path == "" || sc.opts.OnOpenInPane == nil {
		return
	}
	fn := sc.opts.OnOpenInPane
	c := sc.ctx
	finish := func(err error) {
		if err != nil {
			sc.reportFileResult("Could not open "+pd.name+": "+err.Error(), true)
			return
		}
		sc.reportFileResult("Opened "+pd.name+" in a pane.", false)
	}
	if c == nil {
		finish(fn(pd.host, pd.path))
		return
	}
	go func() {
		err := fn(pd.host, pd.path)
		c.Post(func() { finish(err) })
	}()
}

var (
	icChevLeft  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="m15 18-6-6 6-6"/></svg>`))
	icChevRight = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="m9 18 6-6-6-6"/></svg>`))
	icBranch    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><line x1="6" x2="6" y1="3" y2="15"/><circle cx="18" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M18 9a9 9 0 0 1-9 9"/></svg>`))
	icTerm      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><polyline points="4 17 10 11 4 5"/><line x1="12" x2="20" y1="19" y2="19"/></svg>`))
	icServer    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect width="20" height="8" x="2" y="2" rx="2"/><rect width="20" height="8" x="2" y="14" rx="2"/><line x1="6" x2="6.01" y1="6" y2="6"/><line x1="6" x2="6.01" y1="18" y2="18"/></svg>`))
	icCopy      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/></svg>`))
	icFile      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/></svg>`))
)

var (
	scTopBar     = s.Of(s.Direction(s.Horizontal), s.Height(theme.TopBar), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	scCrumb      = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Padding(5, 10), s.Radius(7), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfacePressed)))
	scWrap       = s.Of(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 12, 12, 12), s.Gap(12), s.MinHeight(0))
	scLeftPane   = s.Of(s.Height(s.Fill), s.NoShrink(true), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip))
	scRightPane  = s.Of(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Radius(theme.PaneRadius), s.BorderWidth(1), s.Overflow(s.Clip))
	scLeftHead   = s.Of(s.Direction(s.Horizontal), s.Padding(16, 16, 10, 16), s.Align(s.Center), s.NoShrink(true))
	scTitle      = s.Of(s.FontSize(17.5), s.FontWeight(s.Semibold), s.Grow(1))
	scMachRow    = s.Of(s.Direction(s.Horizontal), s.Padding(0, 14, 10, 14), s.Gap(6), s.Wrap(true), s.NoShrink(true))
	scMachPill   = s.Of(s.Direction(s.Horizontal), s.Height(28), s.Padding(0, 10), s.Gap(6), s.Align(s.Center), s.Radius(8), s.BorderWidth(1), s.FontSize(12.5), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer))
	scDragHint   = s.Of(s.Padding(8, 14), s.BorderWidth(1, 0, 0, 0), s.FontSize(12), s.NoShrink(true))
	scPrevHead   = s.Of(s.Width(s.Fill), s.Padding(10, 16), s.Gap(8), s.BorderWidth(0, 0, 1, 0), s.NoShrink(true))
	scPrevName   = s.Of(s.MinWidth(0), s.Grow(1), s.Ellipsis("…"), s.FontSize(14.5), s.FontWeight(s.Semibold), s.SingleLine(true))
	scPrevMeta   = s.Of(s.FontSize(12.5), s.SingleLine(true), s.FontFeatures("tnum"))
	scActBtn     = s.Of(s.Direction(s.Horizontal), s.Height(30), s.Padding(0, 11), s.Gap(6), s.Align(s.Center), s.Radius(8), s.BorderWidth(1), s.FontSize(12.5), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), s.NoShrink(true))
	scCodeRow    = s.Of(s.Direction(s.Horizontal), s.Height(22), s.Padding(0, 20), s.Gap(14), s.Align(s.Center), s.Width(s.Fill))
	scLineNum    = s.Of(s.Width(44), s.TextAlign(s.End), s.FontSize(12), s.FontFeatures("tnum"), s.NoShrink(true))
	scLineTxt    = s.Of(s.FontSize(13), s.FontFeatures("calt=0,liga=0,dlig=0,clig=0"), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
	scStatusFoot = s.Of(s.Direction(s.Horizontal), s.Height(36), s.Padding(0, 20), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.NoShrink(true))
)

// TopBar renders the Iris Files breadcrumb bar.
func (sc *Screen) TopBar(st *store.Store) {
	sessName := func() string {
		if ss := st.Session(st.Selected.Get()); ss != nil {
			return ss.Name.Get()
		}
		return "Sessions"
	}
	branch := func() string {
		ss := st.Session(st.Selected.Get())
		if ss == nil {
			return ""
		}
		d := ss.Data.Get()
		if d.Git != nil && d.Git.Branch != "" {
			return d.Git.Branch
		}
		return ""
	}
	back := func() {
		sc.RequestBack()
	}
	bar := ui.Current().TitleBar()
	ui.Row().Style(scTopBar, s.PaddingEnd(func() float32 { return bar.Get().Right + 16 })).DragWindow().Children(func() {
		ui.Row().Style(scCrumb).Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(back).Children(func() {
			ui.Icon(icChevLeft).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3))
			ui.Text(sessName).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		})
		ui.Icon(icChevRight).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text3))
		ui.Text("Files").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return branch() != "" }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center), s.MarginEnd(10)).Children(func() {
				ui.Icon(icBranch).Style(s.Width(13), s.Height(13), s.TextColor(theme.Text3))
				ui.Text(branch).Style(s.FontSize(12.5), s.TextColor(theme.Text3), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
			})
		})
		ui.Row().Style(scCrumb, s.NoShrink(true), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line)).
			Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(back).Children(func() {
			ui.Icon(icTerm).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
			ui.Text("Show panes").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		})
	})
}

// View renders the two-column Iris Files screen.
func (sc *Screen) View() {
	sc.ctx = ui.Current()
	wrap := ui.Row().Style(scWrap).Focusable().Label("Files screen").OnKey(func(ev ui.KeyEvent) bool {
		if sc.opts.OnFind != nil && !sc.Editing.Peek() && sc.tree.edit.Peek() == nil && sc.tree.ask.Peek() == nil {
			if m, ok := sc.activeMachine(); ok && sc.opts.OnFind(ev, m) {
				return true
			}
		}
		if ev.Mods == ui.Cmd|ui.Shift && ev.Key == ui.KeyEnter {
			if pd, dst, ok := sc.copyTarget(); ok {
				sc.handleDrop(FileDrag{Host: pd.host, Path: pd.path, Name: pd.name}, dst.Host)
			}
			return true
		}
		if ev.Mods != 0 {
			return false
		}
		switch ev.Key {
		case ui.KeyEscape:
			sc.RequestBack()
			return true
		case ui.KeyM:
			sc.CycleMachine()
			return true
		case ui.KeyO:
			sc.openSelectedInPane()
			return true
		case ui.KeyV:
			if sc.preview.Peek().kind == preview.Markdown {
				sc.MDSource.Set(!sc.MDSource.Peek())
				return true
			}
		}
		return false
	})
	wrap.Focus()
	wrap.Children(func() {
		sc.leftColumn()
		sc.rightColumn()
	})
}

func (sc *Screen) leftColumn() {
	win := ui.Current().Size()
	ui.Column().Style(scLeftPane, s.Width(func() float32 { return theme.ListPaneWidthFor(win.Get().Width) }), s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(scLeftHead).Children(func() {
			ui.Text("Files").Style(scTitle, s.TextColor(theme.Text))
		})
		ui.Show(func() bool { return len(sc.Machines.Get()) > 0 }, func() {
			ui.Row().Style(scMachRow).Children(func() {
				ui.For(sc.Machines, func(m MachineSource) string { return m.Host }, func(m MachineSource) {
					sc.machinePill(m)
				})
			})
		})
		ui.Show(func() bool {
			_, ok := sc.activeMachine()
			return !ok && sc.Active.Get() != ""
		}, func() {
			message("Machine disconnected", "Reconnect the machine or select another machine.")
		}, func() { sc.tree.View() })
		ui.Show(func() bool { return len(sc.Machines.Get()) > 1 }, func() {
			ui.Row().Style(scDragHint, s.BorderColor(theme.Line), s.TextColor(theme.Text3)).Children(func() {
				ui.Text(sc.copyHint).Style(s.FontSize(12), s.TextColor(theme.Text3))
			})
		})
	})
}

func (sc *Screen) machinePill(m MachineSource) {
	over := ui.NewSignal(false)
	active := ui.NewMemo(func() bool { return sc.Active.Get() == m.Host })
	label := m.Label
	if label == "" {
		label = m.Host
		if label == "" {
			label = sc.opts.LocalName
		}
	}
	ui.Row().Style(scMachPill,
		s.Background(func() s.Color {
			switch {
			case over.Get():
				return theme.AccentSoft()
			case active.Get():
				return theme.NavActive()
			}
			return theme.Well()
		}),
		s.BorderColor(func() s.Color {
			if over.Get() {
				return theme.Accent()
			}
			if active.Get() {
				return s.Transparent
			}
			return theme.Line()
		}),
	).Focusable().Role(ui.RoleButton).Label(label).
		OnClick(func() { sc.SelectMachine(m.Host) }).
		OnDragOver(func(d FileDrag, in bool) { over.Set(in && d.Host != m.Host) }).
		OnDrop(func(d FileDrag, _ ui.Point) {
			over.Set(false)
			sc.handleDrop(d, m.Host)
		}).
		Children(func() {
			ui.Icon(icServer).Style(s.Width(13), s.Height(13), s.TextColor(func() s.Color {
				if active.Get() || over.Get() {
					return theme.AccentText()
				}
				return theme.Text3()
			}))
			ui.Text(label).Style(s.TextColor(func() s.Color {
				if active.Get() || over.Get() {
					return theme.AccentText()
				}
				return theme.Text2()
			}))
		})
}

func (sc *Screen) rightColumn() {
	ui.Column().Style(scRightPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Dynamic(func() {
			pd := sc.preview.Get()
			if pd.path == "" {
				message("No file selected", "Pick a file on the left to preview text, pictures, or Markdown.")
				return
			}
			sc.previewHeader(pd)
			switch {
			case pd.loading:
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
					ui.Text("Loading "+pd.name+"…").Style(s.FontSize(13), s.TextColor(theme.Text3))
				})
			case pd.err != "":
				message("Could not read "+pd.name, pd.err)
			case sc.Editing.Get():
				sc.editorBody(pd)
			case pd.kind == preview.Image && pd.bm != nil:
				sc.imageBody(pd)
			case pd.kind == preview.Markdown && !sc.MDSource.Get():
				sc.markdownBody(pd)
			default:
				sc.textBody(pd)
			}
			ui.Show(func() bool { return sc.Status.Get() != "" }, func() {
				ui.Row().Style(scStatusFoot, s.BorderColor(theme.Line), theme.Motion(&ui.Transition{
					Animation: ui.Animation{Duration: theme.MotionFast, Ease: ui.EaseOut, Oklab: true},
					Opacity:   true,
					Pose:      true,
					Colors:    true,
				}), s.Enter(s.Opacity(0), s.Scale(0.94))).Children(func() {
					ui.Text(sc.Status.Get).Tooltip(sc.Status.Get).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.FontSize(12.5), s.TextColor(func() s.Color {
						if sc.StatusErr.Get() {
							return theme.Err()
						}
						return theme.Ok()
					}))
				})
			})
		})
	})
}

func (sc *Screen) previewHeader(pd previewData) {
	ui.Column().Style(scPrevHead, s.Background(theme.PaneHdr), s.BorderColor(theme.Line)).Children(func() {
		sc.previewTitle(pd)
		sc.previewActions(pd)
	})
}

func (sc *Screen) previewTitle(pd previewData) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(icFile).Style(s.Width(16), s.Height(16), s.TextColor(theme.Text3), s.NoShrink(true))
		ui.Text(pd.name).Style(scPrevName, s.TextColor(theme.Text)).Tooltip(pd.path)
		ui.Show(sc.Dirty, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(5), s.Padding(2, 8), s.Radius(99), s.Align(s.Center),
				s.Background(theme.AccentSoft), s.BorderWidth(1), s.BorderColor(theme.AccentLine), s.NoShrink(true),
				theme.MotionPillStyle()).Children(func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(theme.AccentText))
				ui.Text("Unsaved").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.AccentText))
			})
		})
		ui.Text(func() string {
			if sc.Editing.Get() {
				return formatBytes(len(sc.EditText.Get()))
			}
			if pd.size > 0 {
				return formatBytes(pd.size)
			}
			return ""
		}).Style(scPrevMeta, s.TextColor(theme.Text3), s.NoShrink(true))
		if pd.host != "" {
			ui.Text(func() string {
				for _, m := range sc.Machines.Get() {
					if m.Host == pd.host {
						return pd.host
					}
				}
				return "Offline · " + pd.host
			}).Style(scPrevMeta, s.MaxWidth(s.Percent(32)), s.Ellipsis("…"), s.TextColor(theme.AccentText)).Tooltip(pd.host)
		}
	})
}

func (sc *Screen) previewActions(pd previewData) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Overflow(s.ScrollX)).Children(func() {
		if pd.kind == preview.Markdown && !sc.Editing.Get() {
			label := "Source"
			if sc.MDSource.Peek() {
				label = "Rendered"
			}
			ui.ButtonBase().Style(scActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
				Label(label).OnClick(func() { sc.MDSource.Set(!sc.MDSource.Peek()) }).
				Children(func() { ui.Text(label) })
		}
		if sc.opts.OnQuickLook != nil && pd.host == "" && !pd.loading && pd.err == "" && !sc.Editing.Get() {
			ui.ButtonBase().Style(scActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
				Label("Quick Look").OnClick(func() { sc.opts.OnQuickLook(pd.path) }).
				Children(func() { ui.Text("Quick Look") })
		}
		if sc.opts.OnSaveFile != nil && !pd.loading && pd.err == "" && pd.kind != preview.Image && pd.kind != preview.Binary {
			if sc.Editing.Get() {
				ui.ButtonBase().Style(scActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(func() s.Color {
					if sc.CanUndo() {
						return theme.Text()
					}
					return theme.Text4()
				})).Disabled(func() bool { return !sc.CanUndo() }).
					Label("Undo edit").OnClick(sc.Undo).
					Children(func() { ui.Text("Undo") })
				ui.ButtonBase().Style(scActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text2)).
					Label("Cancel edit").OnClick(sc.RequestCancel).
					Children(func() { ui.Text("Cancel") })
				ui.ButtonBase().Style(scActBtn, s.Background(theme.Accent), s.BorderColor(s.Transparent), s.TextColor(theme.AccentInk)).
					Label("Save file").OnClick(func() { sc.saveEditedFile(false) }).
					Children(func() { ui.Text("Save") })
			} else {
				ui.ButtonBase().Style(scActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
					Label("Edit file").OnClick(sc.StartEdit).
					Children(func() { ui.Text("Edit") })
			}
		}
		for _, other := range sc.otherMachines(pd.host) {
			if pd.loading || pd.err != "" || sc.Editing.Get() {
				break
			}
			destHost := other.Host
			destLabel := other.Label
			if destLabel == "" {
				destLabel = other.Host
			}
			ui.ButtonBase().Style(scActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
				Label("Copy to " + destLabel).
				OnClick(func() { sc.handleDrop(FileDrag{Host: pd.host, Path: pd.path, Name: pd.name}, destHost) }).
				Children(func() {
					ui.Icon(icCopy).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text2))
					ui.Text("Copy to " + destLabel)
				})
		}
		if sc.opts.OnOpenInPane != nil {
			editing := sc.Editing.Get()
			bg, bd, fg := theme.Accent, func() s.Color { return s.Transparent }, theme.AccentInk
			if editing {
				bg, bd, fg = theme.Fill, theme.Line, theme.Text
			}
			ui.ButtonBase().Style(scActBtn, s.Background(bg), s.BorderColor(bd), s.TextColor(fg)).
				Label("Open in pane").OnClick(sc.openSelectedInPane).
				Children(func() {
					ui.Icon(icTerm).Style(s.Width(14), s.Height(14), s.TextColor(fg))
					ui.Text("Open in pane")
				})
		}
	})
}

func (sc *Screen) otherMachines(cur string) []MachineSource {
	var out []MachineSource
	for _, m := range sc.Machines.Peek() {
		if m.Host != cur {
			out = append(out, m)
		}
	}
	return out
}

func (sc *Screen) imageBody(pd previewData) {
	dim := fmt.Sprintf("%d × %d px", pd.imgW, pd.imgH)
	w, h := float32(pd.imgW), float32(pd.imgH)
	if w > 540 {
		h = h * (540 / w)
		w = 540
	}
	if h > 380 {
		w = w * (380 / h)
		h = 380
	}
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(24)).Children(func() {
		ui.Box().Style(s.Radius(10), s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.Padding(16), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Image(pd.bm).Style(s.Width(w), s.Height(h))
		})
		ui.Text(dim).Style(s.FontSize(12.5), s.TextColor(theme.Text3), s.FontFeatures("tnum"))
	})
}

func (sc *Screen) markdownBody(pd previewData) {
	doc := mdview.New(mdview.Options{
		Dir:      filepath.Dir(pd.path),
		Mono:     sc.opts.MonoFont,
		FontSize: 14,
	})
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		doc.View(func() string { return pd.text })
	})
}

func (sc *Screen) textBody(pd previewData) {
	if len(pd.lines) == 0 {
		message("Empty file", pd.name+" has no content.")
		return
	}
	idxs := make([]int, len(pd.lines))
	for i := range idxs {
		idxs[i] = i
	}
	sig := ui.NewSignalFunc(idxs, func(a, b []int) bool { return false })
	ui.List(sig, func(i int) int { return i + 1 }, func(i int, _ ui.ListRow) {
		var sp []diffview.Span
		if i < len(pd.spans) {
			sp = pd.spans[i]
		}
		ln := pd.lines[i]
		ui.Row().Style(scCodeRow).Children(func() {
			ui.Text(strconv.Itoa(i+1)).Style(scLineNum, s.Font(sc.opts.MonoFont), s.TextColor(theme.Text3))
			ui.Spans(func() []ui.Span { return theme.CodeSpansTabs(ln, sp, sc.tabWidth()) }).Style(scLineTxt, s.Font(sc.opts.MonoFont))
		})
	}).RowHeight(22).Label("File preview").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(12, 0))
}

func formatBytes(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func uiCopyKey() string {
	if ui.Cmd == ui.Super {
		return "⇧⌘Return"
	}
	return "Ctrl+Shift+Enter"
}

func (sc *Screen) copyTarget() (previewData, MachineSource, bool) {
	pd := sc.preview.Get()
	ms := sc.Machines.Get()
	if sc.opts.OnCopy == nil || len(ms) != 2 || sc.Editing.Get() || pd.path == "" || pd.host != sc.Active.Get() || pd.loading || pd.err != "" {
		return pd, MachineSource{}, false
	}
	if sc.tree.sel.Get() == "" {
		return pd, MachineSource{}, false
	}
	it, _, selected := sc.tree.current()
	if !selected || it.Dir || it.path != pd.path {
		return pd, MachineSource{}, false
	}
	for i, src := range ms {
		if src.Host == pd.host && ms[1-i].Host != src.Host {
			return pd, ms[1-i], true
		}
	}
	return pd, MachineSource{}, false
}

func (sc *Screen) copyHint() string {
	if _, dst, ok := sc.copyTarget(); ok {
		return "Copy to " + dst.Label + " · " + uiCopyKey()
	}
	if len(sc.Machines.Get()) == 2 && sc.opts.OnCopy != nil && !sc.Editing.Get() {
		return "M switches machines. Space previews a file."
	}
	return "Drag a file onto a machine to copy it."
}
