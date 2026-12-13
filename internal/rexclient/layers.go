package rexclient

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// Layer returns the window and the layer that hold the block, nil when the
// view does not place it.
func (v *View) Layer(block string) (*Window, *Layer) {
	for i := range v.Windows {
		w := &v.Windows[i]
		for j := range w.Layers {
			for _, b := range w.Layers[j].Blocks {
				if b.BlockID == block {
					return w, &w.Layers[j]
				}
			}
		}
	}
	return nil, nil
}

// Tiled returns the tiled layer of the window, nil when it has none.
func (w *Window) Tiled() *Layer {
	for i := range w.Layers {
		if w.Layers[i].Kind == "tiled" {
			return &w.Layers[i]
		}
	}
	return nil
}

// Leaves returns the blocks of a split tree in order, before before after.
func (n *LayoutNode) Leaves() []string {
	if n == nil {
		return nil
	}
	if n.BlockID != "" {
		return []string{n.BlockID}
	}
	if n.Split == nil {
		return nil
	}
	return append(n.Split.Before.Leaves(), n.Split.After.Leaves()...)
}

// Anchor is where a block sat in a split tree: beside Block, on Side
// ("before" or "after"), with the split's Direction and Ratio. MoveBlock
// with it puts the block back there.
type Anchor struct {
	Block     string
	Direction string
	Side      string
	Ratio     float64
}

// AnchorOf returns where the block sits in the tree, false when the block is
// not in it or is the whole tree.
func (n *LayoutNode) AnchorOf(block string) (Anchor, bool) {
	if n == nil || n.Split == nil {
		return Anchor{}, false
	}
	s := n.Split
	if s.Before != nil && s.Before.BlockID == block {
		if leaves := s.After.Leaves(); len(leaves) > 0 {
			return Anchor{leaves[0], s.Direction, "before", s.Ratio}, true
		}
	}
	if s.After != nil && s.After.BlockID == block {
		if leaves := s.Before.Leaves(); len(leaves) > 0 {
			return Anchor{leaves[len(leaves)-1], s.Direction, "after", s.Ratio}, true
		}
	}
	if a, ok := s.Before.AnchorOf(block); ok {
		return a, true
	}
	return s.After.AnchorOf(block)
}

// FloatBlock moves a block out of its window's layout into a new floating
// layer at bounds (x, y, w, h as parts of the window) and returns the layer.
func (c *Control) FloatBlock(b Block, bounds [4]float64, wait time.Duration) (string, error) {
	raw, err := c.CallWithin("session.float_block", struct {
		Block
		Bounds [4]float64 `json:"bounds"`
	}{b, bounds}, wait)
	if err != nil {
		return "", err
	}
	var res struct {
		LayerID string `json:"layer_id"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.LayerID, err
}

// SetLayerState minimizes a floating layer, with state "minimized", or
// shows it again, with "normal".
func (c *Control) SetLayerState(sessionID, layerID, state string, wait time.Duration) error {
	_, err := c.CallWithin("session.set_layer_state", struct {
		SessionID string `json:"session_id"`
		LayerID   string `json:"layer_id"`
		State     string `json:"state"`
	}{sessionID, layerID, state}, wait)
	return err
}

// ShowLayer returns a minimized layer to normal, raises it, focuses the
// block last focused in it and makes its window active, in one change.
func (c *Control) ShowLayer(sessionID, layerID string, wait time.Duration) error {
	_, err := c.CallWithin("session.set_layer_state", struct {
		SessionID string `json:"session_id"`
		LayerID   string `json:"layer_id"`
		State     string `json:"state"`
		Focus     bool   `json:"focus"`
	}{sessionID, layerID, "normal", true}, wait)
	return err
}

// MoveBlock places a block in a new split beside the anchor block.
func (c *Control) MoveBlock(b Block, a Anchor, wait time.Duration) error {
	args := struct {
		Block
		Anchor    string  `json:"anchor_block_id"`
		Direction string  `json:"direction,omitempty"`
		Side      string  `json:"side,omitempty"`
		Ratio     float64 `json:"ratio,omitempty"`
	}{b, a.Block, a.Direction, a.Side, a.Ratio}
	if args.Ratio <= 0 || args.Ratio >= 1 {
		args.Ratio = 0
	}
	_, err := c.CallWithin("session.move_block", args, wait)
	return err
}

// LayoutBlock is one block of a layout that Rex starts: its flavor, the
// label it shows, and the options its creator takes, such as a command.
type LayoutBlock struct {
	Flavor  string `json:"flavor"`
	Label   string `json:"label,omitempty"`
	Options any    `json:"options,omitempty"`
}

// NewLayer starts block in a new floating layer at bounds (x, y, w, h as
// parts of the window) in front of the window, the session's active window
// when windowID is empty. It returns the layer and the blocks it holds.
func (c *Control) NewLayer(sessionID, windowID string, bounds [4]float64, focus bool, block LayoutBlock, wait time.Duration) (string, []string, error) {
	type layout struct {
		Block LayoutBlock `json:"block"`
	}
	raw, err := c.CallWithin("session.new_layer", struct {
		SessionID string     `json:"session_id"`
		WindowID  string     `json:"window_id,omitempty"`
		Bounds    [4]float64 `json:"bounds"`
		Focus     bool       `json:"focus"`
		Layout    layout     `json:"layout"`
	}{sessionID, windowID, bounds, focus, layout{block}}, wait)
	if err != nil {
		return "", nil, err
	}
	var res struct {
		LayerID  string   `json:"layer_id"`
		BlockIDs []string `json:"block_ids"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.LayerID, res.BlockIDs, err
}
