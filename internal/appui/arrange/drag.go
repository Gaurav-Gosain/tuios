// Package arrange holds the rules for moving and resizing panes by touch:
// where a drag can drop a pane, what the preview shows, and which request
// makes the change. It draws nothing. Points and sizes are in the units of
// the screen the caller draws, all from one origin.
package arrange

import "strconv"

const (
	// Gap is the space between two panes.
	Gap = 8
	// MinW and MinH are the least size of a pane that a drag may make.
	MinW = 300
	MinH = 176

	edgeLeast = 44
	edgeMost  = 120
	slop      = 10
	sticky    = 10
)

// Point is a place on the screen.
type Point struct{ X, Y float32 }

// Rect is an area of the screen.
type Rect struct{ X, Y, W, H float32 }

func (r Rect) grow(by float32) Rect {
	return Rect{X: r.X - by, Y: r.Y - by, W: r.W + 2*by, H: r.H + 2*by}
}

func (r Rect) has(p Point) bool {
	return p.X >= r.X && p.X < r.X+r.W && p.Y >= r.Y && p.Y < r.Y+r.H
}

// Side is an edge of a pane, in the word that the daemon takes.
type Side string

// The sides.
const (
	Left  Side = "left"
	Right Side = "right"
	Up    Side = "up"
	Down  Side = "down"
)

// Sides are all sides, in the order a menu shows them.
var Sides = []Side{Left, Right, Up, Down}

// Kind is what a drop does.
type Kind int

const (
	// Nowhere is a place that takes no pane. A drop there changes nothing.
	Nowhere Kind = iota
	// Swap changes places with a pane.
	Swap
	// Beside goes to a side of a pane.
	Beside
	// ToWorkspace goes to another workspace of the session.
	ToWorkspace
	// ToSession goes to another session of the machine.
	ToSession
)

// Target is a place that a drag is over.
type Target struct {
	Kind      Kind
	Pane      string
	Side      Side
	Workspace int
	Session   string
	// Why says why the place does not take the pane, for a person. Kind is
	// then Nowhere.
	Why string
}

// Pane is the pane that moves.
type Pane struct {
	ID string
	// Host is the machine that runs it, when that is not the session's own.
	Host string
	// Loose is a floating, minimized or popup pane, or one in a rail.
	Loose               bool
	Popup, Scratch, TML bool
}

// Zone is a tab, a row or another thing outside the panes that stands for a
// workspace or a session.
type Zone struct {
	Rect Rect
	// Machine is empty for the machine of the pane, and Session for its
	// session.
	Machine, Session string
	Workspace        int
}

// Field is all that a drag can meet.
type Field struct {
	// Tree is the layout that Box shows.
	Tree *Tree
	Box  Rect
	// Fitted says that Tree is made for this screen and is not the layout of
	// the session. A pane then has no true sides to drop at.
	Fitted    bool
	Workspace int
	// Zones are in the order they are drawn. The last one is on top.
	Zones []Zone
}

// Drag is one drag of a pane by its title.
type Drag struct {
	Pane  Pane
	Field Field
	Over  Target
	// Live says that the finger went far enough. Until then it is a tap.
	Live  bool
	start Point
}

// Grab starts a drag at the place of the first touch.
func Grab(p Pane, f Field, at Point) *Drag { return &Drag{Pane: p, Field: f, start: at} }

// Move follows the finger and gives the place it is over. A place keeps the
// drag until the finger is clearly past its border, so the preview does not
// flicker.
func (d *Drag) Move(at Point) Target {
	if dx, dy := at.X-d.start.X, at.Y-d.start.Y; !d.Live && dx*dx+dy*dy < slop*slop {
		return Target{}
	}
	d.Live = true
	d.Over = d.Field.at(d.Pane, at, d.Over)
	return d.Over
}

// Preview is where the pane shows after a drop, or the place itself when that
// is outside the panes. It reports false when a drop changes nothing.
func (d *Drag) Preview() (Rect, bool) {
	switch d.Over.Kind {
	case Swap, Beside:
		r, ok := d.Field.After(d.Pane, d.Over).Frames(d.Field.Box)[d.Pane.ID]
		return r, ok
	case ToWorkspace, ToSession:
		for i := len(d.Field.Zones) - 1; i >= 0; i-- {
			if z := d.Field.Zones[i]; z.Machine == "" && z.Session == d.Over.Session && z.Workspace == d.Over.Workspace {
				return z.Rect, true
			}
		}
	}
	return Rect{}, false
}

// After is the layout after the pane went to t.
func (f Field) After(p Pane, t Target) *Tree {
	switch t.Kind {
	case Swap:
		return f.Tree.Swap(p.ID, t.Pane)
	case Beside:
		return f.Tree.Beside(p.ID, t.Pane, t.Side)
	case ToWorkspace, ToSession:
		return f.Tree.Without(p.ID)
	}
	return f.Tree
}

func (f Field) at(p Pane, at Point, was Target) Target {
	for i := len(f.Zones) - 1; i >= 0; i-- {
		z := f.Zones[i]
		t := f.zone(p, z)
		if z.Rect.has(at) || t == was && t != (Target{}) && z.Rect.grow(sticky).has(at) {
			return t
		}
	}
	frames := f.Tree.Frames(f.Box)
	over := ""
	for id, r := range frames {
		if r.has(at) {
			over = id
		}
	}
	if r, ok := frames[was.Pane]; ok && r.grow(sticky).has(at) {
		over = was.Pane
	}
	switch {
	case over == "" || over == p.ID:
		return Target{}
	case p.Loose:
		return Target{Why: "This pane is not in the layout."}
	}
	best, near := Target{Kind: Swap, Pane: over}, float32(1)
	for _, side := range Sides {
		t := Target{Kind: Beside, Pane: over, Side: side}
		far := depth(frames[over], side, at) / band(frames[over], side, was, over)
		if far < near && f.fits(p, t) {
			best, near = t, far
		}
	}
	if best.Kind == Beside && f.After(p, best).sameShape(f.Tree) {
		return Target{}
	}
	return best
}

func depth(r Rect, side Side, at Point) float32 {
	switch side {
	case Left:
		return at.X - r.X
	case Right:
		return r.X + r.W - at.X
	case Up:
		return at.Y - r.Y
	}
	return r.Y + r.H - at.Y
}

func band(r Rect, side Side, was Target, over string) float32 {
	size := r.H
	if side == Left || side == Right {
		size = r.W
	}
	b := min(max(size/4, edgeLeast), edgeMost, size/3)
	switch {
	case was.Pane != over:
	case was.Kind == Beside && was.Side == side:
		b += sticky
	case was.Kind == Swap:
		b -= sticky
	}
	return b
}

func (f Field) fits(p Pane, t Target) bool {
	if f.Fitted {
		return false
	}
	after := f.After(p, t).Frames(f.Box)
	a, b := after[p.ID], after[t.Pane]
	return min(a.W, b.W) >= MinW && min(a.H, b.H) >= MinH
}

func (f Field) zone(p Pane, z Zone) Target {
	switch {
	case z.Machine != "":
		return Target{Why: "A pane stays on its machine."}
	case z.Session == "" && z.Workspace == f.Workspace:
		return Target{}
	case p.Scratch:
		return Target{Why: "A scratch pane stays where it is."}
	case z.Session == "":
		return Target{Kind: ToWorkspace, Workspace: z.Workspace}
	case p.Popup:
		return Target{Why: "A popup stays in its session."}
	case p.Host != "":
		return Target{Why: "This pane runs on " + p.Host + ". It stays in its session."}
	case p.TML:
		return Target{Why: "This page stays in its session."}
	}
	return Target{Kind: ToSession, Session: z.Session, Workspace: z.Workspace}
}

// Choices are all places that take the pane, for a menu that does the same as
// the drag.
func (f Field) Choices(p Pane) []Target {
	var out []Target
	if !p.Loose {
		for _, id := range f.Tree.Leaves() {
			if id == p.ID {
				continue
			}
			out = append(out, Target{Kind: Swap, Pane: id})
			for _, side := range Sides {
				t := Target{Kind: Beside, Pane: id, Side: side}
				if f.fits(p, t) && !f.After(p, t).sameShape(f.Tree) {
					out = append(out, t)
				}
			}
		}
	}
	for _, z := range f.Zones {
		if t := f.zone(p, z); t.Kind != Nowhere {
			out = append(out, t)
		}
	}
	return out
}

// Text says what a drop does, for the preview, the menu and a screen reader.
// Name gives the name of a pane.
func (t Target) Text(name func(pane string) string) string {
	switch t.Kind {
	case Swap:
		return "Swap with " + name(t.Pane)
	case Beside:
		return map[Side]string{Left: "Left of ", Right: "Right of ", Up: "Above ", Down: "Below "}[t.Side] + name(t.Pane)
	case ToWorkspace:
		return "Move to workspace " + strconv.Itoa(t.Workspace)
	case ToSession:
		return "Move to " + t.Session
	}
	return t.Why
}

// Request is the verb of the daemon that puts the pane of session at t. Verb
// is empty when there is nothing to do.
func (t Target) Request(session, pane string) (verb string, params map[string]any) {
	params = map[string]any{"session": session, "window": pane}
	switch t.Kind {
	case Swap:
		params["with"] = t.Pane
		return "swap-window", params
	case Beside:
		params["beside"], params["side"], params["ratio"] = t.Pane, string(t.Side), 50
	case ToWorkspace:
		params["workspace"] = t.Workspace
	case ToSession:
		params["to_session"] = t.Session
		if t.Workspace != 0 {
			params["workspace"] = t.Workspace
		}
	default:
		return "", nil
	}
	return "move-window", params
}
