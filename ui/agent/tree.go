// Package agent tells an AI agent what a tuios/ui app shows and lets it act
// on the parts by ref. Parts report themselves while they draw (ui.Node). A
// Link records a draw only when an agent asks, so an app with no agent
// attached does no extra work. Snapshot gives the parts as a tree and the
// screen as text. Act runs a step through the same input a person gives: a
// click or keys, so the model decides what the step means.
package agent

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
)

// Tree is one snapshot: the parts on screen and the screen as text.
type Tree struct {
	// Seq is the Agent number of the last agent event the frame followed.
	Seq    uint64   `json:"seq"`
	W      int      `json:"w"`
	H      int      `json:"h"`
	Focus  string   `json:"focus,omitempty"`
	Parts  []Part   `json:"parts"`
	Screen []string `json:"screen,omitempty"`

	nodes []ui.Node
}

// Part is one part of the tree.
type Part struct {
	Ref     string   `json:"ref"`
	Kind    string   `json:"kind"`
	Label   string   `json:"label,omitempty"`
	Value   string   `json:"value,omitempty"`
	State   []string `json:"state,omitempty"`
	Actions []string `json:"actions,omitempty"`
	Items   []string `json:"items,omitempty"`
	Total   int      `json:"total,omitempty"`
	Cursor  int      `json:"cursor"`
	Rect    [4]int   `json:"rect"`
}

// Recorder is a ui.Reporter that keeps the nodes of one draw.
type Recorder struct {
	nodes  []ui.Node
	before []int
}

// Reset empties the recorder for a new draw. It keeps its memory.
func (r *Recorder) Reset() {
	r.nodes = r.nodes[:0]
	r.before = r.before[:0]
}

// Report keeps a copy of n.
func (r *Recorder) Report(f *ui.Frame, n *ui.Node) {
	if n.Privacy == ui.Hidden {
		return
	}
	c := *n
	c.Items = slices.Clone(n.Items)
	if c.Privacy == ui.Secret {
		c.Value, c.Items = "", nil
	}
	r.nodes = append(r.nodes, c)
	k := 0
	if f.Hits != nil {
		k = len(f.Hits.Regions())
	}
	r.before = append(r.before, k)
}

// Tree builds the snapshot of the draw that just ended in f.
func (r *Recorder) Tree(f *ui.Frame) Tree {
	t := Tree{Seq: f.Seen, W: f.Buf.W, H: f.Buf.H, nodes: slices.Clone(r.nodes), Parts: make([]Part, 0, len(r.nodes))}
	scope := -1
	if f.Hits != nil {
		for i, rg := range f.Hits.Regions() {
			if rg.Kind == hit.Scope {
				scope = i
			}
		}
	}
	seen := make(map[string]int, len(t.nodes))
	for i := range t.nodes {
		n := &t.nodes[i]
		n.Name = Ref(n)
		seen[n.Name] = 0
	}
	for i := range t.nodes {
		n := &t.nodes[i]
		baseRef := n.Name
		ref := baseRef
		k := seen[baseRef] + 1
		if k > 1 {
			for {
				ref = baseRef + "." + strconv.Itoa(k)
				if _, reserved := seen[ref]; !reserved {
					break
				}
				k++
			}
		}
		seen[baseRef] = k
		n.Name = ref
		p := part(n)
		if r.before[i] <= scope {
			p.State = append(p.State, "blocked")
			p.Actions = nil
		}
		if f.Focus != 0 && n.ID == f.Focus || n.Flags&ui.NodeFocused != 0 {
			t.Focus = ref
		}
		t.Parts = append(t.Parts, p)
	}
	t.Screen = screen(f.Buf, t.nodes)
	return t
}

// Ref is the ref of n: its Name, or its kind and hit id.
func Ref(n *ui.Node) string {
	if n.Name != "" {
		return n.Name
	}
	return fmt.Sprintf("%s-%08x", n.Kind, uint32(n.ID))
}

func part(n *ui.Node) Part {
	p := Part{Ref: n.Name, Kind: n.Kind, Label: n.Label, Value: n.Value, Total: n.Total, Cursor: n.Cursor,
		Rect: [4]int{n.Rect.X, n.Rect.Y, n.Rect.W, n.Rect.H}}
	if n.Privacy == ui.Secret {
		p.State = append(p.State, "secret")
	}
	for _, s := range []struct {
		f    ui.NodeFlag
		name string
	}{{ui.NodeFocused, "focused"}, {ui.NodeChecked, "checked"}, {ui.NodeOpen, "open"}, {ui.NodeDisabled, "disabled"}} {
		if n.Flags&s.f != 0 {
			p.State = append(p.State, s.name)
		}
	}
	for _, a := range []struct {
		a    ui.Acts
		name string
	}{{ui.CanPress, "press"}, {ui.CanSelect, "select"}, {ui.CanType, "type"}, {ui.CanType, "fill"}, {ui.CanToggle, "toggle"}} {
		if n.Acts&a.a != 0 {
			p.Actions = append(p.Actions, a.name)
		}
	}
	for _, it := range n.Items {
		p.Items = append(p.Items, it.Label)
	}
	if p.Total == len(p.Items) {
		p.Total = 0
	}
	return p
}

func screen(b *cell.Buffer, nodes []ui.Node) []string {
	var masks []cell.Rect
	for i := range nodes {
		if nodes[i].Privacy == ui.Secret {
			masks = append(masks, nodes[i].Rect)
		}
	}
	out := make([]string, b.H)
	var sb strings.Builder
	sb.Grow(b.W)
	hasMasks := len(masks) > 0
	for y := range b.H {
		sb.Reset()
		row := b.Row(y)
		for x, c := range row {
			if c.Width == 0 {
				continue
			}
			if hasMasks && masked(masks, x, y) {
				sb.WriteByte('*')
				continue
			}
			switch {
			case c.Flags&cell.FlagCluster != 0:
				sb.WriteString(b.Tab.ClusterOf(c.Rune))
			case c.Rune == 0:
				sb.WriteByte(' ')
			case c.Rune < 0x80:
				sb.WriteByte(byte(c.Rune))
			default:
				sb.WriteRune(rune(c.Rune))
			}
		}
		out[y] = strings.TrimRight(sb.String(), " ")
	}
	return out
}

func masked(rs []cell.Rect, x, y int) bool {
	for _, r := range rs {
		if x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
			return true
		}
	}
	return false
}

// Text is the tree as plain text: one line per part, its items under it,
// then the screen.
func (t *Tree) Text() string {
	var b strings.Builder
	var num [24]byte
	b.Write(strconv.AppendInt(num[:0], int64(t.W), 10))
	b.WriteByte('x')
	b.Write(strconv.AppendInt(num[:0], int64(t.H), 10))
	if t.Focus != "" {
		b.WriteString(" focus ")
		b.WriteString(t.Focus)
	}
	b.WriteByte('\n')
	for _, p := range t.Parts {
		b.WriteString(p.Kind)
		b.WriteByte(' ')
		b.WriteString(p.Ref)
		if p.Label != "" && p.Label != p.Ref {
			b.WriteByte(' ')
			b.Write(strconv.AppendQuote(num[:0], p.Label))
		}
		if p.Value != "" || p.Kind == "input" {
			b.WriteString(" = ")
			b.Write(strconv.AppendQuote(num[:0], p.Value))
		}
		if len(p.State) > 0 {
			b.WriteString(" (")
			for i, s := range p.State {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(s)
			}
			b.WriteByte(')')
		}
		if len(p.Actions) > 0 {
			b.WriteString(" [")
			for i, a := range p.Actions {
				if i > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(a)
			}
			b.WriteByte(']')
		}
		b.WriteByte('\n')
		for i, it := range p.Items {
			if i == p.Cursor {
				b.WriteString("  > ")
			} else {
				b.WriteString("    ")
			}
			b.WriteString(it)
			b.WriteByte('\n')
		}
		if p.Total > len(p.Items) {
			b.WriteString("    and ")
			b.Write(strconv.AppendInt(num[:0], int64(p.Total-len(p.Items)), 10))
			b.WriteString(" more\n")
		}
	}
	if len(t.Screen) > 0 {
		b.WriteString("--- screen\n")
		for _, l := range t.Screen {
			b.WriteString(l)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func (t *Tree) node(ref string) (*ui.Node, int, bool) {
	for i := range t.nodes {
		if t.nodes[i].Name == ref {
			return &t.nodes[i], i, true
		}
	}
	return nil, -1, false
}
