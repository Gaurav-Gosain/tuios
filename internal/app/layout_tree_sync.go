package app

import (
	"math"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func (m *OS) treeOpsOn() bool {
	return m.IsDaemonSession && m.DaemonClient != nil
}

func (m *OS) localLeafNames() func(int) string {
	owner := make(map[int]string, len(m.WindowToBSPID))
	for id, n := range m.WindowToBSPID {
		owner[n] = id
	}
	return func(n int) string { return owner[n] }
}

func wireTree(tree *layout.BSPTree) *session.SerializedBSPTree {
	if tree == nil || tree.IsEmpty() {
		return nil
	}
	s := tree.Serialize()
	return &session.SerializedBSPTree{
		Root:         convertBSPNode(s.Root),
		AutoScheme:   s.AutoScheme,
		DefaultRatio: s.DefaultRatio,
	}
}

func (m *OS) treeKeys() map[int]string {
	name := m.localLeafNames()
	keys := make(map[int]string, len(m.WorkspaceTrees))
	for ws, tree := range m.WorkspaceTrees {
		if k := session.TreeKey(wireTree(tree), name); k != "" {
			keys[ws] = k
		}
	}
	return keys
}

func (m *OS) noteSessionTrees() {
	m.treeSeen = m.treeKeys()
	m.treeDerived = nil
}

func (m *OS) unsentTree(ws int, key string) bool {
	return key != m.treeSeen[ws] && key != m.treeDerived[ws]
}

func (m *OS) unsentTrees() map[int]bool {
	out := make(map[int]bool)
	for ws, key := range m.treeKeysWithEmpty() {
		if m.unsentTree(ws, key) {
			out[ws] = true
		}
	}
	return out
}

func (m *OS) noteDerivedTrees(unsentBefore map[int]bool) {
	for ws, key := range m.treeKeysWithEmpty() {
		if unsentBefore[ws] || !m.unsentTree(ws, key) {
			continue
		}
		if m.treeSeen[ws] == "" {
			continue
		}
		if m.treeDerived == nil {
			m.treeDerived = make(map[int]string)
		}
		m.treeDerived[ws] = key
	}
}

func (m *OS) treeKeysWithEmpty() map[int]string {
	keys := m.treeKeys()
	for ws := range m.treeSeen {
		if _, ok := keys[ws]; !ok {
			keys[ws] = ""
		}
	}
	return keys
}

func (m *OS) bspLeafIDFast(n int) string {
	if id, ok := m.BSPIDToWindowID[n]; ok && m.WindowToBSPID[id] == n {
		return id
	}
	for id, v := range m.WindowToBSPID {
		if v == n {
			return id
		}
	}
	return ""
}

func (h *treeHash128) mixU64(v uint64) {
	h.a = (h.a ^ v) * 1099511628211
	h.b = (h.b ^ (v*0x9e3779b97f4a7c15 + 0x517cc1b727220a95)) * 1099511628211
}

func (h *treeHash128) mixStr(s string) {
	a, b := h.a, h.b
	for i := 0; i < len(s); i++ {
		c := uint64(s[i])
		a = (a ^ c) * 1099511628211
		b = (b ^ (c + uint64(i)*31)) * 1099511628211
	}
	h.a = a * 1099511628211
	h.b = b * 1099511628211
}

func bspTreeHash(tree *layout.BSPTree, m *OS) treeHash128 {
	if tree == nil || tree.Root == nil {
		return treeHash128{}
	}
	h := treeHash128{a: 14695981039346656037, b: 0x6a09e667f3bcc908}
	h.mixU64(uint64(tree.AutoScheme) + 1)
	h.mixU64(math.Float64bits(tree.DefaultRatio))
	hashBSPNodeFast(&h, tree.Root, m)
	return h
}

func hashBSPNodeFast(h *treeHash128, n *layout.TileNode, m *OS) {
	if n == nil {
		h.mixU64(1)
		return
	}
	if n.Left == nil && n.Right == nil {
		h.mixU64(2)
		if m != nil {
			if id := m.bspLeafIDFast(n.WindowID); id != "" {
				h.mixStr(id)
				return
			}
		}
		h.mixU64(3)
		h.mixU64(uint64(n.WindowID))
		return
	}
	h.mixU64(4)
	h.mixU64(uint64(n.SplitType))
	h.mixU64(math.Float64bits(n.SplitRatio))
	hashBSPNodeFast(h, n.Left, m)
	hashBSPNodeFast(h, n.Right, m)
}

func (m *OS) sendTreeOps() bool {
	if !m.AutoTiling {
		return true
	}
	if m.treeSeen == nil {
		m.treeSeen = make(map[int]string)
	}
	dirty := false
	for ws, tree := range m.WorkspaceTrees {
		h := bspTreeHash(tree, m)
		seen := m.treeSeen[ws]
		derived := m.treeDerived[ws]
		memo := findWSMemo(m.syncScratch.treeMemo, ws)
		if memo == nil || memo.hash != h || memo.seen != seen || memo.derived != derived {
			dirty = true
			break
		}
	}
	if !dirty {
		for ws, seen := range m.treeSeen {
			if seen != "" && m.WorkspaceTrees[ws] == nil && m.unsentTree(ws, "") {
				dirty = true
				break
			}
		}
	}
	if !dirty {
		return true
	}
	name := m.localLeafNames()
	workspaces := make([]int, 0, len(m.WorkspaceTrees))
	for k := range m.WorkspaceTrees {
		workspaces = append(workspaces, k)
	}
	slices.Sort(workspaces)
	for ws := range m.treeSeen {
		if _, ok := m.WorkspaceTrees[ws]; !ok {
			workspaces = append(workspaces, ws)
		}
	}
	for _, ws := range workspaces {
		raw := m.WorkspaceTrees[ws]
		tree := wireTree(raw)
		key := session.TreeKey(tree, name)
		if !m.unsentTree(ws, key) {
			if raw != nil {
				m.syncScratch.treeMemo = setWSMemo(m.syncScratch.treeMemo, wsHashMemo{ws: ws, hash: bspTreeHash(raw, m), seen: m.treeSeen[ws], derived: m.treeDerived[ws]})
			}
			continue
		}
		var leaves map[int]string
		if tree != nil {
			leaves = make(map[int]string)
			collectLeaves(tree.Root, name, leaves)
		}
		base := 0
		if !m.treeAnswerUser[ws] {
			base = m.treeAnswerBase
		}
		if err := m.DaemonClient.SendLayoutTree(ws, tree, leaves, base); err != nil {
			m.LogError("Failed to send the layout of workspace %d to the daemon: %v", ws, err)
			return false
		}
		if key == "" {
			delete(m.treeSeen, ws)
			m.syncScratch.treeMemo = deleteWSMemo(m.syncScratch.treeMemo, ws)
		} else {
			m.treeSeen[ws] = key
			m.syncScratch.treeMemo = setWSMemo(m.syncScratch.treeMemo, wsHashMemo{ws: ws, hash: bspTreeHash(raw, m), seen: key})
		}
		delete(m.treeDerived, ws)
	}
	return true
}

func collectLeaves(n *session.SerializedBSPNode, name func(int) string, into map[int]string) {
	if n == nil {
		return
	}
	if n.Left == nil && n.Right == nil {
		if id := name(n.WindowID); id != "" {
			into[n.WindowID] = id
		}
		return
	}
	collectLeaves(n.Left, name, into)
	collectLeaves(n.Right, name, into)
}

func (m *OS) bspRectsOffTree() bool {
	if !m.AutoTiling || !m.UseBSPLayout || m.UseScrollingLayout || m.zoomedWindow() != nil {
		return false
	}
	tree := m.WorkspaceTrees[m.CurrentWorkspace]
	if tree == nil || tree.IsEmpty() {
		return false
	}
	layouts := tree.ApplyLayout(m.GetBSPBounds(), m.separatorGap())
	for _, w := range m.Windows {
		if w == nil || w.Workspace != m.CurrentWorkspace || w.Minimized || w.IsFloating {
			continue
		}
		rect, ok := layouts[m.GetWindowIntID(w.ID)]
		if !ok {
			return true
		}
		if x, y, width, height := m.layoutSlotOf(w); x != rect.X || y != rect.Y || width != rect.W || height != rect.H {
			return true
		}
	}
	return false
}

func (m *OS) layoutSlotOf(w *terminal.Window) (x, y, width, height int) {
	x, y, width, height = m.dragSlotOf(w)
	for _, anim := range m.Animations {
		if anim != nil && anim.Window == w && !anim.Complete {
			x, y, width, height = anim.EndX, anim.EndY, anim.EndWidth, anim.EndHeight
		}
	}
	return x, y, width, height
}

func (m *OS) laidOutOffState(byID map[string]*session.WindowState) bool {
	for _, w := range m.Windows {
		if w == nil || w.Workspace != m.CurrentWorkspace || w.Minimized || w.IsFloating {
			continue
		}
		ws := byID[w.ID]
		if ws == nil {
			continue
		}
		if x, y, width, height := m.layoutSlotOf(w); x != ws.X || y != ws.Y || width != ws.Width || height != ws.Height {
			return true
		}
	}
	return false
}

func (m *OS) adoptSessionTrees(state *session.SessionState) (replacedOnScreen bool) {
	if !state.AutoTiling {
		return false
	}
	if m.treeSeen == nil {
		m.treeSeen = make(map[int]string)
	}
	present := make(map[string]bool, len(m.Windows))
	for _, w := range m.Windows {
		present[w.ID] = true
	}
	sessionName := session.SessionTreeNames(state)
	toLocal := func(n int) (int, bool) {
		id := sessionName(n)
		if id == "" || !present[id] {
			return 0, false
		}
		return m.GetWindowIntID(id), true
	}

	workspaces := make(map[int]bool)
	for ws := range state.WorkspaceTrees {
		workspaces[ws] = true
	}
	for ws := range m.WorkspaceTrees {
		workspaces[ws] = true
	}
	for ws := range m.treeSeen {
		workspaces[ws] = true
	}
	wsKeys := make([]int, 0, len(workspaces))
	for k := range workspaces {
		wsKeys = append(wsKeys, k)
	}
	slices.Sort(wsKeys)
	for _, ws := range wsKeys {
		name := m.localLeafNames()
		local := session.TreeKey(wireTree(m.WorkspaceTrees[ws]), name)
		if m.unsentTree(ws, local) && (m.treeSeen[ws] != "" || state.WorkspaceTrees[ws] == nil) {
			continue
		}
		delete(m.treeDerived, ws)
		wire := session.RemapTree(state.WorkspaceTrees[ws], toLocal)
		key := session.TreeKey(wire, m.localLeafNames())
		if key == "" {
			delete(m.treeSeen, ws)
		} else {
			m.treeSeen[ws] = key
		}
		if key == local {
			continue
		}
		if ws == m.CurrentWorkspace {
			replacedOnScreen = true
		}
		if m.WorkspaceTrees == nil {
			m.WorkspaceTrees = make(map[int]*layout.BSPTree)
		}
		if wire == nil {
			m.WorkspaceTrees[ws] = nil
			continue
		}
		m.WorkspaceTrees[ws] = (&layout.SerializedBSPTree{
			Root:         convertSessionBSPNode(wire.Root),
			AutoScheme:   wire.AutoScheme,
			DefaultRatio: wire.DefaultRatio,
		}).Deserialize()
	}
	return replacedOnScreen
}
