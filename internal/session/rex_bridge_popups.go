package session

import (
	"log"
	"os"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
)

type rexPopup struct {
	session string
	blocks  []string
}

func (d *Daemon) rexDrawsPopups(sess *Session) bool {
	b := d.rex.cur.Load()
	if b == nil || !b.layers.Load() {
		return false
	}
	for _, key := range d.rexShownBlocks() {
		if key.sess == sess {
			return true
		}
	}
	return false
}

func (l *rexLink) openPopup(sess *Session, window string) {
	d := l.b.d
	w, ok := rexPaneKey{sess, window}.state()
	if !ok || !w.Popup || w.Scratch || d.clientDrawsPopups(sess) || !l.ctl.Supports("session.new_layer") {
		return
	}
	var hosts []string
	for block, key := range l.shown {
		if _, _, found := l.find(block); found && key.sess == sess {
			hosts = append(hosts, block)
		}
	}
	block := pickPopupHost(hosts, l.shown, focusedBefore(sess.GetState(), w), func(block string) bool {
		b, _, _ := l.find(block)
		return l.views[b.SessionID].Focused() == block
	})
	if block == "" {
		log.Printf("[REX] The bridge did not show popup %s: no Rex block shows session %s.", w.ID, sess.Name())
		return
	}
	exe, err := os.Executable()
	if err != nil {
		log.Printf("[REX] The bridge did not show popup %s: %v", w.ID, err)
		return
	}
	b, _, _ := l.find(block)
	rwin, _, _ := l.views[b.SessionID].Find(block)
	sw, sh := sess.Size()
	layout := rexclient.LayoutBlock{
		Flavor: rexclient.ShellFlavor,
		Label:  rexCleanLabel(windowDisplayName(w)),
		Options: map[string]any{
			"command": []string{exe, "pane-view", "-s", sess.Name(), "-w", w.ID},
			"shell":   "none",
		},
	}
	_, blocks, err := l.ctl.NewLayer(b.SessionID, rwin.WindowID, popupBounds(w, sw, sh), true, layout, rexCallWait)
	if err != nil {
		log.Printf("[REX] The bridge did not show popup %s in a Rex layer: %v", w.ID, err)
		return
	}
	l.popups[rexPaneKey{sess, w.ID}] = rexPopup{session: b.SessionID, blocks: blocks}
}

func (l *rexLink) closePopup(key rexPaneKey) {
	p, ok := l.popups[key]
	if !ok {
		return
	}
	delete(l.popups, key)
	for _, id := range p.blocks {
		err := l.ctl.CloseBlock(rexclient.Block{SessionID: p.session, BlockID: id}, rexCallWait)
		if err != nil && rexclient.ErrorCode(err) != "not_found" {
			log.Printf("[REX] The bridge did not close block %s of popup %s: %v", id, key.window, err)
		}
	}
}

func (l *rexLink) popupBlockClosed(block string) {
	for key, p := range l.popups {
		if !slices.Contains(p.blocks, block) {
			continue
		}
		delete(l.popups, key)
		l.b.d.goTracked(func() {
			_, _ = key.sess.CloseDaemonWindow(key.window, "the Rex bridge, as the popup's Rex block closed")
		})
		return
	}
}

func focusedBefore(st *SessionState, popup WindowState) string {
	if st == nil {
		return ""
	}
	for _, id := range st.FocusHistory[popup.Workspace] {
		if id != popup.ID {
			return id
		}
	}
	if st.FocusedWindowID != popup.ID {
		return st.FocusedWindowID
	}
	return ""
}

func pickPopupHost(hosts []string, shown map[string]rexPaneKey, focused string, rexFocused func(string) bool) string {
	hosts = slices.Sorted(slices.Values(hosts))
	if focused != "" {
		for _, b := range hosts {
			if shown[b].window == focused {
				return b
			}
		}
	}
	for _, b := range hosts {
		if rexFocused(b) {
			return b
		}
	}
	if len(hosts) > 0 {
		return hosts[0]
	}
	return ""
}

func popupBounds(w WindowState, sw, sh int) [4]float64 {
	part := func(spec, fallback string, extent, floor int) (float64, float64) {
		if extent <= 0 {
			extent = 100
		}
		size := ResolvePopupSize(spec, fallback, extent, floor)
		f := min(max(float64(size)/float64(extent), 0.1), 1)
		return (1 - f) / 2, f
	}
	x, fw := part(w.PopupWidth, PopupDefaultWidth, sw, PopupMinWidth)
	y, fh := part(w.PopupHeight, PopupDefaultHeight, sh, PopupMinHeight)
	return [4]float64{x, y, fw, fh}
}
