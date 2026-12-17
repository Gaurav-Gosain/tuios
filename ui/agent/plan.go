package agent

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

// Step is one action on one part: press, select, type, fill or toggle.
// Select takes an item label or #N for the item at index N. Type adds the
// text at the end of the value. Fill replaces the value.
type Step struct {
	Ref    string   `json:"ref"`
	Action string   `json:"action"`
	Args   []string `json:"args,omitempty"`
}

// ErrNoPart is the error for a ref that is not on the screen.
var ErrNoPart = errors.New("no part with this ref is on the screen")

// Plan turns s into the input a person gives for it: clicks and keys. The
// events have no Agent number. Link sets it.
func Plan(t *Tree, s Step) ([]ui.Event, error) {
	n, i, ok := t.node(s.Ref)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrNoPart, s.Ref)
	}
	if t.blocked(i) {
		return nil, fmt.Errorf("%s is under a dialog: close the dialog first", s.Ref)
	}
	if n.Flags&ui.NodeDisabled != 0 {
		return nil, fmt.Errorf("%s is disabled", s.Ref)
	}
	need := map[string]ui.Acts{"press": ui.CanPress, "select": ui.CanSelect, "type": ui.CanType, "fill": ui.CanType, "toggle": ui.CanToggle}
	a, known := need[s.Action]
	switch {
	case !known:
		return nil, fmt.Errorf("unknown action %q: use press, select, type, fill or toggle", s.Action)
	case n.Acts&a == 0:
		return nil, fmt.Errorf("%s %s does not take %s", n.Kind, s.Ref, s.Action)
	}
	switch s.Action {
	case "press", "toggle":
		return click(nil, n.Rect), nil
	case "select":
		if len(s.Args) == 0 {
			return nil, errors.New("select needs an item: a label or #N")
		}
		return choose(n, strings.Join(s.Args, " "))
	}
	return typeText(n, strings.Join(s.Args, " "), s.Action == "fill"), nil
}

func (t *Tree) blocked(i int) bool {
	for _, st := range t.Parts[i].State {
		if st == "blocked" {
			return true
		}
	}
	return false
}

func click(evs []ui.Event, r cell.Rect) []ui.Event {
	x, y := r.X+r.W/2, r.Y+r.H/2
	return append(evs,
		ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Left, Action: ui.Press, Count: 1}},
		ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Left, Action: ui.Release}})
}

func item(n *ui.Node, want string) (int, error) {
	if rest, ok := strings.CutPrefix(want, "#"); ok {
		i, err := strconv.Atoi(rest)
		if err != nil || i < 0 || i >= max(n.Total, len(n.Items)) {
			return -1, fmt.Errorf("no item %s", want)
		}
		return i, nil
	}
	for i, it := range n.Items {
		if it.Label == want {
			return i, nil
		}
	}
	for i, it := range n.Items {
		if strings.EqualFold(it.Label, want) {
			return i, nil
		}
	}
	return -1, fmt.Errorf("no item %q", want)
}

func choose(n *ui.Node, want string) ([]ui.Event, error) {
	to, err := item(n, want)
	if err != nil {
		return nil, err
	}
	if to < len(n.Items) && n.Items[to].Disabled {
		return nil, fmt.Errorf("item %q is disabled", want)
	}
	var evs []ui.Event
	cur := max(n.Cursor, 0)
	switch {
	case n.Commit != "":
		if n.Flags&ui.NodeOpen == 0 {
			evs = click(evs, n.Rect)
		}
	case to < len(n.Items) && !n.Items[to].Rect.Empty():
		return click(nil, n.Items[to].Rect), nil
	case n.Flags&ui.NodeFocused == 0:
		r := n.Rect
		if cur < len(n.Items) && !n.Items[cur].Rect.Empty() {
			r = n.Items[cur].Rect
		}
		evs = click(evs, r)
		cur = under(n, r, cur)
	}
	key, step := n.Next, 1
	if to < cur {
		key, step = n.Prev, -1
	}
	if key == "" && to != cur {
		return nil, fmt.Errorf("item %q is out of view", want)
	}
	for i := cur; i != to; i += step {
		if j := i + step; j < len(n.Items) && n.Items[j].Disabled {
			continue
		}
		evs = append(evs, ui.Key(key))
	}
	if n.Commit != "" {
		evs = append(evs, ui.Key(n.Commit))
	}
	return evs, nil
}

func under(n *ui.Node, r cell.Rect, cur int) int {
	x, y := r.X+r.W/2, r.Y+r.H/2
	for i, it := range n.Items {
		if x >= it.Rect.X && x < it.Rect.X+it.Rect.W && y >= it.Rect.Y && y < it.Rect.Y+it.Rect.H {
			return i
		}
	}
	return cur
}

func typeText(n *ui.Node, text string, replace bool) []ui.Event {
	var evs []ui.Event
	if n.Flags&ui.NodeFocused == 0 {
		evs = click(evs, n.Rect)
	}
	evs = append(evs, ui.Key("end"))
	if replace {
		evs = append(evs, ui.Key("ctrl+u"))
	}
	for _, r := range text {
		switch r {
		case ' ':
			evs = append(evs, ui.Key("space"))
		case '\n':
			evs = append(evs, ui.Key("enter"))
		case '\t':
			evs = append(evs, ui.Key("tab"))
		default:
			evs = append(evs, ui.Key(string(r)))
		}
	}
	return evs
}
