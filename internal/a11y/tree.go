// Package a11y holds the chrome tree a screen reader reads: the panes, the
// open panel and its rows, and the messages to speak. The app builds it from
// its own state, and a bridge such as atspi hands it to the desktop.
package a11y

// Role is what a node is. The values are the AT-SPI role numbers, so a
// bridge passes them through.
type Role uint32

// The roles the chrome uses.
const (
	RoleDialog      Role = 16
	RoleFrame       Role = 23
	RoleListItem    Role = 32
	RoleMenu        Role = 33
	RoleMenuItem    Role = 35
	RoleTerminal    Role = 60
	RoleApplication Role = 75
	RoleList        Role = 31
)

// State is one state bit. The values are the AT-SPI state numbers.
type State uint8

// The states the chrome uses.
const (
	Active     State = 1
	Enabled    State = 8
	Focusable  State = 11
	Focused    State = 12
	Modal      State = 16
	Selectable State = 22
	Selected   State = 23
	Sensitive  State = 24
	Showing    State = 25
	Visible    State = 30
)

// States is a set of State bits.
type States uint64

// With returns s with each of the given states set.
func (s States) With(st ...State) States {
	for _, v := range st {
		s |= 1 << v
	}
	return s
}

// Has reports whether st is set.
func (s States) Has(st State) bool { return s&(1<<st) != 0 }

// Rect is where a node is on the screen, in cells.
type Rect struct {
	X, Y, W, H int
}

// Contains reports whether the cell at x, y is inside r.
func (r Rect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Node is one part of the tree. ID stays the same while the part is on
// screen, so a bridge keeps one object for it from frame to frame.
type Node struct {
	ID   string
	Role Role
	// TextReady distinguishes an empty pane from one the app could not read.
	TextReady bool
	Name      string
	Desc      string
	States    States
	Rect      Rect
	Kids      []Node
	// Pos is the node's place among its peers, such as "Pane 2 of 3". A
	// bridge speaks it with the name when the focus moves.
	Pos string
	// Text is the text a pane shows, one line per row, and Caret is the
	// offset of the cursor in it, in runes. Only the focused pane fills
	// them. Top is the number of the first row counted from the start of the
	// history, so a bridge can tell a scroll from a change, and -1 on the
	// alternate screen.
	Text  string
	Caret int
	Top   int64
}

var roleNames = map[Role]string{
	RoleDialog:      "dialog",
	RoleFrame:       "frame",
	RoleListItem:    "list item",
	RoleMenu:        "menu",
	RoleMenuItem:    "menu item",
	RoleTerminal:    "terminal",
	RoleApplication: "application",
	RoleList:        "list",
}

// String is the role's name, as a screen reader says it.
func (r Role) String() string {
	if s, ok := roleNames[r]; ok {
		return s
	}
	return "unknown"
}

var stateNames = []struct {
	st   State
	name string
}{
	{Focused, "focused"}, {Selected, "selected"}, {Active, "active"}, {Modal, "modal"},
	{Focusable, "focusable"}, {Selectable, "selectable"}, {Enabled, "enabled"},
	{Sensitive, "sensitive"}, {Showing, "showing"}, {Visible, "visible"},
}

// Names lists the states that are set, the ones a person cares about first.
func (s States) Names() []string {
	var out []string
	for _, n := range stateNames {
		if s.Has(n.st) {
			out = append(out, n.name)
		}
	}
	return out
}

// Tree is the chrome at one frame. Focus is the ID of the node the keyboard
// is on. Say holds messages that appeared since the last tree. Output holds
// the lines the focused pane printed since the last tree, and More counts
// the new lines that Output leaves out. Own reports that the host terminal
// has the desktop focus and that Focus is where the next key goes, so a bridge
// can take the reader's focus. It is false while the keyboard is on something
// the tree does not hold, and Away tells apart a terminal that lost the focus.
type Tree struct {
	Root   Node
	Focus  string
	Say    []string
	Output []string
	More   int
	Own    bool
	Away   bool
}

// Find returns the node with the given ID and its parent's ID.
func (t *Tree) Find(id string) (n *Node, parent string, ok bool) {
	if t.Root.ID == id {
		return &t.Root, "", true
	}
	return find(&t.Root, id)
}

func find(p *Node, id string) (*Node, string, bool) {
	for i := range p.Kids {
		k := &p.Kids[i]
		if k.ID == id {
			return k, p.ID, true
		}
		if n, par, ok := find(k, id); ok {
			return n, par, true
		}
	}
	return nil, "", false
}
