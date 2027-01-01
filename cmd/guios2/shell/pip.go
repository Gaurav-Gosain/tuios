package shell

import (
	"image"
	"slices"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	cells "github.com/Gaurav-Gosain/tuios/internal/layout"
)

const (
	pipLayer  = 930
	pipInset  = 10
	termPadX  = 22
	termPadY  = 18
	pipBorder = 1.5
)

type pip struct {
	st      *store.Store
	opts    *Options
	id      *ui.Signal[string]
	session string
	name    string
	focus   *ui.Signal[focusBox]
	boxed   *ui.Signal[focusBox]
	corner  cells.PiPCorner
	from    string
}

type focusBox struct {
	pane string
	rect layout.Rect
}

func newPiP(st *store.Store, opts *Options) *pip {
	return &pip{st: st, opts: opts, id: ui.NewSignal(""), focus: ui.NewSignal(focusBox{}), boxed: ui.NewSignal(focusBox{})}
}

type pipLook struct {
	id, name, host string
	gone, wanted   bool
}

func (t *pip) look() pipLook {
	id := t.id.Get()
	if id == "" {
		return pipLook{}
	}
	sess := t.st.Session(t.st.Selected.Get())
	if sess == nil || sess.ID != t.session {
		return pipLook{id: id}
	}
	on := t.st.WatchActive()
	l := pipLook{id: id, host: sess.Host, gone: true, wanted: on.Focus.Get() != id || !slices.Contains(on.Panes.Get(), id)}
	d := sess.Data.Get()
	for _, group := range [][]proto.Pane{d.Panes, d.Others, d.Minimized, d.Stacked, d.Scratch} {
		for i := range group {
			if group[i].ID == id {
				l.name, l.gone = group[i].PaneName(), false
			}
		}
	}
	for i := range d.Workspaces {
		if _, ok := d.Workspaces[i].PaneStatus[id]; ok {
			l.gone = false
		}
	}
	if l.name == "" {
		l.name = t.name
	}
	t.name = l.name
	return l
}

func (t *pip) notify(text string) {
	if t.st.Notify != nil {
		t.st.Notify(text)
	}
}

// TogglePiP pins the pane with the focus as the picture in picture, or takes
// the pinned one away.
func (sh *Shell) TogglePiP() {
	t := sh.pip
	if t.id.Peek() != "" {
		t.unpin()
		return
	}
	sess := t.st.Active()
	if sess == nil || sess.Focus.Peek() == "" || !slices.Contains(sess.Panes.Peek(), sess.Focus.Peek()) {
		t.notify("No pane has the focus. Focus a pane to pin it.")
		return
	}
	t.session, t.name = proto.BoxOwner(sess.ID), ""
	t.id.Set(sess.Focus.Peek())
	t.notify("Pinned " + t.look().name + ". Focus another pane to see it in the corner.")
}

// PinnedPane is the pane the picture in picture shows, "" for none.
func (sh *Shell) PinnedPane() string { return sh.pip.id.Peek() }

func (t *pip) unpin() {
	name := t.look().name
	t.id.Set("")
	t.notify("Unpinned " + name + ".")
}

func (t *pip) jump() {
	sess := t.st.Session(t.session)
	id := t.id.Peek()
	if sess == nil || id == "" {
		return
	}
	here := slices.ContainsFunc(sess.Data.Peek().Minimized, func(p proto.Pane) bool { return p.ID == id })
	if !here {
		t.st.FocusPane(sess.ID, id)
	}
	if here || t.st.Pane(id) == nil {
		t.st.RestorePane(sess.ID, id)
	}
}

func (t *pip) over(sess *store.Session, res *ui.Memo[layout.Result], origin func() ui.Point) {
	if t == nil {
		return
	}
	into := t.focus
	if origin != nil {
		into = t.boxed
	}
	box := func() focusBox {
		id := sess.Focus.Get()
		r := res.Get().Rects[id]
		if origin != nil {
			at := origin()
			r.X, r.Y = r.X+at.X, r.Y+at.Y
		}
		return focusBox{id, r}
	}
	ui.Current().Post(func() { into.Set(ui.Untrack(box)) })
	ui.Watch(box, func(now, _ focusBox) { into.Set(now) })
}

func (t *pip) keepClear(cw, ch float32) image.Rectangle {
	sess := t.st.Session(t.session)
	if sess == nil || t.opts.CursorLine == nil {
		return image.Rectangle{}
	}
	at := t.focus.Get()
	if box := t.st.Session(sess.Box.Get()); box != nil {
		sess, at = box, t.boxed.Get()
	}
	r := at.rect
	if sess.Focus.Get() != at.pane {
		return image.Rectangle{}
	}
	row, width, ok := t.opts.CursorLine(at.pane)
	if !ok || r.W <= 0 {
		return image.Rectangle{}
	}
	head := float32(theme.PaneHeader)
	if r.H < layout.FullHeaderAt || r.W < 190 {
		head = layout.ThinHeader
	}
	top := r.Y + head + termPadY + float32(row)*ch
	edge := float32(theme.PaneOuter + pipInset)
	return image.Rect(int(r.X/cw), int((top-edge)/ch), int((r.X+termPadX+float32(width)*cw+edge)/cw)+1, int((top+ch+edge-1)/ch)+1)
}

func (t *pip) box(size func() ui.Size, grid func() [2]int) layout.Rect {
	g := grid()
	sz := size()
	w, h := sz.Width-2*theme.PaneOuter, sz.Height-theme.PaneOuter
	if g[0] <= 0 || g[1] <= 0 || w <= 0 || h <= 0 {
		return layout.Rect{}
	}
	cw, ch := t.opts.CellWidth(), t.opts.LineHeight()
	var conf config.PiPConfig
	if t.opts.PiP != nil {
		conf = t.opts.PiP()
	}
	cols, rows := conf.SizeIn(g[0], g[1])
	region := image.Rect(0, 0, g[0], g[1])
	want, least := image.Pt(cols, rows), image.Pt(config.PiPMinWidth, config.PiPMinHeight)
	first := cells.PiPCornerNamed(conf.CornerName())
	if name := conf.CornerName(); t.from != name {
		t.from, t.corner = name, first
	}
	corner, ok := cells.PlacePiP(region, want, least, t.corner, first, t.keepClear(cw, ch))
	if !ok {
		return layout.Rect{}
	}
	t.corner = corner
	b, _ := cells.PiPBox(region, want, least, corner)
	r := layout.Rect{X: float32(b.Min.X) * cw, Y: float32(b.Min.Y) * ch, W: float32(b.Dx()) * cw, H: float32(b.Dy()) * ch}
	edge := float32(theme.PaneOuter) + pipInset
	switch corner {
	case cells.PiPBottomRight, cells.PiPTopRight:
		r.X = w - edge - r.W
	case cells.PiPTopCenter, cells.PiPBottomCenter:
		r.X = (w - r.W) / 2
	default:
		r.X = edge
	}
	r.Y = h - edge - r.H
	if corner == cells.PiPTopLeft || corner == cells.PiPTopRight || corner == cells.PiPTopCenter {
		r.Y = float32(theme.PaneHeader) + pipInset
	}
	r.X += theme.PaneOuter
	return r
}

func (t *pip) view(size func() ui.Size, grid func() [2]int) {
	if t == nil || t.opts.Glance == nil || grid == nil {
		return
	}
	look := ui.NewMemo(t.look)
	ui.Watch(look.Get, func(l, prev pipLook) {
		switch {
		case l.id == "":
		case t.st.Selected.Peek() != t.session:
			t.id.Set("")
		case l.gone:
			t.id.Set("")
			t.notify(prev.name + " closed. The picture-in-picture view is off.")
		}
	})
	ui.DynamicOn(func() string {
		if l := look.Get(); l.wanted && !l.gone {
			return l.id
		}
		return ""
	}, func(id string) {
		if id == "" {
			return
		}
		t.card(look, size, grid)
	})
}

func (t *pip) card(look *ui.Memo[pipLook], size func() ui.Size, grid func() [2]int) {
	l := look.Peek()
	box := ui.NewMemo(func() layout.Rect { return t.box(size, grid) })
	if t.opts.Unwatch != nil {
		ui.OnCleanup(t.opts.Unwatch)
	}
	p := t.st.Pane(l.id)
	if p == nil {
		p = &store.Pane{ID: l.id}
	}
	name := func() string { return look.Get().name }
	ui.Column().Style(s.Position(s.Absolute), s.Radius(theme.PaneRadius), s.Overflow(s.Clip), s.ZIndex(pipLayer),
		s.BorderWidth(pipBorder), s.BorderColor(theme.FocusLine), s.Background(theme.Pane), lifted,
		s.Left(func() float32 { return box.Get().X }), s.Top(func() float32 { return box.Get().Y }),
		s.Width(func() float32 { return box.Get().W }), s.Height(func() float32 { return box.Get().H }),
	).Hidden(func() bool { return box.Get().W <= 0 }).Children(func() {
		slot.PinnedHeader(p, t.st, name)
		ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Margin(pipInset, pipInset+2)).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Overflow(s.Clip)).Children(func() {
				t.opts.Glance(l.host, l.id, func() ui.Size {
					b := box.Get()
					return ui.Size{Width: b.W - 2*(pipInset+2+pipBorder), Height: b.H - slot.PinnedHeight - 2*(pipInset+pipBorder)}
				})
			})
		})
		ui.ButtonBase().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Cursor(s.CursorPointer)).
			KeepFocus().Label("Go to the pinned pane").Tooltip("Go to this pane").OnClick(t.jump).Children(func() {})
		slot.PinnedClose(t.unpin)
	})
}
