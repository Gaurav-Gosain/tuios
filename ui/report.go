package ui

import (
	"tuios.dev/cell"
	"tuios.dev/ui/hit"
)

// Privacy says what an agent may read of a part.
type Privacy uint8

const (
	// Shown parts give their label, value and items.
	Shown Privacy = iota
	// Secret parts give their kind and label. The value and the cells under
	// the part are masked.
	Secret
	// Hidden parts are left out of the tree. Their cells stay on the screen
	// text.
	Hidden
)

// Acts is the set of actions a part takes from an agent.
type Acts uint8

const (
	// CanPress parts act on a click, such as a button.
	CanPress Acts = 1 << iota
	// CanSelect parts pick one of their items.
	CanSelect
	// CanType parts take text.
	CanType
	// CanToggle parts flip between on and off.
	CanToggle
)

// NodeFlag is a state of a reported part.
type NodeFlag uint8

const (
	NodeFocused NodeFlag = 1 << iota
	NodeChecked
	NodeOpen
	NodeDisabled
)

// Item is one item of a part, such as a row of a list or a tab.
type Item struct {
	Label string
	// Rect is where the item is on screen. It is empty when the item is out
	// of view.
	Rect     cell.Rect
	Disabled bool
}

// Node is what a part tells an agent about itself while it draws. A part
// fills one only when the frame reports (Reporting), so a frame with no
// agent attached does no extra work.
type Node struct {
	// ID is the part's hit id. Name is the ref an agent uses. An empty
	// Name gives a ref made from the kind and the id.
	ID    hit.ID
	Name  string
	Kind  string
	Label string
	Value string
	Rect  cell.Rect
	Acts  Acts
	Flags NodeFlag
	// Privacy guards what an agent reads.
	Privacy Privacy
	// Items is the part's items, or the first of them when Total is larger.
	// The frame's reporter copies the slice, so a part may reuse it.
	Items []Item
	Total int
	// Cursor is the index of the selected item, or -1.
	Cursor int
	// Prev and Next are the keys that move the cursor when the item an agent
	// wants is out of view. Commit confirms the move, for a part that opens
	// first, such as a select. A part with Commit opens on a click.
	Prev, Next, Commit string
}

// Reporter takes the nodes parts report while they draw. ui/agent has one.
type Reporter interface {
	Report(f *Frame, n *Node)
}

// Reporting reports whether an agent reads this draw. A part checks it
// before it builds a Node.
func (f *Frame) Reporting() bool { return f.Reporter != nil }

// Report hands n to the frame's reporter, when there is one.
func (f *Frame) Report(n *Node) {
	if f.Reporter != nil {
		f.Reporter.Report(f, n)
	}
}
