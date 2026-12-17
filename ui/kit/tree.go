package kit

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/behavior"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

var (
	treeRow    = ui.DefineSlot("tree.row", ui.Spec{Bg: ui.Fill, Fg: ui.Ink})
	treeGuide  = ui.DefineSlot("tree.guide", ui.Spec{Bg: ui.Fill, Fg: ui.Border})
	treeChev   = ui.DefineSlot("tree.chevron", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	treeFolder = ui.DefineSlot("tree.icon.folder", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	treeFile   = ui.DefineSlot("tree.icon", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	treeBar    = ui.DefineSlot("tree.row.bar", ui.Spec{Bg: ui.Fill, Fg: ui.Ring})
	treeMark   = ui.DefineSlot("tree.mark", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Attrs: cell.Bold})
)

// Mark is the short mark at the end of a tree row, such as a git status.
type Mark struct {
	Text string
	Tone ui.Tone
}

// Tree is a tree view over behavior.Tree: indent guides, chevrons on
// branches, an icon and a label per row, and a marks column at the right.
// Children of a branch that opens fade in.
type Tree[K comparable] struct {
	behavior.Tree[K]
	// Source gives the tree's shape.
	Source behavior.TreeSource[K]
	// Label is the row text.
	Label func(k K) string
	// Icon is the row icon. Zero uses a folder for a branch and a file for
	// a leaf. Return -1 for no icon.
	Icon func(k K, open bool) rune
	// Mark is the row's mark. An empty Text draws none.
	Mark func(k K) Mark
	// ID names the tree in the hit map. Set it once.
	ID hit.ID
	// Focused draws the focus bar and the stronger selection.
	Focused bool
	// Scroll is the scroll state of the rows.
	Scroll behavior.Scroll

	opened  K
	openAt  time.Time
	fading  bool
	pending bool
	body    cell.Rect
	track   cell.Rect
	drag    bool
	grab    int
}

// Draw draws the visible rows in r.
func (t *Tree[K]) Draw(f *ui.Frame, r cell.Rect) {
	if r.Empty() || t.Source == nil {
		return
	}
	if t.Stale() {
		t.Build(t.Source)
	}
	if t.pending {
		t.pending, t.fading, t.openAt = false, f.Motion != motion.Off, f.Now
	}
	t.body = r
	t.Scroll.SetSize(t.Len(), r.H)
	at := t.Scroll.Shown(f.Now, f.Motion)
	if wt, ok := t.Scroll.Next(f.Now); ok {
		f.Wake(wt)
	}
	f.Region(hit.Region{Rect: r, ID: t.ID, Kind: hit.Area, Focusable: true})
	w := r.W
	t.track = cell.Rect{}
	if t.Scroll.Overflows() {
		w--
		t.track = cell.Rect{X: r.X + w, Y: r.Y, W: 1, H: r.H}
	}
	g := glyph(f)
	rows := t.Rows()
	openRow := -1
	alpha := 1.0
	if t.fading {
		d := motion.Fast
		if f.Motion == motion.Full {
			d = motion.Base
		}
		tw := motion.Tween{From: 0, To: 1, Start: t.openAt, Dur: d, Ease: motion.OutCubic}
		alpha = tw.At(f.Now)
		if tw.Done(f.Now) {
			t.fading = false
		} else if nt, ok := tw.Next(f.Now); ok {
			f.Wake(nt)
		}
		for i := range rows {
			if rows[i].Key == t.opened {
				openRow = i
				break
			}
		}
	}
	first := int(at + 0.5)
	for y := range r.H {
		i := first + y
		ry := r.Y + y
		row := cell.Rect{X: r.X, Y: ry, W: w, H: 1}
		if i >= len(rows) {
			f.Fill(row, f.Style(treeRow, 0))
			continue
		}
		tr := rows[i]
		id := t.ID.Sub(i)
		f.Region(hit.Region{Rect: row, ID: id, Kind: hit.Row, Index: i})
		var st token.State
		if f.Hovered(id) {
			st |= token.Hover
		}
		if i == t.Cursor {
			st |= token.Selected
			if t.Focused {
				st |= token.Focused
			}
		}
		fillRow(f, row, treeRow, st)
		prev := f.On(f.G, f.S|st)
		if st&(token.Selected|token.Focused) == token.Selected|token.Focused && !f.Flat() {
			f.Set(row.X, ry, g.bar, f.Style(treeBar, 0))
		}
		x := r.X + 2
		deco := f.S
		if f.Flat() {
			deco &^= token.Hover
		}
		guide := f.StyleOn(treeGuide, f.G, deco)
		if f.Flat() && st&token.Selected != 0 {
			guide = f.StyleOn(treeRow, f.G, deco)
		}
		for range tr.Depth {
			f.Set(x, ry, g.guide, guide)
			x += 2
		}
		if tr.Branch {
			ch := g.chevR
			if tr.Open {
				ch = g.chevD
			}
			f.Set(x, ry, ch, f.StyleOn(treeChev, f.G, deco))
		}
		x += 2
		ic := rune(0)
		if t.Icon != nil {
			ic = t.Icon(tr.Key, tr.Open)
		}
		if ic == 0 {
			ic = g.file
			if tr.Branch {
				ic = g.folder
				if tr.Open {
					ic = g.folderOpen
				}
			}
		}
		if ic > 0 {
			slot := treeFile
			if tr.Branch {
				slot = treeFolder
			}
			f.Set(x, ry, ic, f.StyleOn(slot, f.G, deco))
			x += 2
		}
		end := row.X + row.W - 2
		var mk Mark
		if t.Mark != nil {
			mk = t.Mark(tr.Key)
		}
		if mk.Text != "" {
			end -= f.TextR(end, ry, mk.Text, f.StyleOn(treeMark.Tone(mk.Tone), f.G, deco)) + 1
		}
		if t.Label != nil {
			textIn(f, x, ry, end-x, t.Label(tr.Key), f.Style(treeRow, 0), AlignStart)
		}
		f.Restore(prev)
		if alpha < 1 && openRow >= 0 && t.Under(i, openRow) {
			f.Fade(row, alpha)
		}
	}
	if t.Scroll.Overflows() {
		drawBar(f, t.track, &t.Scroll, at, t.drag, t.ID.Sub(-2))
	}
}

func (t *Tree[K]) fold(open bool) {
	if r, ok := t.Current(); ok && open && !r.Open {
		t.opened, t.pending = r.Key, true
	}
}

// Update handles keys and the pointer. Left and right fold, enter and a
// double click activate a leaf and fold a branch, and a click on a chevron
// folds. Moving the cursor returns Select with the row index.
func (t *Tree[K]) Update(ev ui.Event) ui.Action {
	switch ev.Kind {
	case ui.KeyEvent:
		switch ev.Key {
		case "up", "k":
			return t.moveTo(t.Cursor - 1)
		case "down", "j":
			return t.moveTo(t.Cursor + 1)
		case "pgup", "ctrl+b":
			return t.moveTo(t.Cursor - max(t.body.H-1, 1))
		case "pgdown", "ctrl+f":
			return t.moveTo(t.Cursor + max(t.body.H-1, 1))
		case "home", "g":
			return t.moveTo(0)
		case "end", "G":
			return t.moveTo(t.Len() - 1)
		case "left", "h":
			if t.Left() {
				t.Scroll.Reveal(t.Cursor, 1)
				return ui.Action{Kind: ui.Select, Index: t.Cursor}
			}
			return ui.Action{Kind: ui.Handled}
		case "right", "l":
			t.fold(true)
			if t.Right() {
				t.Scroll.Reveal(t.Cursor, 1)
				return ui.Action{Kind: ui.Select, Index: t.Cursor}
			}
			return ui.Action{Kind: ui.Handled}
		case "enter", "space":
			return t.activate()
		}
	case ui.MouseEvent:
		m := ev.Mouse
		if barMouse(&t.Scroll, m, t.track, &t.drag, &t.grab) {
			return ui.Action{Kind: ui.Handled}
		}
		if !inside(t.body, m.X, m.Y) {
			return ui.Action{}
		}
		if m.Action == ui.Wheel {
			return wheel(&t.Scroll, m)
		}
		if m.Action != ui.Press || m.Button != ui.Left {
			return ui.Action{}
		}
		i := t.Scroll.Offset + m.Y - t.body.Y
		if i < 0 || i >= t.Len() {
			return ui.Action{Kind: ui.Handled}
		}
		t.Cursor = i
		r := t.Rows()[i]
		chev := t.body.X + 2 + 2*r.Depth
		if r.Branch && (m.X >= chev && m.X <= chev+1 || m.Count >= 2) {
			t.fold(!r.Open)
			t.Toggle(r.Key)
			return ui.Action{Kind: ui.Select, Index: i}
		}
		if m.Count >= 2 {
			return ui.Action{Kind: ui.Activate, Index: i}
		}
		return ui.Action{Kind: ui.Select, Index: i}
	}
	return ui.Action{}
}

func (t *Tree[K]) activate() ui.Action {
	r, ok := t.Current()
	if !ok {
		return ui.Action{Kind: ui.Handled}
	}
	if r.Branch {
		t.fold(!r.Open)
		t.Toggle(r.Key)
		return ui.Action{Kind: ui.Handled}
	}
	return ui.Action{Kind: ui.Activate, Index: t.Cursor}
}

func (t *Tree[K]) moveTo(i int) ui.Action {
	if t.Len() == 0 {
		return ui.Action{Kind: ui.Handled}
	}
	t.Cursor = min(max(i, 0), t.Len()-1)
	t.Scroll.Reveal(t.Cursor, 1)
	return ui.Action{Kind: ui.Select, Index: t.Cursor}
}
