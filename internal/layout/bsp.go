package layout

import (
	"slices"
	"sync/atomic"
)

var nodeIDCounter atomic.Uint64

// SplitType represents the direction of a split in the BSP tree
type SplitType int

const (
	SplitNone       SplitType = iota // Leaf node (contains a window)
	SplitVertical                    // Left/Right children (vertical divider)
	SplitHorizontal                  // Top/Bottom children (horizontal divider)
)

// String returns a string representation of the split type
func (s SplitType) String() string {
	switch s {
	case SplitNone:
		return "none"
	case SplitVertical:
		return "vertical"
	case SplitHorizontal:
		return "horizontal"
	default:
		return "unknown"
	}
}

// AutoScheme determines how new windows are automatically inserted
type AutoScheme int

const (
	// SchemeLongestSide splits along the longest dimension of the target area
	SchemeLongestSide AutoScheme = iota
	// SchemeAlternate alternates between vertical and horizontal splits
	SchemeAlternate
	// SchemeSpiral creates a spiral pattern (like bspwm's default)
	SchemeSpiral
	// SchemeSmartSplit chooses split direction based on focused window aspect ratio:
	// width > height*2 -> vertical (side by side), height > width -> horizontal (stacked),
	// otherwise alternates based on split depth.
	SchemeSmartSplit
	// SchemeColumns lays every auto-inserted window out as a new full-height
	// column and keeps all columns the same width. It is the ultrawide scheme:
	// the tree only ever grows sideways on its own, and the vertical ratios are
	// recomputed after every insert and remove so N columns each get 1/N of the
	// width. A forced top/bottom split (ctrl+b -) still stacks inside a column,
	// and a stacked pane does not make its column any wider.
	SchemeColumns
)

// String returns a string representation of the auto scheme
func (s AutoScheme) String() string {
	switch s {
	case SchemeLongestSide:
		return "longest_side"
	case SchemeAlternate:
		return "alternate"
	case SchemeSpiral:
		return "spiral"
	case SchemeSmartSplit:
		return "smart_split"
	case SchemeColumns:
		return "columns"
	default:
		return "unknown"
	}
}

// SchemeCycle is the order cycle_tiling_scheme steps through.
var SchemeCycle = []AutoScheme{SchemeSpiral, SchemeLongestSide, SchemeAlternate, SchemeSmartSplit, SchemeColumns}

// Next is the scheme after s in SchemeCycle.
func (s AutoScheme) Next() AutoScheme {
	return SchemeCycle[(slices.Index(SchemeCycle, s)+1)%len(SchemeCycle)]
}

// ParseAutoScheme parses a string into an AutoScheme
func ParseAutoScheme(s string) AutoScheme {
	switch s {
	case "alternate":
		return SchemeAlternate
	case "spiral":
		return SchemeSpiral
	case "smart_split":
		return SchemeSmartSplit
	case "columns":
		return SchemeColumns
	default:
		return SchemeLongestSide
	}
}

// PreselectionDir represents a direction for preselection
type PreselectionDir int

const (
	PreselectionNone PreselectionDir = iota
	PreselectionLeft
	PreselectionRight
	PreselectionUp
	PreselectionDown
)

// Rect represents a rectangle with position and size
type Rect struct {
	X, Y, W, H int
}

// TileNode represents a node in the binary space partition tree.
// Internal nodes have Left and Right children and define a split.
// Leaf nodes have a WindowID and represent an actual window.
type TileNode struct {
	ID         uint64    // Unique identifier for the node
	Parent     *TileNode // Parent node (nil for root)
	Left       *TileNode // Left/Top child (nil for leaf nodes)
	Right      *TileNode // Right/Bottom child (nil for leaf nodes)
	WindowID   int       // Window ID (-1 for internal nodes)
	SplitType  SplitType // How this node splits its space
	SplitRatio float64   // Position of split (0.0-1.0), 0.5 = middle
}

func newNodeID() uint64 {
	return nodeIDCounter.Add(1)
}

// NewLeafNode creates a new leaf node for a window
func NewLeafNode(windowID int) *TileNode {
	return &TileNode{
		ID:         newNodeID(),
		WindowID:   windowID,
		SplitType:  SplitNone,
		SplitRatio: 0.5,
	}
}

// NewInternalNode creates a new internal node with the given split
func NewInternalNode(splitType SplitType, ratio float64, left, right *TileNode) *TileNode {
	node := &TileNode{
		ID:         newNodeID(),
		WindowID:   -1,
		SplitType:  splitType,
		SplitRatio: ratio,
		Left:       left,
		Right:      right,
	}
	if left != nil {
		left.Parent = node
	}
	if right != nil {
		right.Parent = node
	}
	return node
}

// IsLeaf returns true if this is a leaf node (contains a window)
func (n *TileNode) IsLeaf() bool {
	return n.SplitType == SplitNone
}

// Sibling returns the sibling node (other child of parent)
func (n *TileNode) Sibling() *TileNode {
	if n.Parent == nil {
		return nil
	}
	if n.Parent.Left == n {
		return n.Parent.Right
	}
	return n.Parent.Left
}

// IsLeftChild returns true if this node is the left/top child of its parent
func (n *TileNode) IsLeftChild() bool {
	return n.Parent != nil && n.Parent.Left == n
}

// Depth returns the depth of this node in the tree (root = 0)
func (n *TileNode) Depth() int {
	depth := 0
	current := n
	for current.Parent != nil {
		depth++
		current = current.Parent
	}
	return depth
}

// BSPTree manages the binary space partition for a workspace
type BSPTree struct {
	Root         *TileNode         // Root of the tree (nil if empty)
	WindowToNode map[int]*TileNode // Quick lookup: windowID -> leaf node
	AutoScheme   AutoScheme        // How to auto-insert new windows
	DefaultRatio float64           // Default split ratio for new splits
}

// NewBSPTree creates a new empty BSP tree
func NewBSPTree() *BSPTree {
	return &BSPTree{
		Root:         nil,
		WindowToNode: make(map[int]*TileNode),
		AutoScheme:   SchemeSpiral,
		DefaultRatio: 0.5,
	}
}

// IsEmpty returns true if the tree has no windows
func (t *BSPTree) IsEmpty() bool {
	return t.Root == nil
}

// WindowCount returns the number of windows in the tree
func (t *BSPTree) WindowCount() int {
	return len(t.WindowToNode)
}

// HasWindow returns true if the window is in the tree
func (t *BSPTree) HasWindow(windowID int) bool {
	_, ok := t.WindowToNode[windowID]
	return ok
}

// FindNode returns the leaf node for the given window ID
func (t *BSPTree) FindNode(windowID int) *TileNode {
	return t.WindowToNode[windowID]
}

// InsertWindow adds a new window to the tree by splitting focusedWindowID.
// If direction is SplitNone, uses the auto scheme to determine split direction.
// The new window is inserted as the right/bottom child.
func (t *BSPTree) InsertWindow(windowID int, focusedWindowID int, direction SplitType, ratio float64, bounds Rect, gap int) {
	if t.HasWindow(windowID) {
		return
	}

	newLeaf := NewLeafNode(windowID)

	if t.Root == nil {
		t.Root = newLeaf
		t.WindowToNode[windowID] = newLeaf
		return
	}

	if direction == SplitNone && t.AutoScheme == SchemeColumns {
		t.appendColumn(newLeaf)
		t.WindowToNode[windowID] = newLeaf
		t.EqualizeColumns()
		return
	}

	targetNode := t.WindowToNode[focusedWindowID]
	if targetNode == nil {
		targetNode = t.findAnyLeaf()
		if targetNode == nil {
			t.Root = newLeaf
			t.WindowToNode[windowID] = newLeaf
			return
		}
	}

	if direction == SplitNone {
		direction = t.determineAutoSplit(targetNode, bounds, gap)
	}

	if ratio <= 0 || ratio >= 1 {
		ratio = t.splitRatio()
	}

	t.splitLeaf(targetNode, newLeaf, direction, false, ratio)
}

func (t *BSPTree) appendColumn(leaf *TileNode) {
	t.Root = NewInternalNode(SplitVertical, t.splitRatio(), t.Root, leaf)
}

// InsertWindowWithPreselection adds a new window using preselection direction.
// Preselection determines which side of the focused window to place the new window.
func (t *BSPTree) InsertWindowWithPreselection(windowID int, focusedWindowID int, preselect PreselectionDir, bounds Rect, gap int) {
	direction, newWindowIsLeft := preselect.split()
	if direction == SplitNone {
		t.InsertWindow(windowID, focusedWindowID, SplitNone, t.DefaultRatio, bounds, gap)
		return
	}

	if t.HasWindow(windowID) {
		return
	}

	newLeaf := NewLeafNode(windowID)

	if t.Root == nil {
		t.Root = newLeaf
		t.WindowToNode[windowID] = newLeaf
		return
	}

	targetNode := t.WindowToNode[focusedWindowID]
	if targetNode == nil {
		targetNode = t.findAnyLeaf()
		if targetNode == nil {
			t.Root = newLeaf
			t.WindowToNode[windowID] = newLeaf
			return
		}
	}

	t.splitLeaf(targetNode, newLeaf, direction, newWindowIsLeft, t.splitRatio())
}

func (d PreselectionDir) split() (direction SplitType, first bool) {
	switch d {
	case PreselectionLeft:
		return SplitVertical, true
	case PreselectionRight:
		return SplitVertical, false
	case PreselectionUp:
		return SplitHorizontal, true
	case PreselectionDown:
		return SplitHorizontal, false
	}
	return SplitNone, false
}

// NewSplitRatio is the ratio a new split in the tree starts at. See
// splitRatio.
func (t *BSPTree) NewSplitRatio() float64 { return t.splitRatio() }

func (t *BSPTree) splitRatio() float64 {
	if t.DefaultRatio <= 0 || t.DefaultRatio >= 1 {
		return 0.5
	}
	return t.DefaultRatio
}

func (t *BSPTree) splitLeaf(target, newLeaf *TileNode, direction SplitType, first bool, ratio float64) {
	oldLeaf := NewLeafNode(target.WindowID)
	left, right := oldLeaf, newLeaf
	if first {
		left, right = newLeaf, oldLeaf
	}
	internalNode := NewInternalNode(direction, ratio, left, right)

	if target.Parent == nil {
		t.Root = internalNode
	} else {
		internalNode.Parent = target.Parent
		if target.IsLeftChild() {
			target.Parent.Left = internalNode
		} else {
			target.Parent.Right = internalNode
		}
	}

	t.WindowToNode[target.WindowID] = oldLeaf
	t.WindowToNode[newLeaf.WindowID] = newLeaf
	t.equalizeColumnsIfScheme()
}

// RemoveWindow removes a window from the tree and collapses the tree structure.
// When a window is removed, its sibling takes over the parent's space.
func (t *BSPTree) RemoveWindow(windowID int) {
	node := t.WindowToNode[windowID]
	if node == nil {
		return
	}

	delete(t.WindowToNode, windowID)

	if node.Parent == nil {
		t.Root = nil
		return
	}

	sibling := node.Sibling()
	parent := node.Parent
	grandparent := parent.Parent

	if grandparent == nil {
		t.Root = sibling
		sibling.Parent = nil
	} else {
		sibling.Parent = grandparent
		if parent.IsLeftChild() {
			grandparent.Left = sibling
		} else {
			grandparent.Right = sibling
		}
	}
	t.equalizeColumnsIfScheme()
}

// ApplyLayout calculates positions for all windows in the tree.
// Returns a map of windowID -> Rect with the calculated layout.
//
// gap is the cells to keep free between two neighbouring panes, and it is the
// caller's answer to whether a divider is drawn there at all: one cell while
// the panes are borderless and the separator overlay paints the column, none
// once each pane draws its own border, because two adjacent border columns are
// already the division and a third would hold nothing.
func (t *BSPTree) ApplyLayout(bounds Rect, gap int) map[int]Rect {
	result := make(map[int]Rect)
	t.ApplyLayoutInto(bounds, result, gap)
	return result
}

// ApplyLayoutInto is ApplyLayout writing into a caller-owned map. A mouse drag
// reapplies the layout on every motion event, and allocating a fresh map each
// time makes the cost of a single event scale with how many panes the workspace
// holds; reusing one keeps it flat.
func (t *BSPTree) ApplyLayoutInto(bounds Rect, result map[int]Rect, gap int) map[int]Rect {
	clear(result)
	if t.Root == nil {
		return result
	}
	t.applyLayoutRecursive(t.Root, bounds, result, gap)
	for id, r := range result {
		r.X = max(bounds.X, min(r.X, bounds.X+bounds.W-r.W))
		r.Y = max(bounds.Y, min(r.Y, bounds.Y+bounds.H-r.H))
		result[id] = r
	}
	return result
}

func (t *BSPTree) applyLayoutRecursive(node *TileNode, bounds Rect, result map[int]Rect, gap int) {
	if node == nil {
		return
	}

	if node.IsLeaf() {
		result[node.WindowID] = Rect{X: bounds.X, Y: bounds.Y, W: max(bounds.W, 1), H: max(bounds.H, 1)}
		return
	}

	leftBounds, rightBounds := childBounds(node, bounds, gap)
	t.applyLayoutRecursive(node.Left, leftBounds, result, gap)
	t.applyLayoutRecursive(node.Right, rightBounds, result, gap)
}

func childBounds(node *TileNode, bounds Rect, gap int) (leftBounds, rightBounds Rect) {
	if node.SplitType == SplitVertical {
		splitX := bounds.X + int(float64(bounds.W)*node.SplitRatio)
		if gap > 0 {
			splitX = max(bounds.X+1, min(splitX, bounds.X+bounds.W-1-gap))
		}
		leftBounds = Rect{X: bounds.X, Y: bounds.Y, W: splitX - bounds.X, H: bounds.H}
		rightBounds = Rect{X: splitX + gap, Y: bounds.Y, W: bounds.X + bounds.W - splitX - gap, H: bounds.H}
		return leftBounds, rightBounds
	}

	splitY := bounds.Y + int(float64(bounds.H)*node.SplitRatio)
	if gap > 0 {
		splitY = max(bounds.Y+1, min(splitY, bounds.Y+bounds.H-1-gap))
	}
	leftBounds = Rect{X: bounds.X, Y: bounds.Y, W: bounds.W, H: splitY - bounds.Y}
	rightBounds = Rect{X: bounds.X, Y: splitY + gap, W: bounds.W, H: bounds.Y + bounds.H - splitY - gap}
	return leftBounds, rightBounds
}

// ResizeEdge names the side of a pane that a resize gesture drags.
type ResizeEdge int

const (
	ResizeEdgeRight ResizeEdge = iota
	ResizeEdgeLeft
	ResizeEdgeBottom
	ResizeEdgeTop
)

func (e ResizeEdge) vertical() bool {
	return e == ResizeEdgeRight || e == ResizeEdgeLeft
}

func (e ResizeEdge) far() bool {
	return e == ResizeEdgeRight || e == ResizeEdgeBottom
}

// ResizeSplit moves the divider that owns one edge of a window to pos, given in
// the same coordinate space as bounds. It reports whether a divider was found:
// an edge that lies on the outer boundary of the whole layout has none, and the
// caller should leave the geometry alone rather than invent one.
//
// This is the only correct way to resize a BSP layout. Matching panes by
// geometry instead (collecting every window whose edge happens to fall on the
// dragged line) sweeps in panes from unrelated subtrees whenever two dividers
// coincide, which they do by default because fresh splits are all 0.5. The tree
// says exactly which two subtrees the divider separates, and nothing outside
// them may move.
func (t *BSPTree) ResizeSplit(windowID int, e ResizeEdge, pos int, bounds Rect, gap int) bool {
	leaf := t.WindowToNode[windowID]
	if leaf == nil {
		return false
	}

	var node *TileNode
	for cur := leaf; cur.Parent != nil; cur = cur.Parent {
		p := cur.Parent
		if (p.SplitType == SplitVertical) != e.vertical() {
			continue
		}
		if e.far() == cur.IsLeftChild() {
			node = p
			break
		}
	}
	if node == nil {
		return false
	}

	rect, ok := t.nodeBounds(node, bounds, gap)
	if !ok {
		return false
	}

	line := pos
	if !e.far() {
		line -= gap
	}

	origin, extent := rect.X, rect.W
	if !e.vertical() {
		origin, extent = rect.Y, rect.H
	}
	if extent <= 0 {
		return false
	}

	lo, hi := lineBounds(node, rect, gap, e.vertical())
	line = max(lo, min(line, hi))

	node.SplitRatio = (float64(line-origin) + 0.5) / float64(extent)
	return true
}

func lineBounds(node *TileNode, rect Rect, gap int, vertical bool) (lo, hi int) {
	origin, extent := rect.X, rect.W
	if !vertical {
		origin, extent = rect.Y, rect.H
	}
	near, _ := childBounds(node, rect, gap)
	cur := near.X + near.W
	if !vertical {
		cur = near.Y + near.H
	}
	lo = origin + minExtent(node.Left, vertical, gap)
	hi = origin + extent - gap - minExtent(node.Right, vertical, gap)
	return min(lo, cur), max(hi, cur)
}

// CanSplit reports whether splitting windowID's pane along dir at ratio leaves
// both halves at least the smallest pane size (DefaultWindowWidth by
// DefaultWindowHeight). A window that is not in the tree has no tile to
// split, so it reports true and leaves the decision to the caller.
func (t *BSPTree) CanSplit(windowID int, dir SplitType, ratio float64, bounds Rect, gap int) bool {
	leaf := t.WindowToNode[windowID]
	if leaf == nil {
		return true
	}
	rect, ok := t.nodeBounds(leaf, bounds, gap)
	if !ok {
		return true
	}
	if ratio <= 0 || ratio >= 1 {
		ratio = t.DefaultRatio
	}
	near, far := childBounds(&TileNode{SplitType: dir, SplitRatio: ratio}, rect, gap)
	if dir == SplitVertical {
		return near.W >= DefaultWindowWidth && far.W >= DefaultWindowWidth
	}
	return near.H >= DefaultWindowHeight && far.H >= DefaultWindowHeight
}

func minExtent(node *TileNode, vertical bool, gap int) int {
	if node == nil {
		return 0
	}
	if node.IsLeaf() {
		if vertical {
			return DefaultWindowWidth
		}
		return DefaultWindowHeight
	}

	left := minExtent(node.Left, vertical, gap)
	right := minExtent(node.Right, vertical, gap)

	if (node.SplitType == SplitVertical) != vertical {
		return max(left, right)
	}

	return left + right + gap
}

func (t *BSPTree) nodeBounds(target *TileNode, bounds Rect, gap int) (Rect, bool) {
	if target == nil || t.Root == nil {
		return Rect{}, false
	}

	var path []*TileNode
	for cur := target; cur != nil; cur = cur.Parent {
		path = append(path, cur)
	}
	if path[len(path)-1] != t.Root {
		return Rect{}, false
	}

	rect := bounds
	for i := len(path) - 1; i > 0; i-- {
		node := path[i]
		if node.IsLeaf() {
			return Rect{}, false
		}
		leftBounds, rightBounds := childBounds(node, rect, gap)
		if path[i-1] == node.Left {
			rect = leftBounds
		} else {
			rect = rightBounds
		}
	}
	return rect, true
}

// SyncRatiosFromGeometry updates the tree's split ratios based on actual window positions.
// This is called after mouse resize to keep the tree in sync with reality.
func (t *BSPTree) SyncRatiosFromGeometry(windows map[int]Rect, bounds Rect, gap int) {
	if t.Root == nil {
		return
	}
	t.syncRatiosRecursive(t.Root, bounds, windows, gap)
}

func (t *BSPTree) syncRatiosRecursive(node *TileNode, bounds Rect, windows map[int]Rect, gap int) {
	if node == nil || node.IsLeaf() {
		return
	}

	expectedLeft, expectedRight := childBounds(node, bounds, gap)

	if node.SplitType == SplitVertical {
		splitX, ok := -1, false
		if id := t.findAnyWindowInSubtree(node.Right); id != -1 {
			if r, found := windows[id]; found {
				splitX, ok = r.X-gap, true
			}
		}
		if !ok {
			if id := t.findAnyWindowInSubtree(node.Left); id != -1 {
				if r, found := windows[id]; found {
					splitX, ok = r.X+r.W, true
				}
			}
		}
		if !ok {
			return
		}
		leftBounds, rightBounds := expectedLeft, expectedRight
		if splitX != expectedLeft.X+expectedLeft.W {
			if bounds.W > 0 {
				node.SplitRatio = float64(splitX-bounds.X) / float64(bounds.W)
			}
			leftBounds = Rect{X: bounds.X, Y: bounds.Y, W: splitX - bounds.X, H: bounds.H}
			rightBounds = Rect{X: splitX + gap, Y: bounds.Y, W: bounds.X + bounds.W - splitX - gap, H: bounds.H}
		}
		t.syncRatiosRecursive(node.Left, leftBounds, windows, gap)
		t.syncRatiosRecursive(node.Right, rightBounds, windows, gap)
	} else {
		splitY, ok := -1, false
		if id := t.findAnyWindowInSubtree(node.Right); id != -1 {
			if r, found := windows[id]; found {
				splitY, ok = r.Y-gap, true
			}
		}
		if !ok {
			if id := t.findAnyWindowInSubtree(node.Left); id != -1 {
				if r, found := windows[id]; found {
					splitY, ok = r.Y+r.H, true
				}
			}
		}
		if !ok {
			return
		}
		leftBounds, rightBounds := expectedLeft, expectedRight
		if splitY != expectedLeft.Y+expectedLeft.H {
			if bounds.H > 0 {
				node.SplitRatio = float64(splitY-bounds.Y) / float64(bounds.H)
			}
			leftBounds = Rect{X: bounds.X, Y: bounds.Y, W: bounds.W, H: splitY - bounds.Y}
			rightBounds = Rect{X: bounds.X, Y: splitY + gap, W: bounds.W, H: bounds.Y + bounds.H - splitY - gap}
		}
		t.syncRatiosRecursive(node.Left, leftBounds, windows, gap)
		t.syncRatiosRecursive(node.Right, rightBounds, windows, gap)
	}
}

func (t *BSPTree) findAnyWindowInSubtree(node *TileNode) int {
	if node == nil {
		return -1
	}
	if node.IsLeaf() {
		return node.WindowID
	}
	if id := t.findAnyWindowInSubtree(node.Left); id != -1 {
		return id
	}
	return t.findAnyWindowInSubtree(node.Right)
}

const cellAspect = 2

func (t *BSPTree) determineAutoSplit(targetNode *TileNode, bounds Rect, gap int) SplitType {
	switch t.AutoScheme {
	case SchemeLongestSide:
		r, ok := t.nodeBounds(targetNode, bounds, gap)
		if !ok {
			r = bounds
		}
		if r.W >= r.H*cellAspect {
			return SplitVertical
		}
		return SplitHorizontal

	case SchemeAlternate:
		splitCount := t.countInternalNodes()
		if splitCount%2 == 0 {
			return SplitVertical
		}
		return SplitHorizontal

	case SchemeSpiral:
		vertical := targetNode.Depth()%2 == 0
		if bounds.W < bounds.H*cellAspect {
			vertical = !vertical
		}
		if vertical {
			return SplitVertical
		}
		return SplitHorizontal

	case SchemeSmartSplit:
		r, ok := t.nodeBounds(targetNode, bounds, gap)
		if !ok {
			r = bounds
		}
		w, h := r.W, r.H*cellAspect
		if w > h*2 {
			return SplitVertical
		}
		if h > w {
			return SplitHorizontal
		}
		depth := targetNode.Depth()
		if depth%2 == 0 {
			return SplitVertical
		}
		return SplitHorizontal

	case SchemeColumns:
		return SplitVertical

	default:
		return SplitVertical
	}
}

func (t *BSPTree) countInternalNodes() int {
	return countInternalNodesRecursive(t.Root)
}

func countInternalNodesRecursive(node *TileNode) int {
	if node == nil || node.IsLeaf() {
		return 0
	}
	return 1 + countInternalNodesRecursive(node.Left) + countInternalNodesRecursive(node.Right)
}

func (t *BSPTree) findAnyLeaf() *TileNode {
	return findLeafInSubtree(t.Root)
}

func findLeafInSubtree(node *TileNode) *TileNode {
	if node == nil {
		return nil
	}
	if node.IsLeaf() {
		return node
	}
	if leaf := findLeafInSubtree(node.Left); leaf != nil {
		return leaf
	}
	return findLeafInSubtree(node.Right)
}

// RotateSplit toggles the split direction at the parent of the given window.
// Under SchemeColumns that split may hold a column share such as 3/4, so a
// split rotated to top/bottom is set to halves, and the columns are made equal
// again either way.
func (t *BSPTree) RotateSplit(windowID int) {
	node := t.WindowToNode[windowID]
	if node == nil || node.Parent == nil {
		return
	}

	parent := node.Parent
	if parent.SplitType == SplitVertical {
		parent.SplitType = SplitHorizontal
	} else {
		parent.SplitType = SplitVertical
	}
	t.rebalanceRotatedColumns(parent)
}

func (t *BSPTree) rebalanceRotatedColumns(rotated *TileNode) {
	if t.AutoScheme != SchemeColumns {
		return
	}
	if rotated.SplitType == SplitHorizontal {
		rotated.SplitRatio = 0.5
	}
	t.EqualizeColumns()
}

// SwapWindows swaps the positions of two windows in the tree
func (t *BSPTree) SwapWindows(windowID1, windowID2 int) {
	node1 := t.WindowToNode[windowID1]
	node2 := t.WindowToNode[windowID2]
	if node1 == nil || node2 == nil {
		return
	}

	node1.WindowID, node2.WindowID = node2.WindowID, node1.WindowID

	t.WindowToNode[windowID1] = node2
	t.WindowToNode[windowID2] = node1
}

// MoveWindow takes windowID out of its slot, its sibling taking the space, and
// splits targetID toward dir with windowID in the new half, at the tree's
// default ratio.
//
// It reports false and changes nothing when either window is missing, when dir
// names no side, or when the move would rebuild the tree it started from: the
// window already beside the target on that side. That rebuild differs from the
// tree in one way only, the divider between the two going back to the default,
// so a drop that looks like it does nothing would undo a resize.
func (t *BSPTree) MoveWindow(windowID, targetID int, dir PreselectionDir) bool {
	direction, first := dir.split()
	node, target := t.WindowToNode[windowID], t.WindowToNode[targetID]
	if direction == SplitNone || node == nil || target == nil || node == target {
		return false
	}
	if parent := node.Parent; parent != nil && parent == target.Parent &&
		parent.SplitType == direction && node.IsLeftChild() == first {
		return false
	}
	t.RemoveWindow(windowID)
	t.splitLeaf(t.WindowToNode[targetID], NewLeafNode(windowID), direction, first, t.splitRatio())
	return true
}

// ReplaceWindow puts the window newID in the leaf of oldID, which leaves the
// tree. The shape and every ratio stay. It reports whether oldID had a leaf
// and newID had none.
func (t *BSPTree) ReplaceWindow(oldID, newID int) bool {
	node := t.WindowToNode[oldID]
	if node == nil || t.WindowToNode[newID] != nil {
		return false
	}
	node.WindowID = newID
	delete(t.WindowToNode, oldID)
	t.WindowToNode[newID] = node
	return true
}

// EqualizeRatios sets all split ratios to 0.5. Under SchemeColumns the
// columns are then given equal widths, since a chain of three columns at 0.5
// comes out 50/25/25; see EqualizeColumns.
func (t *BSPTree) EqualizeRatios() {
	equalizeRatiosRecursive(t.Root)
	t.equalizeColumnsIfScheme()
}

// EqualizeColumns gives every column the same width. A column is whatever is
// reached from the root through side-by-side splits alone: a pane, or a
// top/bottom split with everything under it. A BSP tree has no flat list of
// columns, only nested vertical splits, so each of those vertical nodes gets
// the share of columns under its left child: a root over columns [[a|b]|c]
// gets 2/3, and the inner split 1/2, which comes out to thirds on screen.
//
// A top/bottom split ends the walk. The heights inside a column are left
// alone, and so is a side-by-side split inside a stack: its panes share their
// column's width and are not columns themselves. EqualizeRatios is the call
// that resets those too.
//
// The ratio ignores the separator gap, so with a gap the columns can differ by
// a cell; folding the gap in would tie the ratio to a specific width and drift
// on resize anyway.
func (t *BSPTree) EqualizeColumns() {
	equalizeColumnsRecursive(t.Root)
}

func (t *BSPTree) equalizeColumnsIfScheme() {
	if t.AutoScheme == SchemeColumns {
		t.EqualizeColumns()
	}
}

func equalizeColumnsRecursive(node *TileNode) int {
	if node == nil {
		return 0
	}
	if node.IsLeaf() || node.SplitType != SplitVertical {
		return 1
	}
	left := equalizeColumnsRecursive(node.Left)
	right := equalizeColumnsRecursive(node.Right)
	node.SplitRatio = float64(left) / float64(left+right)
	return left + right
}

func equalizeRatiosRecursive(node *TileNode) {
	if node == nil || node.IsLeaf() {
		return
	}
	node.SplitRatio = 0.5
	equalizeRatiosRecursive(node.Left)
	equalizeRatiosRecursive(node.Right)
}

// SplitLine represents a separator line between two panes in shared border mode.
type SplitLine struct {
	Vertical bool // true = vertical line (│), false = horizontal line (─)
	Pos      int  // X coordinate for vertical, Y coordinate for horizontal
	From     int  // start Y for vertical, start X for horizontal
	To       int  // end Y for vertical, end X for horizontal
}

// CollectSplits returns all separator line positions for shared border rendering.
// Must be called with the same bounds and gap used for ApplyLayout: a divider
// is drawn in the cell the layout reserved for it, so with nothing reserved
// there is no divider and any line would land on a cell a pane owns. A tile too
// small to reserve a divider cell inside itself yields no line either: the cell
// past its edge belongs to a neighbour or to the chrome around the layout.
func (t *BSPTree) CollectSplits(bounds Rect, gap int) []SplitLine {
	var splits []SplitLine
	if t.Root == nil || gap <= 0 {
		return splits
	}
	t.collectSplitsRecursive(t.Root, bounds, &splits, gap)
	return splits
}

func (t *BSPTree) collectSplitsRecursive(node *TileNode, bounds Rect, splits *[]SplitLine, gap int) {
	if node == nil || node.IsLeaf() {
		return
	}

	leftBounds, rightBounds := childBounds(node, bounds, gap)

	if node.SplitType == SplitVertical {
		if pos := bounds.X + leftBounds.W; pos < bounds.X+bounds.W {
			*splits = append(*splits, SplitLine{
				Vertical: true,
				Pos:      pos,
				From:     bounds.Y,
				To:       bounds.Y + bounds.H - 1,
			})
		}
	} else if pos := bounds.Y + leftBounds.H; pos < bounds.Y+bounds.H {
		*splits = append(*splits, SplitLine{
			Vertical: false,
			Pos:      pos,
			From:     bounds.X,
			To:       bounds.X + bounds.W - 1,
		})
	}

	t.collectSplitsRecursive(node.Left, leftBounds, splits, gap)
	t.collectSplitsRecursive(node.Right, rightBounds, splits, gap)
}

// GetAllWindowIDs returns all window IDs in the tree (in-order traversal)
func (t *BSPTree) GetAllWindowIDs() []int {
	var ids []int
	collectWindowIDs(t.Root, &ids)
	return ids
}

// NextSplitDirection returns the axis ("V" or "H") the next auto-insert would
// split along. A new window splits the focused pane, so the prediction is
// determineAutoSplit on that leaf. When the tree does not hold focusedWindowID
// it falls back to the last leaf, as the insert does.
func (t *BSPTree) NextSplitDirection(focusedWindowID int, bounds Rect, gap int) string {
	if t == nil || t.Root == nil {
		return "V"
	}
	target := t.WindowToNode[focusedWindowID]
	if target == nil {
		ids := t.GetAllWindowIDs()
		if len(ids) == 0 {
			return "V"
		}
		target = t.WindowToNode[ids[len(ids)-1]]
	}
	if target == nil {
		return "V"
	}
	if t.determineAutoSplit(target, bounds, gap) == SplitHorizontal {
		return "H"
	}
	return "V"
}

func collectWindowIDs(node *TileNode, ids *[]int) {
	if node == nil {
		return
	}
	if node.IsLeaf() {
		*ids = append(*ids, node.WindowID)
		return
	}
	collectWindowIDs(node.Left, ids)
	collectWindowIDs(node.Right, ids)
}

// SerializedNode represents a BSP tree node in a serializable format
type SerializedNode struct {
	WindowID   int             `json:"window_id"`       // -1 for internal nodes
	SplitType  int             `json:"split_type"`      // 0=none, 1=vertical, 2=horizontal
	SplitRatio float64         `json:"split_ratio"`     // Position of split (0.0-1.0)
	Left       *SerializedNode `json:"left,omitempty"`  // Left/Top child
	Right      *SerializedNode `json:"right,omitempty"` // Right/Bottom child
}

// SerializedBSPTree represents a BSP tree in a serializable format
type SerializedBSPTree struct {
	Root         *SerializedNode `json:"root,omitempty"`
	AutoScheme   int             `json:"auto_scheme"` // 0=longest_side, 1=alternate, 2=spiral, 3=smart_split, 4=columns
	DefaultRatio float64         `json:"default_ratio"`
}

// Serialize converts the BSP tree to a serializable format
func (t *BSPTree) Serialize() *SerializedBSPTree {
	if t == nil {
		return nil
	}
	return &SerializedBSPTree{
		Root:         serializeNode(t.Root),
		AutoScheme:   int(t.AutoScheme),
		DefaultRatio: t.DefaultRatio,
	}
}

func serializeNode(node *TileNode) *SerializedNode {
	if node == nil {
		return nil
	}
	return &SerializedNode{
		WindowID:   node.WindowID,
		SplitType:  int(node.SplitType),
		SplitRatio: node.SplitRatio,
		Left:       serializeNode(node.Left),
		Right:      serializeNode(node.Right),
	}
}

// Deserialize converts a serialized BSP tree back to a BSPTree
func (s *SerializedBSPTree) Deserialize() *BSPTree {
	if s == nil {
		return NewBSPTree()
	}
	tree := &BSPTree{
		WindowToNode: make(map[int]*TileNode),
		AutoScheme:   AutoScheme(s.AutoScheme),
		DefaultRatio: s.DefaultRatio,
	}
	tree.Root = deserializeNode(s.Root, nil, tree.WindowToNode)
	return tree
}

func deserializeNode(s *SerializedNode, parent *TileNode, windowMap map[int]*TileNode) *TileNode {
	if s == nil {
		return nil
	}
	node := &TileNode{
		ID:         newNodeID(),
		Parent:     parent,
		WindowID:   s.WindowID,
		SplitType:  SplitType(s.SplitType),
		SplitRatio: s.SplitRatio,
	}
	if node.IsLeaf() && node.WindowID >= 0 {
		windowMap[node.WindowID] = node
	}
	node.Left = deserializeNode(s.Left, node, windowMap)
	node.Right = deserializeNode(s.Right, node, windowMap)
	return node
}
