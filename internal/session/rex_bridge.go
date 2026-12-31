package session

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const (
	rexCallWait  = 5 * time.Second
	rexLabelGap  = 250 * time.Millisecond
	rexRetryMin  = time.Second
	rexRetryMax  = 30 * time.Second
	rexEventsCap = 1024
	rexLabelMax  = 128
	rexStopWait  = 3 * time.Second
)

type rexBridgeHolder struct {
	mu     sync.Mutex
	cur    atomic.Pointer[rexBridge]
	on     bool
	target string
	theme  string
}

type rexBridge struct {
	d       *Daemon
	target  string
	stop    chan struct{}
	done    chan struct{}
	kick    chan struct{}
	restore atomic.Bool
	layers  atomic.Bool
}

// SetRexBridge applies [rex] bridge and [rex] server. The bridge holds one
// control connection to the Rex server and keeps each block that shows a
// tuios pane in step with it: focus and zoom both ways, and the block label
// as the pane name with the agent state. A block is in its map only while a
// pane-view in it reports the block id and the block sits in a Rex window.
// It opens a floating layer for a popup that no client draws and closes it
// with the popup, and it dials again with backoff when the server goes. Turning the bridge off gives each block the
// label it had before the bridge wrote one.
func (d *Daemon) SetRexBridge(on bool, target string) {
	d.rex.mu.Lock()
	defer d.rex.mu.Unlock()
	d.rex.on, d.rex.target = on, target
	cur := d.rex.cur.Load()
	if cur != nil && on && cur.target == target {
		return
	}
	if cur != nil {
		cur.halt(!on)
		d.rex.cur.Store(nil)
	}
	if !on {
		return
	}
	b := &rexBridge{d: d, target: target, stop: make(chan struct{}), done: make(chan struct{}), kick: make(chan struct{}, 1)}
	d.rex.cur.Store(b)
	go b.run()
}

func (d *Daemon) stopRexBridge() {
	d.rex.mu.Lock()
	defer d.rex.mu.Unlock()
	if cur := d.rex.cur.Swap(nil); cur != nil {
		cur.halt(false)
	}
}

func (d *Daemon) resumeRexBridge() {
	d.rex.mu.Lock()
	on, target := d.rex.on, d.rex.target
	d.rex.mu.Unlock()
	d.SetRexBridge(on, target)
}

func (d *Daemon) rexViewersChanged(r ViewerReport) {
	if r.RexBlock == "" {
		return
	}
	if b := d.rex.cur.Load(); b != nil {
		select {
		case b.kick <- struct{}{}:
		default:
		}
	}
}

func (b *rexBridge) halt(restore bool) {
	b.restore.Store(restore)
	close(b.stop)
	select {
	case <-b.done:
	case <-time.After(rexStopWait):
		logPrintf("[REX] The bridge did not stop in %s. It stops when its Rex call ends.", rexStopWait)
	}
}

func (b *rexBridge) stopped() bool {
	select {
	case <-b.stop:
		return true
	default:
		return false
	}
}

func (b *rexBridge) run() {
	defer close(b.done)
	wait, said := rexRetryMin, ""
	for {
		start := time.Now()
		err := b.connect()
		if b.stopped() {
			return
		}
		if time.Since(start) > time.Minute {
			wait = rexRetryMin
		}
		if msg := err.Error(); msg != said {
			logPrintf("[REX] The bridge has no Rex server: %s. It tries again.", msg)
			said = msg
		}
		select {
		case <-b.stop:
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, rexRetryMax)
	}
}

func (b *rexBridge) connect() error {
	ep, err := rexclient.ParseEndpoint(b.target, os.Getenv("REX_SERVER"), os.Getenv("XDG_RUNTIME_DIR"), os.Getuid())
	if err != nil {
		return err
	}
	ctl, err := rexclient.DialEventsNamed(ep, "tuios bridge", rexEventsCap)
	if err != nil {
		return err
	}
	defer func() { _ = ctl.Close() }()
	l := &rexLink{b: b, ctl: ctl, views: map[string]*rexclient.View{}, labels: map[string]*rexLabel{}, zoomed: map[rexPaneKey]bool{}, origs: loadRexLabels(),
		modes: map[rexPaneKey]rexMode{}, anchors: map[string]rexclient.Anchor{},
		tabs: map[string]*rexLabel{}, tabEcho: map[string]string{}, rects: map[rexPaneKey]rexRect{}, prevRects: map[rexPaneKey]rexRect{},
		painted: map[string]string{}, tried: map[string]string{}, popups: map[rexPaneKey]rexPopup{}}
	if err := l.load(); err != nil {
		return err
	}
	if rev := ctl.Revision(); rev < rexclient.TestedRevision {
		logPrintf("[REX] The bridge is connected to %s. Its Rex API revision is %d, older than %d, so float and minimize stay off.", ep, rev, rexclient.TestedRevision)
	} else {
		logPrintf("[REX] The bridge is connected to %s, Rex API revision %d.", ep, rev)
	}
	b.layers.Store(ctl.Supports("session.new_layer"))
	defer b.layers.Store(false)
	return l.serve()
}

type rexPaneKey struct {
	sess   *Session
	window string
}

type rexLabel struct {
	orig, wrote, want string
	at                time.Time
}

type rexLink struct {
	origs     map[string]string
	tabs      map[string]*rexLabel
	tabEcho   map[string]string
	rects     map[rexPaneKey]rexRect
	prevRects map[rexPaneKey]rexRect
	rexSwap   rexPair
	tuiosSwap rexPair
	b         *rexBridge
	ctl       *rexclient.Control
	views     map[string]*rexclient.View
	shown     map[string]rexPaneKey
	labels    map[string]*rexLabel
	zoomed    map[rexPaneKey]bool
	modes     map[rexPaneKey]rexMode
	anchors   map[string]rexclient.Anchor
	timer     *time.Timer
	timerC    <-chan time.Time
	cs        *connState
	painted   map[string]string
	colors    theme.TerminalColors
	colorsID  string
	tried     map[string]string
	imported  string
	popups    map[rexPaneKey]rexPopup
}

func (l *rexLink) load() error {
	sessions, err := l.ctl.AttachAll(rexCallWait)
	if err != nil {
		return err
	}
	for _, s := range sessions {
		v, err := l.ctl.SessionView(s.SessionID, rexCallWait)
		if err != nil {
			return err
		}
		l.views[s.SessionID] = v
	}
	l.cs = &connState{clientID: "rex bridge", done: make(chan struct{})}
	return nil
}

func (l *rexLink) serve() error {
	d := l.b.d
	sub := d.events.subscribe(eventFilter{types: map[string]bool{
		EventWindowFocused: true, EventLayoutChanged: true, EventAgentState: true, EventAgentSeen: true,
		EventWindowRetitled: true, EventWindowClosed: true, EventSessionClosed: true, EventSessionCreated: true,
		EventWorkspaceRenamed: true, EventWindowMoved: true, EventWindowCreated: true,
	}}, maxEventQueue)
	defer d.events.unsubscribe(sub)
	defer close(l.cs.done)
	defer func() {
		if l.timer != nil {
			l.timer.Stop()
		}
	}()
	l.refresh()
	for {
		select {
		case <-l.b.stop:
			if l.b.restore.Load() {
				l.restoreAll()
			}
			return nil
		case <-l.ctl.Done():
			return errRexGone
		case ev := <-l.ctl.Events():
			l.rexEvent(ev)
			if l.ctl.Lost() {
				l.reload()
			}
		case ev := <-sub.ch:
			l.tuiosEvent(ev)
		case <-l.b.kick:
			l.refresh()
		case <-l.timerC:
			l.timerC = nil
			l.flushLabels()
		}
	}
}

type rexGoneError struct{}

func (rexGoneError) Error() string { return "the Rex server closed the connection" }

var errRexGone error = rexGoneError{}

func (l *rexLink) reload() {
	l.imported = ""
	for id := range l.views {
		if v, err := l.ctl.SessionView(id, rexCallWait); err == nil {
			l.views[id] = v
		}
	}
	l.refresh()
}

func (l *rexLink) refresh() {
	l.shown = l.b.d.rexShownBlocks()
	for key := range l.zoomed {
		if !l.paneShown(key) {
			delete(l.zoomed, key)
		}
	}
	for _, key := range l.shown {
		if _, ok := l.zoomed[key]; !ok {
			if w, ok := key.state(); ok {
				l.zoomed[key] = w.Zoomed
			}
		}
	}
	l.noteModes()
	for block, lb := range l.labels {
		if _, ok := l.shown[block]; ok {
			continue
		}
		if b, cur, ok := l.find(block); ok && cur == lb.wrote {
			_ = l.ctl.SetBlockLabel(b, lb.orig, rexCallWait)
		}
		delete(l.labels, block)
		l.forgetOrig(block)
	}
	for block := range l.shown {
		l.relabel(block)
	}
	for key := range l.rects {
		if !l.paneShown(key) {
			delete(l.rects, key)
			delete(l.prevRects, key)
		}
	}
	for _, s := range l.b.d.manager.AllSessions() {
		l.notePaneRects(s, 0)
	}
	l.relabelTabs()
	l.paint()
}

func (l *rexLink) paneShown(key rexPaneKey) bool {
	for _, k := range l.shown {
		if k == key {
			return true
		}
	}
	return false
}

func (l *rexLink) restoreAll() {
	l.restoreTabs()
	for block, lb := range l.labels {
		if b, cur, ok := l.find(block); ok && cur == lb.wrote {
			_ = l.ctl.SetBlockLabel(b, lb.orig, rexCallWait)
		}
		l.forgetOrig(block)
	}
}

func (l *rexLink) forgetOrig(block string) {
	if _, ok := l.origs[block]; ok {
		delete(l.origs, block)
		saveRexLabels(l.origs)
	}
}

func rexLabelsPath() string {
	return filepath.Join(getResurrectionDir(), "rex", "labels.json")
}

func loadRexLabels() map[string]string {
	out := map[string]string{}
	if b, err := os.ReadFile(rexLabelsPath()); err == nil {
		_ = jsonx.Unmarshal(b, &out)
	}
	return out
}

func saveRexLabels(origs map[string]string) {
	path := rexLabelsPath()
	if len(origs) == 0 {
		_ = os.Remove(path)
		return
	}
	b, err := jsonx.Marshal(origs)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func (l *rexLink) find(block string) (rexclient.Block, string, bool) {
	for id, v := range l.views {
		if _, label, ok := v.Find(block); ok {
			return rexclient.Block{SessionID: id, BlockID: block}, label, true
		}
	}
	return rexclient.Block{}, "", false
}

func (l *rexLink) blocksOf(key rexPaneKey) []string {
	var out []string
	for block, k := range l.shown {
		if k == key {
			if _, _, ok := l.find(block); ok {
				out = append(out, block)
			}
		}
	}
	return out
}

func (l *rexLink) rexEvent(ev rexclient.Event) {
	switch ev.Type {
	case "session_view_changed":
		var p struct {
			Revision uint64 `json:"revision"`
		}
		_ = jsonx.Unmarshal(ev.Payload, &p)
		old := l.views[ev.SessionID]
		if old != nil && p.Revision <= old.Revision {
			return
		}
		v, err := l.ctl.SessionView(ev.SessionID, rexCallWait)
		if err != nil {
			return
		}
		l.views[ev.SessionID] = v
		if old != nil {
			l.applyView(old, v)
			l.followRexSwap(old, v)
			l.followRexLayers(old, v)
		}
		l.relabelTabsIn(ev.SessionID)
		for _, w := range v.Windows {
			for _, layer := range w.Layers {
				for _, b := range layer.Blocks {
					if _, ok := l.shown[b.BlockID]; ok {
						l.relabel(b.BlockID)
					}
				}
			}
		}
		l.paint()
	case "session_created":
		var p struct {
			Session rexclient.SessionRef `json:"session"`
		}
		if jsonx.Unmarshal(ev.Payload, &p) != nil || p.Session.SessionID == "" {
			return
		}
		if v, err := l.ctl.SessionView(p.Session.SessionID, rexCallWait); err == nil {
			l.views[v.SessionID] = v
		}
	case "window_label_changed":
		l.tabRenamed(ev.SessionID, ev.Payload)
	case "block_closed":
		var p struct {
			BlockID string `json:"block_id"`
		}
		if jsonx.Unmarshal(ev.Payload, &p) == nil {
			delete(l.labels, p.BlockID)
			delete(l.anchors, p.BlockID)
			delete(l.painted, p.BlockID)
			l.forgetOrig(p.BlockID)
			l.popupBlockClosed(p.BlockID)
		}
	case "client_connected":
		l.imported = ""
		l.paint()
	case "session_destroyed":
		var p struct {
			SessionID string `json:"session_id"`
		}
		if jsonx.Unmarshal(ev.Payload, &p) == nil {
			delete(l.views, p.SessionID)
		}
	}
}

func (l *rexLink) applyView(old, v *rexclient.View) {
	if f := v.Focused(); f != "" && f != old.Focused() {
		if key, ok := l.shown[f]; ok {
			l.focusPane(key)
		}
	}
	for i := range v.Windows {
		w := &v.Windows[i]
		var before string
		found := false
		for _, o := range old.Windows {
			if o.WindowID == w.WindowID {
				before, found = o.TiledZoomedBlockID, true
				break
			}
		}
		if !found || before == w.TiledZoomedBlockID {
			continue
		}
		if key, ok := l.shown[w.TiledZoomedBlockID]; ok && w.TiledZoomedBlockID != "" {
			l.zoomPane(key, true)
		} else if key, ok := l.shown[before]; ok && w.TiledZoomedBlockID == "" {
			l.zoomPane(key, false)
		}
	}
}

func (l *rexLink) focusPane(key rexPaneKey) {
	st := key.sess.GetState()
	if st == nil || st.FocusedWindowID == key.window {
		return
	}
	if _, verr := l.b.d.callVerb(l.cs, "focus-window", map[string]any{"session": key.sess.Name(), "window": key.window}); verr != nil {
		logPrintf("[REX] The bridge did not focus pane %s: %s", key.window, verr.Message)
	}
}

func (l *rexLink) zoomPane(key rexPaneKey, on bool) {
	w, ok := key.state()
	if !ok || w.Zoomed == on {
		return
	}
	l.zoomed[key] = on
	if _, verr := l.b.d.callVerb(l.cs, "zoom-window", map[string]any{"session": key.sess.Name(), "window": key.window, "zoom": on}); verr != nil {
		logPrintf("[REX] The bridge did not zoom pane %s: %s", key.window, verr.Message)
	}
}

func (l *rexLink) tuiosEvent(ev *streamEvent) {
	switch ev.Type {
	case EventGap:
		l.reload()
		return
	case EventSessionClosed, EventSessionCreated:
		l.refresh()
		return
	}
	sess := l.b.d.manager.GetSession(ev.Session)
	if sess == nil {
		return
	}
	switch ev.Type {
	case EventWindowFocused:
		l.followFocus(rexPaneKey{sess, ev.Window})
	case EventLayoutChanged:
		l.followZoom(sess, ev.Workspace)
		l.followSwap(sess, ev.Workspace)
		l.followLayers(sess, ev.Workspace)
	case EventWorkspaceRenamed, EventWindowMoved:
		l.relabelTabs()
	case EventAgentState, EventAgentSeen, EventWindowRetitled:
		for _, block := range l.blocksOf(rexPaneKey{sess, ev.Window}) {
			l.relabel(block)
		}
	case EventWindowCreated:
		l.openPopup(sess, ev.Window)
	case EventWindowClosed:
		delete(l.zoomed, rexPaneKey{sess, ev.Window})
		delete(l.modes, rexPaneKey{sess, ev.Window})
		l.closePopup(rexPaneKey{sess, ev.Window})
	}
}

func (l *rexLink) followFocus(key rexPaneKey) {
	blocks := l.blocksOf(key)
	if len(blocks) == 0 {
		return
	}
	for _, block := range blocks {
		if b, _, _ := l.find(block); l.views[b.SessionID].Focused() == block {
			return
		}
	}
	b, _, _ := l.find(blocks[0])
	if err := l.ctl.FocusBlock(b, rexCallWait); err != nil {
		logPrintf("[REX] The bridge did not focus block %s: %v", b.BlockID, err)
		return
	}
	if v := l.views[b.SessionID]; v != nil {
		if w, _, ok := v.Find(b.BlockID); ok {
			w.FocusedBlockID, v.ActiveWindowID = b.BlockID, w.WindowID
		}
	}
}

func (l *rexLink) followZoom(sess *Session, workspace int) {
	st := sess.GetState()
	if st == nil {
		return
	}
	var on, off []rexPaneKey
	for i := range st.Windows {
		w := &st.Windows[i]
		key := rexPaneKey{sess, w.ID}
		was, known := l.zoomed[key]
		if w.Workspace != workspace || !known || was == w.Zoomed {
			continue
		}
		l.zoomed[key] = w.Zoomed
		if w.Zoomed {
			on = append(on, key)
		} else {
			off = append(off, key)
		}
	}
	for _, key := range on {
		for _, block := range l.blocksOf(key) {
			b, _, _ := l.find(block)
			win, _, _ := l.views[b.SessionID].Find(block)
			if win.TiledZoomedBlockID == block {
				continue
			}
			if err := l.ctl.ZoomBlock(b, "", true, rexCallWait); err != nil {
				logPrintf("[REX] The bridge did not zoom block %s: %v", block, err)
				continue
			}
			win.TiledZoomedBlockID, win.FocusedBlockID = block, block
			l.views[b.SessionID].ActiveWindowID = win.WindowID
		}
	}
	for _, key := range off {
		for _, block := range l.blocksOf(key) {
			b, _, _ := l.find(block)
			win, _, _ := l.views[b.SessionID].Find(block)
			if win.TiledZoomedBlockID != block {
				continue
			}
			if err := l.ctl.ZoomBlock(b, win.WindowID, false, rexCallWait); err != nil {
				logPrintf("[REX] The bridge did not end the zoom of block %s: %v", block, err)
				continue
			}
			win.TiledZoomedBlockID = ""
		}
	}
}

func (key rexPaneKey) state() (*WindowState, bool) {
	key.sess.stateMu.RLock()
	defer key.sess.stateMu.RUnlock()
	w, ok := findWindowStatePtr(key.sess.state, key.window)
	if !ok {
		return nil, false
	}
	row := *w
	return &row, true
}

func (l *rexLink) relabel(block string) {
	key, ok := l.shown[block]
	if !ok {
		return
	}
	b, cur, ok := l.find(block)
	if !ok {
		return
	}
	w, ok := key.state()
	if !ok {
		return
	}
	want := rexBlockLabel(w, key.sess.finishedUnread(w))
	lb := l.labels[block]
	if lb == nil {
		orig, kept := l.origs[block]
		if cur == want && !kept {
			return
		}
		if !kept {
			orig = cur
			l.origs[block] = orig
			saveRexLabels(l.origs)
		}
		lb = &rexLabel{orig: orig, wrote: cur}
		l.labels[block] = lb
	}
	lb.want = want
	if cur == want {
		lb.wrote = want
		return
	}
	if wait := rexLabelGap - time.Since(lb.at); wait > 0 {
		l.armLabels(wait)
		return
	}
	l.writeLabel(b, lb)
}

func (l *rexLink) writeLabel(b rexclient.Block, lb *rexLabel) {
	lb.at = time.Now()
	if err := l.ctl.SetBlockLabel(b, lb.want, rexCallWait); err != nil {
		logPrintf("[REX] The bridge did not label block %s: %v", b.BlockID, err)
		return
	}
	lb.wrote = lb.want
	if win, _, ok := l.views[b.SessionID].Find(b.BlockID); ok {
		for i := range win.Layers {
			for j := range win.Layers[i].Blocks {
				if win.Layers[i].Blocks[j].BlockID == b.BlockID {
					win.Layers[i].Blocks[j].Label = lb.want
				}
			}
		}
	}
}

func (l *rexLink) armLabels(wait time.Duration) {
	if l.timerC != nil {
		return
	}
	if l.timer == nil {
		l.timer = time.NewTimer(wait)
	} else {
		l.timer.Reset(wait)
	}
	l.timerC = l.timer.C
}

func (l *rexLink) flushLabels() {
	for block, lb := range l.labels {
		b, cur, ok := l.find(block)
		if !ok || cur == lb.want {
			continue
		}
		if wait := rexLabelGap - time.Since(lb.at); wait > 0 {
			l.armLabels(wait)
			continue
		}
		l.writeLabel(b, lb)
	}
}

func rexBlockLabel(w *WindowState, unread bool) string {
	name := windowDisplayName(*w)
	switch {
	case w.ShownAgentState() == AgentStateNeedsInput:
		name += ": needs you"
	case w.ShownAgentState() == AgentStateErrored:
		name += ": error"
	case w.ShownAgentState() == AgentStateDone && unread:
		name += ": done"
	}
	return rexCleanLabel(name)
}

func rexCleanLabel(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > rexLabelMax {
		name = strings.TrimSpace(string(r[:rexLabelMax]))
	}
	return name
}

func (d *Daemon) rexShownBlocks() map[string]rexPaneKey {
	out := map[string]rexPaneKey{}
	for _, s := range d.manager.AllSessions() {
		s.viewers.mu.Lock()
		for _, h := range s.viewers.order {
			if r := s.viewers.by[h]; r.RexBlock != "" {
				out[r.RexBlock] = rexPaneKey{s, s.viewers.panes[h]}
			}
		}
		s.viewers.mu.Unlock()
	}
	return out
}
