package session

import (
	"log"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
)

const rexEchoFor = 5 * time.Second

type rexPair struct {
	a, b string
	at   time.Time
}

func newRexPair(a, b string) rexPair {
	if b < a {
		a, b = b, a
	}
	return rexPair{a: a, b: b, at: time.Now()}
}

func (p *rexPair) take(a, b string) bool {
	q := newRexPair(a, b)
	if p.a == q.a && p.b == q.b && time.Since(p.at) < rexEchoFor {
		*p = rexPair{}
		return true
	}
	return false
}

func (l *rexLink) tabOwner(w *rexclient.Window) (*Session, int, bool) {
	var sess *Session
	ws, n := 0, 0
	for _, layer := range w.Layers {
		for _, b := range layer.Blocks {
			key, ok := l.shown[b.BlockID]
			if !ok {
				continue
			}
			st, ok := key.state()
			if !ok || (n > 0 && (key.sess != sess || st.Workspace != ws)) {
				return nil, 0, false
			}
			sess, ws = key.sess, st.Workspace
			n++
		}
	}
	return sess, ws, n > 0
}

func (l *rexLink) relabelTabs() {
	live := map[string]bool{}
	for id, v := range l.views {
		for i := range v.Windows {
			live[v.Windows[i].WindowID] = true
			l.relabelTab(id, &v.Windows[i])
		}
	}
	for id := range l.tabs {
		if !live[id] {
			delete(l.tabs, id)
			l.forgetOrig(id)
		}
	}
}

func (l *rexLink) relabelTabsIn(sessionID string) {
	if v := l.views[sessionID]; v != nil {
		for i := range v.Windows {
			l.relabelTab(sessionID, &v.Windows[i])
		}
	}
}

func (l *rexLink) relabelTab(sessionID string, w *rexclient.Window) {
	want := ""
	if sess, ws, ok := l.tabOwner(w); ok {
		if st := sess.GetState(); st != nil {
			want = rexCleanLabel(st.WorkspaceNames[ws])
		}
	}
	lb := l.tabs[w.WindowID]
	if want == "" {
		if lb != nil {
			if w.Label == lb.wrote {
				l.writeTab(sessionID, w, lb.orig)
			}
			delete(l.tabs, w.WindowID)
			l.forgetOrig(w.WindowID)
		}
		return
	}
	if lb == nil {
		orig, kept := l.origs[w.WindowID]
		if w.Label == want && !kept {
			return
		}
		if !kept {
			orig = w.Label
			l.origs[w.WindowID] = orig
			saveRexLabels(l.origs)
		}
		lb = &rexLabel{orig: orig, wrote: w.Label}
		l.tabs[w.WindowID] = lb
	}
	if w.Label != want {
		l.writeTab(sessionID, w, want)
	}
	lb.wrote = want
}

func (l *rexLink) writeTab(sessionID string, w *rexclient.Window, label string) {
	l.tabEcho[w.WindowID] = label
	if err := l.ctl.SetWindowLabel(sessionID, w.WindowID, label, rexCallWait); err != nil {
		delete(l.tabEcho, w.WindowID)
		log.Printf("[REX] The bridge did not label tab %s: %v", w.WindowID, err)
		return
	}
	w.Label = label
}

func (l *rexLink) restoreTabs() {
	for id, lb := range l.tabs {
		for sid, v := range l.views {
			if w := v.Window(id); w != nil && w.Label == lb.wrote {
				l.writeTab(sid, w, lb.orig)
			}
		}
		l.forgetOrig(id)
	}
}

func (l *rexLink) tabRenamed(sessionID string, payload []byte) {
	var p struct {
		WindowID string `json:"window_id"`
		Label    string `json:"label"`
	}
	if jsonx.Unmarshal(payload, &p) != nil || p.WindowID == "" {
		return
	}
	if echo, ok := l.tabEcho[p.WindowID]; ok {
		delete(l.tabEcho, p.WindowID)
		if echo == p.Label {
			return
		}
	}
	v := l.views[sessionID]
	if v == nil {
		return
	}
	w := v.Window(p.WindowID)
	if w == nil {
		return
	}
	sess, ws, ok := l.tabOwner(w)
	if !ok {
		return
	}
	w.Label = p.Label
	delete(l.tabs, p.WindowID)
	l.forgetOrig(p.WindowID)
	if _, verr := l.b.d.callVerb(l.cs, "set-workspace-name", map[string]any{"session": sess.Name(), "workspace": ws, "name": p.Label}); verr != nil {
		log.Printf("[REX] The bridge did not name workspace %d: %s", ws, verr.Message)
	}
}

func (l *rexLink) followRexSwap(old, v *rexclient.View) {
	for i := range v.Windows {
		w := &v.Windows[i]
		ow := old.Window(w.WindowID)
		if ow == nil {
			continue
		}
		before, after := ow.Rects(), w.Rects()
		var moved []string
		for block, r := range after {
			if _, ok := l.shown[block]; ok && before[block] != r {
				if _, had := before[block]; had {
					moved = append(moved, block)
				}
			}
		}
		if len(moved) != 2 {
			continue
		}
		a, b := moved[0], moved[1]
		if after[a] != before[b] || after[b] != before[a] {
			continue
		}
		if l.rexSwap.take(a, b) {
			continue
		}
		pa, pb := l.shown[a], l.shown[b]
		if pa.sess != pb.sess || pa.window == pb.window {
			continue
		}
		l.tuiosSwap = newRexPair(pa.window, pb.window)
		if _, verr := l.b.d.callVerb(l.cs, "swap-window", map[string]any{"session": pa.sess.Name(), "window": pa.window, "with": pb.window}); verr != nil {
			l.tuiosSwap = rexPair{}
			log.Printf("[REX] The bridge did not swap panes %s and %s: %s", pa.window, pb.window, verr.Message)
		}
	}
}

type rexRect struct{ x, y, w, h int }

func (l *rexLink) notePaneRects(sess *Session, ws int) []rexPaneKey {
	st := sess.GetState()
	if st == nil {
		return nil
	}
	var moved []rexPaneKey
	for i := range st.Windows {
		w := &st.Windows[i]
		key := rexPaneKey{sess, w.ID}
		if (ws != 0 && w.Workspace != ws) || !l.paneShown(key) {
			continue
		}
		r := rexRect{w.X, w.Y, w.Width, w.Height}
		if old, ok := l.rects[key]; ok && old != r {
			moved = append(moved, key)
		}
		l.prevRects[key] = l.rects[key]
		l.rects[key] = r
	}
	return moved
}

func (l *rexLink) followSwap(sess *Session, ws int) {
	moved := l.notePaneRects(sess, ws)
	if len(moved) != 2 {
		return
	}
	a, b := moved[0], moved[1]
	if l.rects[a] != l.prevRects[b] || l.rects[b] != l.prevRects[a] {
		return
	}
	if l.tuiosSwap.take(a.window, b.window) {
		return
	}
	ba, bb := l.blocksOf(a), l.blocksOf(b)
	if len(ba) == 0 || len(bb) == 0 {
		return
	}
	x, _, _ := l.find(ba[0])
	y, _, _ := l.find(bb[0])
	if x.SessionID != y.SessionID {
		return
	}
	l.rexSwap = newRexPair(x.BlockID, y.BlockID)
	if err := l.ctl.SwapBlocks(x.SessionID, x.BlockID, y.BlockID, rexCallWait); err != nil {
		l.rexSwap = rexPair{}
		log.Printf("[REX] The bridge did not swap blocks %s and %s: %v", x.BlockID, y.BlockID, err)
	}
}
