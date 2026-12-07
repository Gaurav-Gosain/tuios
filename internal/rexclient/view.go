package rexclient

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// SessionRef is a session as session.attach_all and session.list give it.
type SessionRef struct {
	SessionID string `json:"session_id"`
	Label     string `json:"label"`
}

// AttachAll starts the server's events for every session, with
// session_event scope, and returns the sessions there are.
func (c *Control) AttachAll(wait time.Duration) ([]SessionRef, error) {
	raw, err := c.CallWithin("session.attach_all", struct {
		Scope string `json:"event_scope"`
	}{"session"}, wait)
	if err != nil {
		return nil, err
	}
	var res struct {
		Sessions []SessionRef `json:"sessions"`
	}
	err = jsonx.Unmarshal(raw, &res)
	return res.Sessions, err
}

// View is a session's windows and blocks, as session.view gives them.
type View struct {
	Revision       uint64   `json:"revision"`
	SessionID      string   `json:"session_id"`
	Label          string   `json:"label"`
	ActiveWindowID string   `json:"active_window_id"`
	Windows        []Window `json:"windows"`
}

// Window is one Rex window (a tab) of a View.
type Window struct {
	WindowID           string  `json:"window_id"`
	Label              string  `json:"label"`
	FocusedBlockID     string  `json:"focused_block_id"`
	TiledZoomedBlockID string  `json:"tiled_zoomed_block_id"`
	ZoomedBlockID      string  `json:"zoomed_block_id"`
	Layers             []Layer `json:"layers"`
}

// Layer is the tiled layout of a window or one of its floating layers.
type Layer struct {
	LayerID string      `json:"layer_id"`
	Kind    string      `json:"kind"`
	Bounds  [4]float64  `json:"bounds"`
	State   string      `json:"state"`
	Blocks  []ViewBlock `json:"blocks"`
	Layout  *LayoutNode `json:"layout"`
}

// LayoutNode is one node of a layer's split tree: a block, or a split of
// two nodes. Rect is x, y, width and height as parts of the window.
type LayoutNode struct {
	Rect    [4]float64 `json:"rect"`
	BlockID string     `json:"block_id"`
	Split   *struct {
		Direction string      `json:"direction"`
		Ratio     float64     `json:"ratio"`
		Before    *LayoutNode `json:"before"`
		After     *LayoutNode `json:"after"`
	} `json:"split"`
}

// Rects maps each block of the window's tiled layout to its place.
func (w *Window) Rects() map[string][4]float64 {
	out := map[string][4]float64{}
	var walk func(n *LayoutNode)
	walk = func(n *LayoutNode) {
		if n == nil {
			return
		}
		if n.BlockID != "" {
			out[n.BlockID] = n.Rect
		}
		if n.Split != nil {
			walk(n.Split.Before)
			walk(n.Split.After)
		}
	}
	for _, l := range w.Layers {
		if l.Kind == "tiled" {
			walk(l.Layout)
		}
	}
	return out
}

// Window returns the window with the id, nil when the view has none.
func (v *View) Window(id string) *Window {
	for i := range v.Windows {
		if v.Windows[i].WindowID == id {
			return &v.Windows[i]
		}
	}
	return nil
}

// ViewBlock is a block placed in a window.
type ViewBlock struct {
	BlockID string `json:"block_id"`
	Label   string `json:"label"`
}

// Focused is the block that has the focus in the active window, "" when
// the session has no window.
func (v *View) Focused() string {
	for _, w := range v.Windows {
		if w.WindowID == v.ActiveWindowID {
			return w.FocusedBlockID
		}
	}
	return ""
}

// Find returns the window that holds the block and the block's label.
func (v *View) Find(block string) (*Window, string, bool) {
	for i := range v.Windows {
		for _, l := range v.Windows[i].Layers {
			for _, b := range l.Blocks {
				if b.BlockID == block {
					return &v.Windows[i], b.Label, true
				}
			}
		}
	}
	return nil, "", false
}

// SessionView reads a session's view.
func (c *Control) SessionView(sessionID string, wait time.Duration) (*View, error) {
	raw, err := c.CallWithin("session.view", sessionRef{sessionID}, wait)
	if err != nil {
		return nil, err
	}
	var v View
	if err := jsonx.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	if v.SessionID == "" {
		v.SessionID = sessionID
	}
	return &v, nil
}

// FocusBlock focuses a block and makes its window the active one.
func (c *Control) FocusBlock(b Block, wait time.Duration) error {
	_, err := c.CallWithin("session.focus_block", b, wait)
	return err
}

// ZoomBlock zooms the block, which also takes the focus, or with on false
// ends the zoom of its window's layout.
func (c *Control) ZoomBlock(b Block, windowID string, on bool, wait time.Duration) error {
	if on {
		_, err := c.CallWithin("session.zoom_block", struct {
			Block
			Zoom bool `json:"zoom"`
		}{b, true}, wait)
		return err
	}
	_, err := c.CallWithin("session.zoom_block", struct {
		SessionID string `json:"session_id"`
		WindowID  string `json:"window_id"`
		Zoom      bool   `json:"zoom"`
	}{b.SessionID, windowID, false}, wait)
	return err
}

// SetWindowLabel sets a window's label. An empty label gives the window
// Rex's default label back.
func (c *Control) SetWindowLabel(sessionID, windowID, label string, wait time.Duration) error {
	_, err := c.CallWithin("session.set_window_label", struct {
		SessionID string `json:"session_id"`
		WindowID  string `json:"window_id"`
		Label     string `json:"label"`
	}{sessionID, windowID, label}, wait)
	return err
}

// FocusWindow makes a window the active one.
func (c *Control) FocusWindow(sessionID, windowID string, wait time.Duration) error {
	_, err := c.CallWithin("session.focus_window", struct {
		SessionID string `json:"session_id"`
		WindowID  string `json:"window_id"`
	}{sessionID, windowID}, wait)
	return err
}

// SwapBlocks swaps the places of two blocks of a session.
func (c *Control) SwapBlocks(sessionID, a, b string, wait time.Duration) error {
	_, err := c.CallWithin("session.swap_blocks", struct {
		SessionID string `json:"session_id"`
		BlockID   string `json:"block_id"`
		Other     string `json:"other_block_id"`
	}{sessionID, a, b}, wait)
	return err
}

// SetBlockLabel sets a block's label. An empty label gives the block Rex's
// default label back.
func (c *Control) SetBlockLabel(b Block, label string, wait time.Duration) error {
	_, err := c.CallWithin("session.set_block_label", struct {
		Block
		Label string `json:"label"`
	}{b, label}, wait)
	return err
}
