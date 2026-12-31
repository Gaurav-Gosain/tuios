package client

import (
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	splitVertical   = 1
	splitHorizontal = 2
)

func (k *stateKeeper) readTree(name string, ws int) treeInfo {
	return session.ReadArrangeTree(k.c.verb, name, ws, gridOf(ws))
}

func workspaceLayout(ti treeInfo, paneIDs []string) *proto.Layout {
	if ti.Tree == nil || ti.Tree.Root == nil {
		return nil
	}
	shown := make(map[string]bool, len(paneIDs))
	for _, id := range paneIDs {
		shown[id] = true
	}
	l := fromTree(ti.Tree.Root, ti.Leaves, shown)
	if l == nil || l.Leaf() {
		return nil
	}
	return l
}

func fromTree(n *session.SerializedBSPNode, leaves map[int]string, shown map[string]bool) *proto.Layout {
	if n == nil {
		return nil
	}
	if n.Left == nil && n.Right == nil {
		id := leaves[n.WindowID]
		if id == "" || !shown[id] {
			return nil
		}
		return &proto.Layout{Pane: id}
	}
	a, b := fromTree(n.Left, leaves, shown), fromTree(n.Right, leaves, shown)
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	r := n.SplitRatio
	if r <= 0 || r >= 1 {
		r = 0.5
	}
	return &proto.Layout{Row: n.SplitType != splitHorizontal, Ratio: r, A: a, B: b}
}

func (k *stateKeeper) layoutOf(sid, name string, wins []windowRow, focus string, ti *treeInfo, placements *[]func()) *proto.Layout {
	k.mu.Lock()
	prev := k.prevFocus[sid]
	k.prevFocus[sid] = focus
	ps := k.pending[sid]
	k.mu.Unlock()
	asked := ps.at.After(time.Now().Add(-5 * time.Second))
	if !ti.UseTree {
		if ti.After = prev; !contains(ids(wins), prev) {
			ti.After = ""
		}
		if ti.Mode() != modeScroll {
			return nil
		}
		t := ids(tiled(wins))
		beside := k.columnBefore(sid, ti.WS, t, focus)
		if asked && contains(t, ps.target) {
			beside = ps.target
		}
		if !slices.ContainsFunc(ti.LS.Scroll.Columns, func(c session.SerializedScrollColumn) bool { return contains(c.Windows, focus) }) {
			ti.After = beside
		}
		return nil
	}
	if ti.TUI && ti.ZoomByTUI != "" {
		focus = ti.ZoomByTUI
	}
	pc := session.PlaceContext{Prev: prev}
	if asked {
		pc.Asked, pc.Target, pc.Side = true, ps.target, ps.side
	}
	k.mu.Lock()
	pc.Slots = maps.Clone(k.floated)
	k.mu.Unlock()
	tree, leaves, changed, put := session.PlaceMissing(*ti, wins, focus, pc)
	if len(put) > 0 {
		k.mu.Lock()
		delete(k.pending, sid)
		for _, id := range put {
			delete(k.floated, id)
		}
		k.mu.Unlock()
	}
	slots := pc.Slots
	pc.Slots = nil
	for _, id := range put {
		if slot, ok := slots[id]; ok {
			if pc.Slots == nil {
				pc.Slots = map[string]session.FloatSlot{}
			}
			pc.Slots[id] = slot
		}
	}
	if changed && !ti.TUI && !tree.IsEmpty() {
		place := func() { k.placeInDaemon(name, ti, pc, tree, leaves) }
		if placements != nil && len(wins) == 1 {
			*placements = append(*placements, place)
		} else {
			place()
		}
	}
	shown := make(map[string]bool, len(wins))
	for _, w := range tiled(wins) {
		shown[w.ID] = true
	}
	var l *proto.Layout
	if st := session.SessionTree(tree); st != nil {
		l = fromTree(st.Root, leaves, shown)
	}
	if l == nil || l.Leaf() {
		return nil
	}
	k.mu.Lock()
	k.layouts[sid] = l
	k.mu.Unlock()
	return l.Clone()
}

func (k *stateKeeper) columnBefore(sid string, ws int, tiled []string, focus string) string {
	at := onWorkspace(sid, ws)
	k.mu.Lock()
	defer k.mu.Unlock()
	had := k.column[at]
	if had != "" && !contains(tiled, had) {
		cols := k.trees[sid].LS.Scroll.Columns
		was := slices.IndexFunc(cols, func(c session.SerializedScrollColumn) bool { return contains(c.Windows, had) })
		left := slices.DeleteFunc(slices.Clone(cols), func(c session.SerializedScrollColumn) bool {
			return !slices.ContainsFunc(c.Windows, func(id string) bool { return id != had && contains(tiled, id) })
		})
		had = ""
		if len(left) > 0 && was >= 0 {
			w := left[min(max(was-1, 0), len(left)-1)].Windows
			had = w[slices.IndexFunc(w, func(id string) bool { return contains(tiled, id) })]
		}
	}
	k.column[at] = had
	if contains(tiled, focus) {
		k.column[at] = focus
	}
	return had
}

type pendingSplit struct {
	target string
	side   string
	at     time.Time
}

func workspaceList(counts map[int]*proto.Workspace, shown int, ti treeInfo) []proto.Workspace {
	if counts[shown] == nil {
		counts[shown] = &proto.Workspace{N: shown, Status: proto.Idle}
	}
	order := make([]int, 0, ti.NumWS)
	seen := map[int]bool{}
	for _, n := range ti.WSOrder {
		if !seen[n] {
			seen[n] = true
			order = append(order, n)
		}
	}
	for n := 1; n <= max(ti.NumWS, 9); n++ {
		if !seen[n] {
			seen[n] = true
			order = append(order, n)
		}
	}
	var out []proto.Workspace
	for _, n := range order {
		if w := counts[n]; w != nil {
			w.Name = ti.WSNames[n]
			out = append(out, *w)
		}
	}
	return out
}

func statusRank(s proto.Status) int {
	switch s {
	case proto.Waiting:
		return 4
	case proto.Failed:
		return 3
	case proto.Working:
		return 2
	case proto.Idle:
		return 1
	}
	return 0
}

func ids(wins []windowRow) []string {
	out := make([]string, len(wins))
	for i, w := range wins {
		out[i] = w.ID
	}
	return out
}

// AutoSplitDown reports which way a split that names no side splits pane:
// down (true) or to the right, as layoutOf will put the new pane in the
// workspace's tree. ok is false when the split tree does not lay the
// workspace out (master-stack, scrolling, floating), where a new pane takes
// no side of the one it splits.
func (c *Client) AutoSplitDown(sid, pane string) (down, ok bool) {
	c.st.mu.Lock()
	ti, have := c.st.trees[sid]
	c.st.mu.Unlock()
	if !have || !ti.UseTree {
		return false, false
	}
	tree, leaves, nums := ti.BSPTree()
	bounds, gap := ti.Bounds(), ti.LS.Gap
	n := session.LeafNumber(leaves, nums, pane)
	if !tree.HasWindow(n) {
		tree.InsertMissing([]int{n}, bounds, gap)
	}
	return tree.NextSplitDirection(n, bounds, gap) == "H", true
}

func (k *stateKeeper) placeInDaemon(name string, ti *treeInfo, pc session.PlaceContext, tree *layout.BSPTree, leaves map[int]string) {
	if !noArrange.Load() {
		args := map[string]any{"session": name, "workspace": ti.WS, "op": "place", "target": pc.Prev}
		if pc.Asked {
			args["asked"], args["target"], args["mode"] = true, pc.Target, pc.Side
		}
		if len(pc.Slots) > 0 {
			args["slots"] = pc.Slots
		}
		g := gridOf(ti.WS)
		args["cols"], args["rows"] = g.W, g.H
		_, err := k.c.arrangeVerb(args)
		var old *OldDaemonError
		if !errors.As(err, &old) {
			return
		}
		noArrange.Store(true)
	}
	_, _ = k.c.verb("set-layout-tree", map[string]any{"session": name, "workspace": ti.WS, "tree": session.SessionTree(tree), "leaves": leaves})
}
