package session

import (
	"log"

	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
)

type rexMode uint8

const (
	rexTiled rexMode = iota
	rexFloating
	rexMinimized
)

var rexModeNames = [...]string{"tiled", "floating", "minimized"}

func (m rexMode) String() string { return rexModeNames[m] }

func paneMode(w WindowState) rexMode {
	switch {
	case w.Minimized:
		return rexMinimized
	case w.IsFloating:
		return rexFloating
	}
	return rexTiled
}

func blockMode(v *rexclient.View, block string) (rexMode, *rexclient.Window, *rexclient.Layer, bool) {
	if v == nil {
		return rexTiled, nil, nil, false
	}
	win, layer := v.Layer(block)
	switch {
	case layer == nil:
		return rexTiled, nil, nil, false
	case layer.Kind == "tiled":
		return rexTiled, win, layer, true
	case layer.State == "minimized":
		return rexMinimized, win, layer, true
	}
	return rexFloating, win, layer, true
}

func (l *rexLink) noteModes() {
	for key := range l.modes {
		if !l.paneShown(key) {
			delete(l.modes, key)
		}
	}
	for _, key := range l.shown {
		if _, ok := l.modes[key]; !ok {
			if w, ok := key.state(); ok {
				l.modes[key] = paneMode(w)
			}
		}
	}
}

func (l *rexLink) followLayers(sess *Session, workspace int) {
	st := sess.GetState()
	if st == nil {
		return
	}
	for i := range st.Windows {
		w := st.Windows[i]
		key := rexPaneKey{sess, w.ID}
		was, known := l.modes[key]
		now := paneMode(w)
		if w.Workspace != workspace || !known || was == now {
			continue
		}
		l.modes[key] = now
		for _, block := range l.blocksOf(key) {
			l.setBlockMode(sess, w, block, now)
		}
	}
}

func (l *rexLink) setBlockMode(sess *Session, w WindowState, block string, want rexMode) {
	b, _, ok := l.find(block)
	if !ok {
		return
	}
	have, win, layer, ok := blockMode(l.views[b.SessionID], block)
	if !ok || have == want {
		return
	}
	var err error
	switch {
	case want == rexTiled:
		if !l.ctl.Supports("session.move_block") {
			return
		}
		a, found := l.anchorIn(win, block)
		if !found {
			log.Printf("[REX] The bridge did not put block %s back in its tab: the tab has no tiled block to put it beside.", block)
			return
		}
		err = l.ctl.MoveBlock(b, a, rexCallWait)
	case have == rexTiled:
		if !l.ctl.Supports("session.float_block") || want == rexMinimized && !l.ctl.Supports("session.set_layer_state") {
			return
		}
		if want == rexMinimized && !otherShown(win, block) {
			log.Printf("[REX] The bridge did not minimize block %s: it is the last block its tab shows.", block)
			return
		}
		if a, ok := tiledLayout(win).AnchorOf(block); ok {
			l.anchors[block] = a
		}
		var id string
		id, err = l.ctl.FloatBlock(b, rexBounds(sess, w), rexCallWait)
		if err == nil && want == rexMinimized {
			err = l.ctl.SetLayerState(b.SessionID, id, "minimized", rexCallWait)
		}
	default:
		if !l.ctl.Supports("session.set_layer_state") {
			return
		}
		if want == rexMinimized && !otherShown(win, block) {
			log.Printf("[REX] The bridge did not minimize block %s: it is the last block its tab shows.", block)
			return
		}
		state := "normal"
		if want == rexMinimized {
			state = "minimized"
		}
		err = l.ctl.SetLayerState(b.SessionID, layer.LayerID, state, rexCallWait)
	}
	if err != nil {
		log.Printf("[REX] The bridge did not make block %s %s: %v", block, want, err)
	}
}

func (l *rexLink) anchorIn(win *rexclient.Window, block string) (rexclient.Anchor, bool) {
	tiled := win.Tiled()
	if tiled == nil {
		return rexclient.Anchor{}, false
	}
	leaves := tiled.Layout.Leaves()
	if a, ok := l.anchors[block]; ok {
		for _, leaf := range leaves {
			if leaf == a.Block && leaf != block {
				return a, true
			}
		}
	}
	for i := len(leaves) - 1; i >= 0; i-- {
		if leaves[i] != block {
			return rexclient.Anchor{Block: leaves[i], Direction: "horizontal", Side: "after"}, true
		}
	}
	return rexclient.Anchor{}, false
}

func tiledLayout(win *rexclient.Window) *rexclient.LayoutNode {
	if t := win.Tiled(); t != nil {
		return t.Layout
	}
	return nil
}

func otherShown(win *rexclient.Window, block string) bool {
	for _, layer := range win.Layers {
		if layer.State == "minimized" {
			continue
		}
		for _, b := range layer.Blocks {
			if b.BlockID != block {
				return true
			}
		}
	}
	return false
}

func rexBounds(sess *Session, w WindowState) [4]float64 {
	x, y, cw, ch := w.X, w.Y, w.Width, w.Height
	if w.Minimized && w.PreMinimizeW > 0 && w.PreMinimizeH > 0 {
		x, y, cw, ch = w.PreMinimizeX, w.PreMinimizeY, w.PreMinimizeW, w.PreMinimizeH
	}
	sw, sh := sess.Size()
	if sw <= 0 || sh <= 0 || cw <= 0 || ch <= 0 {
		return [4]float64{0.25, 0.25, 0.5, 0.5}
	}
	part := func(at, size, total int) (float64, float64) {
		s := min(max(float64(size)/float64(total), 0.1), 1)
		a := min(max(float64(at)/float64(total), 0), 1-s)
		return a, s
	}
	bx, bw := part(x, cw, sw)
	by, bh := part(y, ch, sh)
	return [4]float64{bx, by, bw, bh}
}

func (l *rexLink) followRexLayers(old, v *rexclient.View) {
	for block, key := range l.shown {
		before, owin, _, had := blockMode(old, block)
		after, _, layer, has := blockMode(v, block)
		if !had || !has || before == after {
			continue
		}
		if before == rexTiled {
			if a, ok := tiledLayout(owin).AnchorOf(block); ok {
				l.anchors[block] = a
			}
		}
		w, ok := key.state()
		if !ok || paneMode(w) == after {
			continue
		}
		l.modes[key] = after
		l.setPaneMode(key, w, after, layer)
	}
}

func (l *rexLink) setPaneMode(key rexPaneKey, w WindowState, want rexMode, layer *rexclient.Layer) {
	d, name := l.b.d, key.sess.Name()
	if w.Minimized != (want == rexMinimized) {
		if _, verr := d.callVerb(l.cs, "set-window", map[string]any{"session": name, "window": key.window, "minimized": want == rexMinimized}); verr != nil {
			log.Printf("[REX] The bridge did not make pane %s %s: %s", key.window, want, verr.Message)
			return
		}
	}
	if want == rexMinimized || w.IsFloating == (want == rexFloating) {
		return
	}
	rect := map[string]any{"window": key.window, "x": w.X, "y": w.Y, "width": w.Width, "height": w.Height, "floating": want == rexFloating}
	if want == rexFloating {
		if sw, sh := key.sess.Size(); sw > 0 && sh > 0 {
			b := layer.Bounds
			rect["x"], rect["y"] = int(b[0]*float64(sw)), int(b[1]*float64(sh))
			rect["width"], rect["height"] = max(int(b[2]*float64(sw)), 1), max(int(b[3]*float64(sh)), 1)
		}
	}
	if _, verr := d.callVerb(l.cs, "set-layout-state", map[string]any{"session": name, "workspace": w.Workspace, "windows": []any{rect}}); verr != nil {
		log.Printf("[REX] The bridge did not make pane %s %s: %s", key.window, want, verr.Message)
	}
}
