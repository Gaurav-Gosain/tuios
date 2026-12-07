package session

import (
	"errors"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
)

func (e *engine) stackOp(p ArrangeParams) error {
	if e.ti.Mode() != ArrangeModeBSP {
		return errors.New("panes stack in the split layout only")
	}
	rows := e.stackRows()
	id := p.Pane
	if id == "" {
		id = e.focus
	}
	w := stackRow(rows, id)
	if w == nil {
		return errors.New("no pane " + id + " on this workspace")
	}
	switch p.Op {
	case "stack":
		return e.stackJoin(rows, w, stackRow(rows, p.Target))
	case "stack.open":
		return e.stackOpen(rows, w)
	}
	return e.unstack(rows, w)
}

func (e *engine) stackRows() []WindowRow {
	raw, err := e.call("list-windows", map[string]any{"session": e.name})
	if err != nil {
		return nil
	}
	var wl struct {
		Windows []WindowRow `json:"windows"`
	}
	_ = jsonx.Unmarshal(raw, &wl)
	var out []WindowRow
	for _, w := range wl.Windows {
		if w.Workspace == e.ti.WS && !w.Scratch && w.Rail == "" {
			out = append(out, w)
		}
	}
	return out
}

func stackRow(rows []WindowRow, id string) *WindowRow {
	for i := range rows {
		if id != "" && rows[i].ID == id {
			return &rows[i]
		}
	}
	return nil
}

// StackMembers is the panes of the stack key in their order.
func StackMembers(rows []WindowRow, key string) []WindowRow {
	if key == "" {
		return nil
	}
	var v []WindowRow
	for _, w := range rows {
		if w.Stack == key {
			v = append(v, w)
		}
	}
	slices.SortStableFunc(v, func(a, b WindowRow) int { return a.StackIndex - b.StackIndex })
	return v
}

func stackOpenMember(members []WindowRow) *WindowRow {
	for i := range members {
		if !members[i].Minimized {
			return &members[i]
		}
	}
	return nil
}

func (e *engine) setStack(id, key string, index int, minimized *bool) error {
	args := map[string]any{"session": e.name, "window": id, "stack": key, "stack_index": index}
	if minimized != nil {
		args["minimized"] = *minimized
	}
	_, err := e.call("set-window", args)
	return err
}

func (e *engine) shownTree() (*layout.BSPTree, map[int]string, map[string]int) {
	t, leaves, nums := e.ti.BSPTree()
	var ids []int
	for _, w := range ArrangeTiled(e.wins) {
		ids = append(ids, LeafNumber(leaves, nums, w.ID))
	}
	t.PruneTo(ids)
	t.InsertMissing(ids, e.ti.Bounds(), e.ti.LS.Gap)
	return t, leaves, nums
}

func (e *engine) focusPane(id string) {
	e.result.Focus = id
	_, _ = e.call("focus-window", map[string]any{"session": e.name, "window": id})
}

func (e *engine) stackJoin(rows []WindowRow, b, a *WindowRow) error {
	switch {
	case a == nil:
		return errors.New("stack needs target, the pane whose stack the pane joins")
	case a.ID == b.ID:
		return errors.New("a pane cannot stack with itself")
	case a.Floating || b.Floating:
		return errors.New("a floating pane does not stack: only tiled panes do")
	case b.Stack != "" && b.Stack == a.Stack:
		return nil
	case b.Stack != "":
		return errors.New("pane " + b.ID + " is in another stack: take it out first")
	case b.Minimized:
		return errors.New("pane " + b.ID + " is minimized")
	case a.Minimized && a.Stack == "":
		return errors.New("pane " + a.ID + " is minimized")
	}
	key := a.Stack
	members := StackMembers(rows, key)
	open := stackOpenMember(members)
	if key == "" {
		key = a.ID
		if err := e.setStack(a.ID, key, 0, nil); err != nil {
			return err
		}
		members, open = []WindowRow{*a}, a
	}
	if open == nil {
		return errors.New("the stack of " + a.ID + " has no open pane")
	}
	next := 0
	for _, m := range members {
		next = max(next, m.StackIndex+1)
	}
	t, leaves, nums := e.shownTree()
	hide := true
	if err := e.setStack(b.ID, key, next, &hide); err != nil {
		return err
	}
	if e.focus == b.ID {
		e.focusPane(open.ID)
	}
	if n, ok := nums[b.ID]; ok && t.HasWindow(n) {
		t.RemoveWindow(n)
		return e.writeTree(t, leaves)
	}
	return nil
}

func (e *engine) stackOpen(rows []WindowRow, w *WindowRow) error {
	if w.Stack == "" {
		return errors.New("pane " + w.ID + " is not in a stack")
	}
	if !w.Minimized {
		e.focusPane(w.ID)
		return nil
	}
	open := stackOpenMember(StackMembers(rows, w.Stack))
	if open == nil {
		return errors.New("the stack of " + w.ID + " has no open pane")
	}
	t, leaves, nums := e.shownTree()
	n, ok := nums[open.ID]
	if !ok || !t.ReplaceWindow(n, LeafNumber(leaves, nums, w.ID)) {
		return errors.New("the stack of " + w.ID + " has no tile")
	}
	hide, show := true, false
	if err := e.setStack(open.ID, open.Stack, open.StackIndex, &hide); err != nil {
		return err
	}
	if err := e.setStack(w.ID, w.Stack, w.StackIndex, &show); err != nil {
		return err
	}
	if err := e.writeTree(t, leaves); err != nil {
		return err
	}
	e.focusPane(w.ID)
	return nil
}

func (e *engine) unstack(rows []WindowRow, w *WindowRow) error {
	if w.Stack == "" {
		return errors.New("pane " + w.ID + " is not in a stack")
	}
	members := StackMembers(rows, w.Stack)
	open := stackOpenMember(members)
	t, leaves, nums := e.shownTree()
	show := false
	if !w.Minimized {
		next := stackNearestHidden(members, w.ID)
		if next == nil {
			return e.stackLeave(members, w)
		}
		n, ok := nums[w.ID]
		if !ok || !t.ReplaceWindow(n, LeafNumber(leaves, nums, next.ID)) {
			return errors.New("the stack of " + w.ID + " has no tile")
		}
		if err := e.setStack(next.ID, next.Stack, next.StackIndex, &show); err != nil {
			return err
		}
		open = next
	}
	if err := e.stackLeave(members, w); err != nil {
		return err
	}
	at := 0
	if open != nil {
		at = nums[open.ID]
	}
	t.InsertWindowWithPreselection(LeafNumber(leaves, nums, w.ID), at, layout.PreselectionDown, e.ti.Bounds(), e.ti.LS.Gap)
	if err := e.writeTree(t, leaves); err != nil {
		return err
	}
	e.focusPane(w.ID)
	return nil
}

func stackNearestHidden(members []WindowRow, id string) *WindowRow {
	at := slices.IndexFunc(members, func(m WindowRow) bool { return m.ID == id })
	for i := 1; i < len(members); i++ {
		for _, j := range []int{at + i, at - i} {
			if j >= 0 && j < len(members) && members[j].Minimized {
				return &members[j]
			}
		}
	}
	return nil
}

func (e *engine) stackLeave(members []WindowRow, w *WindowRow) error {
	show := false
	if err := e.setStack(w.ID, "", 0, &show); err != nil {
		return err
	}
	var rest []WindowRow
	for _, m := range members {
		if m.ID != w.ID {
			rest = append(rest, m)
		}
	}
	if len(rest) == 1 {
		return e.setStack(rest[0].ID, "", 0, &show)
	}
	return nil
}
