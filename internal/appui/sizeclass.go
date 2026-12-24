package appui

// WidthClass is a window's width class.
type WidthClass int

// The width classes, by width in dp.
const (
	// Compact is under 600: a phone in portrait, a folded outer screen.
	Compact WidthClass = iota
	// Medium is 600 to 839: an unfolded phone in portrait, a small tablet.
	Medium
	// Expanded is 840 to 1199: a tablet in landscape, a DeX window.
	Expanded
	// Large is 1200 to 1599.
	Large
	// ExtraLarge is 1600 and up.
	ExtraLarge
)

// WidthClassOf is the class of a width in dp.
func WidthClassOf(w float32) WidthClass {
	switch {
	case w < 600:
		return Compact
	case w < 840:
		return Medium
	case w < 1200:
		return Expanded
	case w < 1600:
		return Large
	}
	return ExtraLarge
}

// ShortHeight is the height in dp under which a window is compact in
// height: a phone in landscape.
const ShortHeight = 480

const twoPanes = 700

// Posture is how a foldable is held.
type Posture int

// The postures.
const (
	// Flat is a phone, a tablet, or a foldable open flat or shut.
	Flat Posture = iota
	// Tabletop is half open with the hinge across.
	Tabletop
	// Book is half open with the hinge down the middle.
	Book
)

// Rect is a box in dp.
type Rect struct{ X, Y, W, H float32 }

// Empty reports whether the box has no area.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Window is what a layout reads about the window: its size in dp, the
// hinge, and the input the device has.
type Window struct {
	W, H float32
	// Hinge is the fold's bounds, empty when there is no fold.
	Hinge Rect
	// Separating is set when the hinge hides what is under it.
	Separating bool
	Posture    Posture
	// Keyboard is set when a hardware keyboard is attached.
	Keyboard bool
	// Pointer is set when a mouse or trackpad is present.
	Pointer bool
}

// Nav is the kind of navigation a layout shows.
type Nav int

// The navigation kinds.
const (
	// NavTabs is the floating bottom bar: Inbox, Sessions, Machines and
	// Settings.
	NavTabs Nav = iota
	// NavRail is the rail at the side, with icons only.
	NavRail
	// NavRailLabels is the rail with labels.
	NavRailLabels
)

// Layout is how a window shows the app.
type Layout struct {
	Width WidthClass
	// Short is set for a window compact in height.
	Short bool
	Nav   Nav
	// Regions is how many columns show at once: 1 is a stack of screens, 2
	// is the list and the item, 3 adds the thread or Inbox item at the
	// right.
	Regions int
	// List is the width of the list column when Regions is 2 or more.
	List float32
	// Panes is how many panes the stage shows: 1, 2, or 0 for the
	// session's whole layout tree.
	Panes int
	// Resize is set when a drag on a pane edge resizes the layout tree.
	Resize bool
	// KeyBar is set when the key bar shows, and KeyBarRows is its rows.
	KeyBar     bool
	KeyBarRows int
	// First and Second are the halves of a window split at a fold. Both are
	// empty when the window is not split.
	First, Second Rect
}

// LayoutFor is the layout of a window. It reads the size class, never the
// device.
func LayoutFor(w Window) Layout {
	l := Layout{Width: WidthClassOf(w.W), Short: w.H < ShortHeight, Regions: 1, Panes: 1, KeyBar: !w.Keyboard, KeyBarRows: 2}
	switch l.Width {
	case Compact:
		l.Nav = NavTabs
	case Medium:
		l.Nav, l.Regions, l.List = NavRail, 2, MediumList
		if w.W >= twoPanes {
			l.Panes = 2
		}
	case Expanded:
		l.Nav, l.Regions, l.List, l.Panes = NavRail, 3, ListWidth, 0
		l.Resize = true
	default:
		l.Nav, l.Regions, l.List, l.Panes = NavRailLabels, 3, ListWidth, 0
		l.Resize = true
	}
	if l.Short {
		l.KeyBarRows = 1
		if l.Nav == NavTabs {
			l.Nav = NavRail
		}
	}
	if !l.KeyBar {
		l.KeyBarRows = 0
	}
	l.First, l.Second = splitAtHinge(w)
	if !l.First.Empty() && w.Posture == Book {
		l.Regions = max(l.Regions, 2)
	}
	return l
}

func splitAtHinge(w Window) (Rect, Rect) {
	h := w.Hinge
	if (h.W <= 0 && h.H <= 0) || (w.Posture == Flat && !w.Separating) {
		return Rect{}, Rect{}
	}
	if h.W < h.H {
		return Rect{0, 0, h.X, w.H}, Rect{h.X + h.W, 0, w.W - h.X - h.W, w.H}
	}
	return Rect{0, 0, w.W, h.Y}, Rect{0, h.Y + h.H, w.W, w.H - h.Y - h.H}
}
