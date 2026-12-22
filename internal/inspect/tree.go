// Package inspect gives one shape to the trees tuios can show: the chrome
// tree the client builds for screen readers, and the tree a tuios.dev/ui app
// in a pane serves on its agent socket. The CLI prints it, diffs it and
// searches it, and the inspector draws it.
package inspect

import (
	"fmt"
	"hash/fnv"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"tuios.dev/ui/agent"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Rect is where a node is, in cells. For the chrome it is on the screen.
// For an app in a pane it is inside the pane.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Empty reports whether r covers no cell.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Contains reports whether the cell at x, y is inside r.
func (r Rect) Contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

func (r Rect) String() string {
	return strconv.Itoa(r.X) + "," + strconv.Itoa(r.Y) + " " + strconv.Itoa(r.W) + "x" + strconv.Itoa(r.H)
}

// Node is one part of a tree.
type Node struct {
	ID      string   `json:"id"`
	Role    string   `json:"role"`
	Name    string   `json:"name,omitempty"`
	Value   string   `json:"value,omitempty"`
	States  []string `json:"states,omitempty"`
	Actions []string `json:"actions,omitempty"`
	Rect    Rect     `json:"rect"`
	Kids    []Node   `json:"kids,omitempty"`
}

// Has reports whether the node has the state.
func (n *Node) Has(state string) bool { return slices.Contains(n.States, state) }

// Can reports whether the node takes the action.
func (n *Node) Can(action string) bool { return slices.Contains(n.Actions, action) }

// Tree is one tree at one moment. Pane is set for the tree of an app in a
// pane: the pane the app runs in.
type Tree struct {
	Source string `json:"source"`
	Pane   string `json:"pane,omitempty"`
	Focus  string `json:"focus,omitempty"`
	Root   Node   `json:"root"`
}

// Sources of a tree.
const (
	SourceChrome = "chrome"
	SourceApp    = "app"
)

// Actions a node can take.
const (
	ActPress  = "press"
	ActFocus  = "focus"
	ActSelect = "select"
	ActFill   = "fill"
	ActType   = "type"
	ActToggle = "toggle"
)

var chromeShown = []a11y.State{a11y.Focused, a11y.Selected, a11y.Active, a11y.Modal}

// FromA11y turns the chrome tree into an inspect tree. It keeps the states
// a person reads and drops the ones every node has.
func FromA11y(t a11y.Tree) Tree {
	return Tree{Source: SourceChrome, Focus: t.Focus, Root: fromA11y(&t.Root)}
}

func fromA11y(n *a11y.Node) Node {
	out := Node{ID: n.ID, Role: n.Role.String(), Name: n.Name,
		Rect: Rect{X: n.Rect.X, Y: n.Rect.Y, W: n.Rect.W, H: n.Rect.H}}
	for _, st := range chromeShown {
		if n.States.Has(st) {
			out.States = append(out.States, a11y.States(0).With(st).Names()...)
		}
	}
	switch n.Role {
	case a11y.RoleTerminal:
		out.Actions = []string{ActFocus, ActPress}
	case a11y.RoleListItem:
		out.Actions = []string{ActPress}
	}
	for i := range n.Kids {
		out.Kids = append(out.Kids, fromA11y(&n.Kids[i]))
	}
	return out
}

// Clean replaces the control and invisible characters in the parts of the
// tree that are shown as they are: ids, roles, states, actions and the focus.
// A name and a value are quoted when they are shown, so they stay whole.
// Call it on each tree that comes from another program.
func (t *Tree) Clean() {
	t.Pane, t.Focus = CleanText(t.Pane), CleanText(t.Focus)
	t.Walk(func(n *Node, _ int) bool {
		n.ID, n.Role = CleanText(n.ID), CleanText(n.Role)
		for i, s := range n.States {
			n.States[i] = CleanText(s)
		}
		for i, s := range n.Actions {
			n.Actions[i] = CleanText(s)
		}
		return true
	})
}

// CleanText returns s with each control and invisible character replaced by
// U+FFFD, so that the text can go to a terminal.
func CleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || invisible.Rune(r) {
			return utf8.RuneError
		}
		return r
	}, s)
}

// FromAgent turns the tree of a tuios.dev/ui app into an inspect tree. The
// parts sit under one root for the app. A part with items gets a node for
// each item. The tree is clean, as Clean leaves it.
func FromAgent(t *agent.Tree, pane string) Tree {
	root := Node{ID: "app", Role: "application", Rect: Rect{W: t.W, H: t.H}}
	for _, p := range t.Parts {
		n := Node{ID: p.Ref, Role: p.Kind, Name: p.Label, Value: p.Value, States: slices.Clone(p.State),
			Actions: slices.Clone(p.Actions), Rect: Rect{X: p.Rect[0], Y: p.Rect[1], W: p.Rect[2], H: p.Rect[3]}}
		if n.Name == p.Ref {
			n.Name = ""
		}
		if p.Ref == t.Focus && !n.Has("focused") {
			n.States = append(n.States, "focused")
		}
		for i, it := range p.Items {
			k := Node{ID: p.Ref + "#" + strconv.Itoa(i), Role: "item", Name: it}
			if i == p.Cursor {
				k.States = []string{"selected"}
			}
			n.Kids = append(n.Kids, k)
		}
		root.Kids = append(root.Kids, n)
	}
	out := Tree{Source: SourceApp, Pane: pane, Focus: t.Focus, Root: root}
	out.Clean()
	return out
}

// Walk calls fn for each node, parents first, with its depth. A false
// return skips the node's children.
func (t *Tree) Walk(fn func(n *Node, depth int) bool) {
	walk(&t.Root, 0, fn)
}

func walk(n *Node, depth int, fn func(*Node, int) bool) {
	if !fn(n, depth) {
		return
	}
	for i := range n.Kids {
		walk(&n.Kids[i], depth+1, fn)
	}
}

// Find returns the node with the id and the ids from the root down to it.
func (t *Tree) Find(id string) (*Node, []string, bool) {
	var path []string
	if n, ok := find(&t.Root, id, &path); ok {
		slices.Reverse(path)
		return n, path, true
	}
	return nil, nil, false
}

func find(n *Node, id string, path *[]string) (*Node, bool) {
	if n.ID == id {
		*path = append(*path, n.ID)
		return n, true
	}
	for i := range n.Kids {
		if f, ok := find(&n.Kids[i], id, path); ok {
			*path = append(*path, n.ID)
			return f, true
		}
	}
	return nil, false
}

// Path is the ids from the root down to the node, joined by a slash.
func (t *Tree) Path(id string) string {
	_, path, ok := t.Find(id)
	if !ok {
		return ""
	}
	return strings.Join(path, "/")
}

// At returns the deepest node that covers the cell at x, y. Of two siblings
// that cover it, the later one wins, as it is drawn on top.
func (t *Tree) At(x, y int) (*Node, bool) {
	return at(&t.Root, x, y)
}

func at(n *Node, x, y int) (*Node, bool) {
	for i := len(n.Kids) - 1; i >= 0; i-- {
		if f, ok := at(&n.Kids[i], x, y); ok {
			return f, true
		}
	}
	if n.Rect.Contains(x, y) {
		return n, true
	}
	return nil, false
}

// Search returns the nodes that match the query. "role:dialog" matches the
// role, "name:build" matches the name, and plain text matches the role, the
// name, the value or the id. The match ignores case.
func (t *Tree) Search(query string) []*Node {
	field, q := "", strings.ToLower(strings.TrimSpace(query))
	if f, rest, ok := strings.Cut(q, ":"); ok && (f == "role" || f == "name" || f == "id") {
		field, q = f, strings.TrimSpace(rest)
	}
	var out []*Node
	t.Walk(func(n *Node, _ int) bool {
		if n.Matches(field, q) {
			out = append(out, n)
		}
		return true
	})
	return out
}

// Matches reports whether the node matches q, already in lower case, in
// field: role, name, id, or any of them when field is empty.
func (n *Node) Matches(field, q string) bool {
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), q) }
	switch field {
	case "role":
		return has(n.Role)
	case "name":
		return has(n.Name)
	case "id":
		return has(n.ID)
	}
	return has(n.Role) || has(n.Name) || has(n.Value) || has(n.ID)
}

// Hash is a short fingerprint of the tree. Two trees with the same hash are
// the same.
func (t *Tree) Hash() string {
	b, _ := jsonx.Marshal(t)
	h := fnv.New64a()
	_, _ = h.Write(b)
	return strconv.FormatUint(h.Sum64(), 36)
}

// Label is the node on one line: its role, its name in quotes, and its value.
func (n *Node) Label() string {
	var b strings.Builder
	b.WriteString(n.Role)
	if n.Name != "" {
		b.WriteByte(' ')
		b.WriteString(strconv.Quote(n.Name))
	}
	if n.Value != "" {
		b.WriteString(" = ")
		b.WriteString(strconv.Quote(n.Value))
	}
	return b.String()
}

// WriteText writes the tree as text, one node per line, with guides that
// show the depth: role, name, id, rect, states and actions.
func (t *Tree) WriteText(w io.Writer) error {
	var b strings.Builder
	writeNode(&b, &t.Root, "", "")
	_, err := io.WriteString(w, b.String())
	return err
}

func writeNode(b *strings.Builder, n *Node, lead, indent string) {
	b.WriteString(lead)
	b.WriteString(Line(n))
	b.WriteByte('\n')
	for i := range n.Kids {
		if i == len(n.Kids)-1 {
			writeNode(b, &n.Kids[i], indent+"└─ ", indent+"   ")
		} else {
			writeNode(b, &n.Kids[i], indent+"├─ ", indent+"│  ")
		}
	}
}

// Line is the node as one line of the text tree.
func Line(n *Node) string {
	s := n.Label() + "  " + n.ID
	if !n.Rect.Empty() {
		s += "  " + n.Rect.String()
	}
	if len(n.States) > 0 {
		s += "  (" + strings.Join(n.States, ", ") + ")"
	}
	if len(n.Actions) > 0 {
		s += "  [" + strings.Join(n.Actions, " ") + "]"
	}
	return s
}

// Change is one difference between two trees. Field is added, removed,
// name, value, states, rect or focus. A focus change has no ID.
type Change struct {
	ID    string `json:"id,omitempty"`
	Field string `json:"field"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
}

func (c Change) String() string {
	switch c.Field {
	case "added":
		return "added " + c.ID + " (" + c.To + ")"
	case "removed":
		return "removed " + c.ID + " (" + c.From + ")"
	case "focus":
		return fmt.Sprintf("focus %s -> %s", orNone(c.From), orNone(c.To))
	}
	return fmt.Sprintf("%s %s: %q -> %q", c.ID, c.Field, c.From, c.To)
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

// Diff lists what changed from a to b, in the order of b's nodes, then the
// removed nodes, then the focus.
func Diff(a, b *Tree) []Change {
	old := map[string]*Node{}
	a.Walk(func(n *Node, _ int) bool { old[n.ID] = n; return true })
	var out []Change
	b.Walk(func(n *Node, _ int) bool {
		o, ok := old[n.ID]
		if !ok {
			out = append(out, Change{ID: n.ID, Field: "added", To: n.Label()})
			return true
		}
		delete(old, n.ID)
		if o.Name != n.Name {
			out = append(out, Change{ID: n.ID, Field: "name", From: o.Name, To: n.Name})
		}
		if o.Value != n.Value {
			out = append(out, Change{ID: n.ID, Field: "value", From: o.Value, To: n.Value})
		}
		if !slices.Equal(o.States, n.States) {
			out = append(out, Change{ID: n.ID, Field: "states", From: strings.Join(o.States, ", "), To: strings.Join(n.States, ", ")})
		}
		if o.Rect != n.Rect {
			out = append(out, Change{ID: n.ID, Field: "rect", From: o.Rect.String(), To: n.Rect.String()})
		}
		return true
	})
	a.Walk(func(n *Node, _ int) bool {
		if _, gone := old[n.ID]; gone {
			out = append(out, Change{ID: n.ID, Field: "removed", From: n.Label()})
		}
		return true
	})
	if a.Focus != b.Focus {
		out = append(out, Change{Field: "focus", From: a.Focus, To: b.Focus})
	}
	return out
}
