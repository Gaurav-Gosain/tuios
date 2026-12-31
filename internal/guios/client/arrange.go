package client

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	modeBSP      = session.ArrangeModeBSP
	modeMaster   = session.ArrangeModeMaster
	modeScroll   = session.ArrangeModeScroll
	modeFloating = session.ArrangeModeFloating
)

type treeInfo = session.ArrangeTree

func tiled(wins []windowRow) []windowRow { return session.ArrangeTiled(wins) }

// The smallest pane the layout makes, and the refusal of a change that
// would make one smaller (the engine's, internal/session).
const (
	MinPaneCols = session.MinPaneCols
	MinPaneRows = session.MinPaneRows
)

var ErrTooSmall = session.ErrTooSmall

var (
	arrangeMu sync.Mutex
	noArrange atomic.Bool
)

func (k *stateKeeper) settle(name string, ti *treeInfo, wins []windowRow, focus string, a *proto.Arrange) {
	if ti.TUI {
		return
	}
	params := map[string]any{}
	switch ti.Mode() {
	case modeScroll:
		sl, ids := ti.Strip(tiled(wins), focus)
		cols := session.ArrangeColumns(sl, ids)
		same := len(cols) == len(ti.LS.Scroll.Columns) && (ti.LS.Scroll.ViewportX == nil || *ti.LS.Scroll.ViewportX == sl.ViewportX)
		for i := 0; same && i < len(cols); i++ {
			same = slices.Equal(cols[i].Windows, ti.LS.Scroll.Columns[i].Windows)
		}
		if !same && k.settleStrip(name, ti) {
			return
		}
		if !same {
			params["scroll_columns"], params["viewport_x"] = cols, sl.ViewportX
		}
	case modeFloating:
		var rs []session.WindowRect
		for _, w := range wins {
			if r, ok := a.Rects[w.ID]; ok && slices.Contains(ti.LS.Unplaced, w.ID) {
				rs = append(rs, session.WindowRect{Window: w.ID, X: r.X, Y: r.Y, Width: r.W, Height: r.H})
			}
		}
		if len(rs) > 0 {
			params["windows"] = rs
		}
	}
	if len(params) == 0 {
		return
	}
	params["session"], params["workspace"] = name, ti.WS
	go func() { _, _ = k.c.verb("set-layout-state", params) }()
}

func (k *stateKeeper) settleStrip(name string, ti *treeInfo) bool {
	if noArrange.Load() {
		return false
	}
	g := gridOf(ti.WS)
	_, err := k.c.verb("arrange", map[string]any{"session": name, "workspace": ti.WS, "op": "scroll.settle", "target": ti.After, "cols": g.W, "rows": g.H})
	return err == nil
}

var grid struct {
	sync.Mutex
	r, box layout.Rect
}

func setGrid(p proto.GridParams) bool {
	grid.Lock()
	defer grid.Unlock()
	r, box := layout.Rect{W: p.Cols, H: p.Rows}, layout.Rect{W: p.BoxCols, H: p.BoxRows}
	if box.W <= 0 || box.H <= 0 {
		box = grid.box
	}
	if r == grid.r && box == grid.box {
		return false
	}
	grid.r, grid.box = r, box
	return true
}

func gridOf(ws int) layout.Rect {
	grid.Lock()
	defer grid.Unlock()
	if !session.IsScratchWorkspace(ws) {
		return grid.r
	}
	if grid.box.W > 0 {
		return grid.box
	}
	return layout.Rect{
		W: max(session.ResolvePopupSize("", session.PopupDefaultWidth, grid.r.W, session.PopupMinWidth+2)-2, 1),
		H: max(session.ResolvePopupSize("", session.PopupDefaultHeight, grid.r.H, session.PopupMinHeight+2)-2, 1),
	}
}

func (c *Client) arrangeVerb(args map[string]any) (json.RawMessage, error) {
	raw, err := c.verb("arrange", args)
	var ve *session.VerbCallError
	if args["slots"] != nil && errors.As(err, &ve) && strings.Contains(ve.Message, "no parameter") {
		delete(args, "slots")
		return c.verb("arrange", args)
	}
	return raw, err
}

func (c *Client) arrangeOp(p proto.ArrangeParams) (proto.ArrangeResult, error) {
	arrangeMu.Lock()
	defer arrangeMu.Unlock()
	defer c.st.request(c.st.nameOf(p.Session), true, nil)
	c.st.mu.Lock()
	ti, ok := c.st.trees[p.Session]
	name := c.st.sessionName[proto.BoxOwner(p.Session)]
	wins := slices.Clone(c.st.shown[p.Session])
	c.st.mu.Unlock()
	if !ok || name == "" {
		return proto.ArrangeResult{}, errors.New("no such session")
	}
	floated := func(pane string) {
		c.st.mu.Lock()
		delete(c.st.floated, pane)
		c.st.mu.Unlock()
		cur := c.st.readTree(name, ti.WS)
		var slot session.FloatSlot
		ok := false
		switch {
		case cur.Mode() == modeScroll:
			sl, ids := cur.Strip(tiled(wins), pane)
			slot, ok = session.StripSlotOf(sl, func(n int) string { return ids[n-1] }, slices.Index(ids, pane)+1)
		case cur.UseTree && cur.Tree != nil:
			slot, ok = session.SlotOf(cur.Tree.Root, cur.Leaves, pane)
		}
		if ok {
			c.st.mu.Lock()
			c.st.floated[pane] = slot
			c.st.mu.Unlock()
		}
	}
	if !noArrange.Load() {
		if p.Op == "float" || p.Op == "minimize" {
			pane := p.Pane
			if pane == "" {
				for _, w := range wins {
					if w.Focused {
						pane = w.ID
					}
				}
			}
			for _, w := range wins {
				if w.ID == pane && !w.Floating {
					floated(pane)
				}
			}
		}
		if p.Op == "float" || p.Op == "restore" {
			c.st.mu.Lock()
			for id, slot := range c.st.floated {
				if c.st.paneSession[id] == p.Session {
					if p.Slots == nil {
						p.Slots = map[string]session.FloatSlot{}
					}
					p.Slots[id] = slot
				}
			}
			c.st.mu.Unlock()
		}
		g := gridOf(ti.WS)
		args := map[string]any{"session": name, "workspace": ti.WS, "op": p.Op, "mode": p.Mode, "pane": p.Pane, "target": p.Target,
			"ratio": p.Ratio, "delta": p.Delta, "cols": g.W, "rows": g.H}
		if p.Rect != nil {
			args["rect"] = p.Rect
		}
		if p.At != nil {
			args["at"] = p.At
		}
		if len(p.Slots) > 0 {
			args["slots"] = p.Slots
		}
		raw, err := c.arrangeVerb(args)
		var ve *session.VerbCallError
		if errors.As(err, &ve) && strings.Contains(ve.Message, ErrTooSmall.Error()) {
			err = ErrTooSmall
		}
		var old *OldDaemonError
		if !errors.As(err, &old) {
			var r proto.ArrangeResult
			if err == nil {
				_ = jsonx.Unmarshal(raw, &r)
			}
			return r, err
		}
		noArrange.Store(true)
	}
	ti = c.st.readTree(name, ti.WS)
	focus := p.Pane
	if focus == "" {
		for _, w := range wins {
			if w.Focused {
				focus = w.ID
			}
		}
	}
	return session.RunArrange(c.verb, name, ti, wins, focus, p, floated)
}
