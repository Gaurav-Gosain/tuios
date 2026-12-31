package session

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const (
	rexDirReloadGap      = 100 * time.Millisecond
	rexCommandRecheck    = time.Second
	rexCommandRecheckMax = 8 * time.Second
	rexDirPushGap        = 150 * time.Millisecond
	rexDirLocal          = "local"
	rexDefaultLabel      = "shell"
	rexStaleGrace        = 10 * time.Second
)

// RexServerRow is one Rex server in list-rex: its state and its sessions.
// Status is up, connecting (it was up and dials again, and its rows are the
// last it gave), down (it does not answer, Reason says why) or absent (no
// Rex server runs on this machine). list-rex leaves absent rows out unless
// it is asked for all.
type RexServerRow struct {
	Name     string          `json:"name"`
	Target   string          `json:"target"`
	Source   string          `json:"source"`
	Status   string          `json:"status"`
	Reason   string          `json:"reason,omitempty"`
	LastOK   int64           `json:"last_ok,omitempty"`
	Sessions []RexSessionRow `json:"sessions"`
}

// RexSessionRow is one session of a Rex server.
type RexSessionRow struct {
	ID     string        `json:"id"`
	Label  string        `json:"label"`
	Blocks []RexBlockRow `json:"blocks"`
}

// RexBlockRow is one block of a Rex session. Label is the block's own label,
// empty when Rex gave it its default one. Pane names the tuios pane that
// shows the block, nil when none does.
type RexBlockRow struct {
	ID          string   `json:"id"`
	Label       string   `json:"label,omitempty"`
	Title       string   `json:"title,omitempty"`
	WindowID    string   `json:"window_id,omitempty"`
	WindowLabel string   `json:"window_label,omitempty"`
	Detached    bool     `json:"detached,omitempty"`
	Focused     bool     `json:"focused,omitempty"`
	Pane        *PaneRef `json:"pane,omitempty"`
	// Minimized is set on a block in a minimized floating layer, LayerID.
	// Rex runs a command for an agent in such a block, so a person can find
	// it and show it. Command names the program in the block's foreground,
	// read only for a minimized block.
	Minimized bool   `json:"minimized,omitempty"`
	LayerID   string `json:"layer_id,omitempty"`
	Command   string `json:"command,omitempty"`
	// AgentState is the tuios agent state the block's program status
	// reads as, empty when no program in it reported one.
	AgentState string                `json:"agent_state,omitempty"`
	Status     []ProgramStatusRecord `json:"status,omitempty"`
}

// Name is what a row calls the block: its label, else its title, else its
// short id.
func (b RexBlockRow) Name() string {
	switch {
	case b.Label != "":
		return b.Label
	case b.Title != "":
		return b.Title
	}
	return rexShortID(b.ID)
}

func rexShortID(id string) string {
	id = strings.TrimPrefix(id, "block:")
	if len(id) > 8 {
		return id[len(id)-8:]
	}
	return id
}

type rexPaneLink struct {
	Endpoint string `json:"endpoint"`
	Target   string `json:"target"`
	Session  string `json:"session_id"`
	Block    string `json:"block_id"`
	Wrote    string `json:"wrote,omitempty"`
}

type rexDirectory struct {
	mu      sync.Mutex
	d       *Daemon
	on      bool
	extra   []string
	hosts   []rexclient.Host
	watches map[string]*rexWatch
	panes   map[string]*rexPaneLink
	shown   map[string]string
	runs    map[string]bool
	loaded  bool
	push    *time.Timer
}

type rexWatch struct {
	dir    *rexDirectory
	name   string
	target string
	source string
	stop   chan struct{}
	done   chan struct{}

	status   string
	reason   string
	lastOK   time.Time
	lostAt   time.Time
	endpoint string
	ctl      *rexclient.Control
	sessions []RexSessionRow
}

// SetRexDirectory applies [rex] list and [rex] servers. With list on, the
// daemon holds one control connection to each Rex server it knows: this
// machine's, the hosts in that server's own host list, and the servers the
// config names. It keeps their sessions and blocks for list-rex and tells
// each attached client when they change.
func (d *Daemon) SetRexDirectory(on bool, servers []string) {
	dir := &d.rexDir
	dir.mu.Lock()
	dir.d = d
	dir.on = on
	dir.extra = slices.Clone(servers)
	if !dir.loaded {
		dir.panes = loadRexPaneLinks()
		dir.loaded = true
	}
	stop := dir.reconcileLocked()
	dir.mu.Unlock()
	for _, w := range stop {
		w.halt()
	}
	dir.changed()
}

func (d *Daemon) stopRexDirectory() {
	dir := &d.rexDir
	dir.mu.Lock()
	stop := make([]*rexWatch, 0, len(dir.watches))
	for _, w := range dir.watches {
		stop = append(stop, w)
	}
	dir.watches = nil
	dir.mu.Unlock()
	for _, w := range stop {
		w.halt()
	}
}

func (d *Daemon) resumeRexDirectory() {
	dir := &d.rexDir
	dir.mu.Lock()
	on, extra := dir.on, dir.extra
	dir.mu.Unlock()
	if dir.d != nil {
		d.SetRexDirectory(on, extra)
	}
}

type rexWant struct{ target, source string }

func (dir *rexDirectory) reconcileLocked() []*rexWatch {
	want := map[string]rexWant{}
	if dir.on {
		want[rexDirLocal] = rexWant{rexDirLocal, "local"}
		for _, h := range dir.hosts {
			if h.Label == "" || strings.EqualFold(h.Label, rexDirLocal) {
				continue
			}
			want[h.Label] = rexWant{rexHostTarget(h), "rex"}
		}
		for _, s := range dir.extra {
			if s = strings.TrimSpace(s); s != "" && s != rexDirLocal {
				if _, ok := want[s]; !ok {
					want[s] = rexWant{s, "config"}
				}
			}
		}
	}
	var stop []*rexWatch
	for name, w := range dir.watches {
		if nw, ok := want[name]; !ok || nw != (rexWant{w.target, w.source}) {
			stop = append(stop, w)
			delete(dir.watches, name)
		}
	}
	if dir.watches == nil && len(want) > 0 {
		dir.watches = map[string]*rexWatch{}
	}
	for name, nw := range want {
		if _, ok := dir.watches[name]; ok {
			continue
		}
		w := &rexWatch{dir: dir, name: name, target: nw.target, source: nw.source,
			stop: make(chan struct{}), done: make(chan struct{}), status: "connecting"}
		dir.watches[name] = w
		go w.run()
	}
	return stop
}

func rexHostTarget(h rexclient.Host) string {
	for _, e := range h.Endpoints {
		if strings.HasPrefix(e, "unix://") || strings.HasPrefix(e, "https://") {
			continue
		}
		if _, err := rexclient.ParseEndpoint(e, "", "", 0); err == nil {
			return e
		}
	}
	if len(h.Endpoints) > 0 {
		return h.Endpoints[0]
	}
	return h.Label
}

func (w *rexWatch) halt() {
	close(w.stop)
	select {
	case <-w.done:
	case <-time.After(rexStopWait):
	}
}

func (w *rexWatch) stopped() bool {
	select {
	case <-w.stop:
		return true
	default:
		return false
	}
}

func (w *rexWatch) run() {
	defer close(w.done)
	wait := rexRetryMin
	for {
		start := time.Now()
		err := w.connect()
		if w.stopped() {
			return
		}
		if time.Since(start) > time.Minute {
			wait = rexRetryMin
		}
		if w.failed(err) && w.waitForLocalSocket() {
			wait = rexRetryMin
			continue
		}
		select {
		case <-w.stop:
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, rexRetryMax)
	}
}

func (w *rexWatch) resolve() (rexclient.Endpoint, error) {
	server := ""
	if w.source == "local" {
		server = os.Getenv("REX_SERVER")
	}
	return rexclient.ParseEndpoint(w.target, server, os.Getenv("XDG_RUNTIME_DIR"), os.Getuid())
}

func (w *rexWatch) failed(err error) bool {
	dir := w.dir
	dir.mu.Lock()
	status, reason, listed := w.status, w.reason, w.sessions != nil
	switch {
	case w.source == "local" && rexSocketMissing(w) && w.lastOK.IsZero():
		w.status, w.reason = "absent", "No Rex server runs on this machine."
		w.sessions = nil
	case w.status == "up":
		w.status, w.reason, w.lostAt = "connecting", rexReason(err), time.Now()
	case w.status == "connecting" && time.Since(w.lostAt) < rexStaleGrace:
		w.reason = rexReason(err)
	default:
		w.status, w.reason = "down", rexReason(err)
		w.sessions = nil
	}
	w.ctl = nil
	same := w.status == status && w.reason == reason && (w.sessions != nil) == listed
	absent := w.status == "absent"
	dir.mu.Unlock()
	if !same {
		dir.changed()
	}
	return absent
}

func (w *rexWatch) waitForLocalSocket() bool {
	ep, err := w.resolve()
	if err != nil || ep.Network != "unix" || !filepath.IsAbs(ep.Addr) {
		return false
	}
	f := fileWaiter{path: ep.Addr, events: make(chan struct{}, 1)}
	defer f.close()
	for !w.stopped() {
		if err := f.watch(); err != nil {
			return false
		}
		if _, err := os.Stat(ep.Addr); !errors.Is(err, os.ErrNotExist) {
			return err == nil
		}
		select {
		case <-w.stop:
			return false
		case <-f.events:
		}
	}
	return false
}

func rexSocketMissing(w *rexWatch) bool {
	ep, err := w.resolve()
	if err != nil || ep.Network != "unix" {
		return false
	}
	_, err = os.Stat(ep.Addr)
	return errors.Is(err, os.ErrNotExist)
}

func rexReason(err error) string {
	switch {
	case err == nil:
		return "The Rex server closed the connection."
	case errors.Is(err, syscall.ENOENT), errors.Is(err, syscall.ECONNREFUSED):
		return "The Rex server does not run."
	case errors.Is(err, os.ErrDeadlineExceeded):
		return "The Rex server does not answer."
	}
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return "The Rex server does not answer."
	}
	return strings.ToUpper(msg[:1]) + strings.TrimSuffix(msg[1:], ".") + "."
}

func (w *rexWatch) connect() error {
	ep, err := w.resolve()
	if err != nil {
		return err
	}
	ctl, err := rexclient.DialEvents(ep, rexEventsCap)
	if err != nil {
		return err
	}
	defer func() { _ = ctl.Close() }()
	refs, err := ctl.AttachAllScope("all", rexCallWait)
	if err != nil {
		return err
	}
	l := &rexDirLink{w: w, ctl: ctl, titles: map[string]string{}, status: map[string][]ProgramStatusRecord{}, dirty: map[string]bool{}, later: make(chan rexReread, 16)}
	for _, r := range refs {
		l.dirty[r.SessionID] = true
	}
	l.order = sessionIDs(refs)
	if err := l.reload(); err != nil {
		return err
	}
	if w.source == "local" {
		l.readHosts()
	}
	w.dir.mu.Lock()
	w.endpoint, w.ctl = ep.String(), ctl
	w.dir.mu.Unlock()
	return l.serve()
}

func sessionIDs(refs []rexclient.SessionRef) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.SessionID)
	}
	return out
}

type rexDirLink struct {
	w      *rexWatch
	ctl    *rexclient.Control
	order  []string
	rows   map[string]RexSessionRow
	titles map[string]string
	status map[string][]ProgramStatusRecord
	dirty  map[string]bool
	later  chan rexReread
	timer  *time.Timer
	timerC <-chan time.Time
}

func (l *rexDirLink) serve() error {
	defer func() {
		if l.timer != nil {
			l.timer.Stop()
		}
	}()
	for {
		select {
		case <-l.w.stop:
			return nil
		case <-l.ctl.Done():
			return errRexGone
		case ev := <-l.ctl.Events():
			l.event(ev)
			if l.ctl.Lost() {
				for _, id := range l.order {
					l.dirty[id] = true
				}
				l.soon()
			}
		case r := <-l.later:
			if l.readCommand(r.session, r.block) {
				l.publish()
			} else if r.wait < rexCommandRecheckMax {
				l.readLater(r.session, r.block, r.wait*2)
			}
		case <-l.timerC:
			l.timerC = nil
			if err := l.reload(); err != nil {
				return err
			}
		}
	}
}

func (l *rexDirLink) soon() {
	if l.timerC != nil {
		return
	}
	if l.timer == nil {
		l.timer = time.NewTimer(rexDirReloadGap)
	} else {
		l.timer.Reset(rexDirReloadGap)
	}
	l.timerC = l.timer.C
}

func (l *rexDirLink) event(ev rexclient.Event) {
	switch ev.Type {
	case "session_created":
		var p struct {
			Session rexclient.SessionRef `json:"session"`
		}
		if jsonx.Unmarshal(ev.Payload, &p) == nil && p.Session.SessionID != "" {
			if !slices.Contains(l.order, p.Session.SessionID) {
				l.order = append(l.order, p.Session.SessionID)
			}
			l.dirty[p.Session.SessionID] = true
			l.soon()
		}
	case "session_destroyed":
		var p struct {
			SessionID string `json:"session_id"`
		}
		if jsonx.Unmarshal(ev.Payload, &p) == nil {
			l.order = sortx.DeleteFunc(l.order, func(id string) bool { return id == p.SessionID })
			delete(l.rows, p.SessionID)
			delete(l.dirty, p.SessionID)
			l.publish()
		}
	case "session_view_changed", "session_label_changed", "window_label_changed", "block_created", "block_closed":
		if ev.SessionID != "" {
			l.dirty[ev.SessionID] = true
			l.soon()
		}
	case "hosts_changed":
		if l.w.source == "local" {
			l.readHosts()
		}
	case "block_event":
		var p struct {
			BlockID string          `json:"block_id"`
			Name    string          `json:"name"`
			Payload json.RawMessage `json:"payload"`
		}
		if jsonx.Unmarshal(ev.Payload, &p) != nil {
			return
		}
		if p.Name == "process_changed" {
			if l.readCommand(ev.SessionID, p.BlockID) {
				l.publish()
			}
			return
		}
		if p.Name == "program_status_changed" || p.Name == "program_status_removed" {
			if l.readStatus(ev.SessionID, p.BlockID) {
				l.publish()
			}
			return
		}
		if p.Name != "title_changed" {
			return
		}
		var t struct {
			Title string `json:"title"`
		}
		if jsonx.Unmarshal(p.Payload, &t) == nil && l.titles[p.BlockID] != t.Title {
			l.titles[p.BlockID] = t.Title
			if l.setTitle(ev.SessionID, p.BlockID, t.Title) {
				l.publish()
			}
		}
	}
}

func (l *rexDirLink) setTitle(session, block, title string) bool {
	row, ok := l.rows[session]
	if !ok {
		return false
	}
	for i := range row.Blocks {
		if row.Blocks[i].ID == block {
			row.Blocks = slices.Clone(row.Blocks)
			row.Blocks[i].Title = title
			l.rows[session] = row
			return true
		}
	}
	return false
}

func (l *rexDirLink) readHosts() {
	hosts, err := l.ctl.Hosts(rexCallWait)
	if err != nil {
		return
	}
	dir := l.w.dir
	dir.mu.Lock()
	dir.hosts = hosts
	stop := dir.reconcileLocked()
	dir.mu.Unlock()
	for _, w := range stop {
		go w.halt()
	}
	dir.changed()
}

func (l *rexDirLink) reload() error {
	if l.rows == nil {
		l.rows = map[string]RexSessionRow{}
	}
	for id := range l.dirty {
		row, err := l.readSession(id)
		if err != nil {
			if strings.Contains(err.Error(), "not_found") {
				delete(l.dirty, id)
				delete(l.rows, id)
				continue
			}
			return err
		}
		l.rows[id] = row
		delete(l.dirty, id)
	}
	l.publish()
	return nil
}

func (l *rexDirLink) readSession(id string) (RexSessionRow, error) {
	v, err := l.ctl.SessionView(id, rexCallWait)
	if err != nil {
		return RexSessionRow{}, err
	}
	blocks, err := l.ctl.ListBlocks(id, rexCallWait)
	if err != nil {
		return RexSessionRow{}, err
	}
	row := RexSessionRow{ID: id, Label: v.Label}
	focused := v.Focused()
	placed := map[string]bool{}
	for _, win := range v.Windows {
		winLabel := win.Label
		if rexDefaultWindowLabel(win) {
			winLabel = ""
		}
		for _, layer := range win.Layers {
			minimized := layer.Kind == "floating" && layer.State == "minimized"
			for _, b := range layer.Blocks {
				placed[b.BlockID] = true
				br := l.blockRow(id, b.BlockID, b.Label, win.WindowID, winLabel, false, b.BlockID == focused)
				if minimized {
					br.Minimized, br.LayerID = true, layer.LayerID
					br.Command = l.command(id, b.BlockID)
					if !l.wasMinimized(id, b.BlockID) {
						l.readLater(id, b.BlockID, rexCommandRecheck)
					}
				}
				row.Blocks = append(row.Blocks, br)
			}
		}
	}
	for _, b := range blocks {
		if placed[b.BlockID] || b.Creator != "" && b.Creator != "com.superlogical.terminal" {
			continue
		}
		row.Blocks = append(row.Blocks, l.blockRow(id, b.BlockID, b.Label, "", "", true, false))
	}
	return row, nil
}

func (l *rexDirLink) wasMinimized(session, block string) bool {
	for _, b := range l.rows[session].Blocks {
		if b.ID == block {
			return b.Minimized
		}
	}
	return false
}

type rexReread struct {
	session, block string
	wait           time.Duration
}

func (l *rexDirLink) readLater(session, block string, wait time.Duration) {
	later := l.later
	time.AfterFunc(wait, func() {
		select {
		case later <- rexReread{session, block, wait}:
		default:
		}
	})
}

func (l *rexDirLink) command(session, block string) string {
	cmd, err := l.ctl.Foreground(rexclient.Block{SessionID: session, BlockID: block}, rexCallWait)
	if err != nil {
		return ""
	}
	return commandName(cmd)
}

func commandName(cmd string) string {
	if strings.Contains(cmd, "/") {
		return path.Base(cmd)
	}
	return cmd
}

func (l *rexDirLink) readCommand(session, block string) bool {
	row, ok := l.rows[session]
	if !ok {
		return false
	}
	for i := range row.Blocks {
		if row.Blocks[i].ID != block || !row.Blocks[i].Minimized {
			continue
		}
		cmd := l.command(session, block)
		if cmd == row.Blocks[i].Command {
			return false
		}
		row.Blocks = slices.Clone(row.Blocks)
		row.Blocks[i].Command = cmd
		l.rows[session] = row
		return true
	}
	return false
}

func rexDefaultWindowLabel(w rexclient.Window) bool {
	id := strings.TrimPrefix(w.WindowID, "window:")
	return w.Label == "" || len(id) >= 8 && w.Label == "Window "+id[len(id)-8:]
}

func (l *rexDirLink) blockRow(session, block, label, window, windowLabel string, detached, focused bool) RexBlockRow {
	if label == rexDefaultLabel {
		label = ""
	}
	title, ok := l.titles[block]
	if !ok {
		title, _ = l.ctl.Title(rexclient.Block{SessionID: session, BlockID: block}, rexCallWait)
		l.titles[block] = title
	}
	recs, ok := l.status[block]
	if !ok {
		recs = l.fetchStatus(session, block)
		l.status[block] = recs
	}
	row := RexBlockRow{ID: block, Label: label, Title: title, WindowID: window, WindowLabel: windowLabel, Detached: detached, Focused: focused}
	row.setStatus(recs)
	return row
}

func (b *RexBlockRow) setStatus(recs []ProgramStatusRecord) {
	b.Status, b.AgentState = recs, ""
	if best, ok := ProgramStatusSummary(recs); ok {
		if st, ok := programStatusAgentState(best.State); ok {
			b.AgentState = st.Name()
		}
	}
}

func (l *rexDirLink) fetchStatus(session, block string) []ProgramStatusRecord {
	recs, err := l.ctl.ProgramStatus(rexclient.Block{SessionID: session, BlockID: block}, rexCallWait)
	if err != nil {
		return nil
	}
	return rexStatusWire(recs)
}

func (l *rexDirLink) readStatus(session, block string) bool {
	recs := l.fetchStatus(session, block)
	l.status[block] = recs
	row, ok := l.rows[session]
	if !ok {
		return false
	}
	for i := range row.Blocks {
		if row.Blocks[i].ID == block {
			row.Blocks = slices.Clone(row.Blocks)
			row.Blocks[i].setStatus(recs)
			l.rows[session] = row
			return true
		}
	}
	return false
}

func rexStatusWire(recs []rexclient.StatusRecord) []ProgramStatusRecord {
	if len(recs) == 0 {
		return nil
	}
	recs = slices.Clone(recs)
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].UpdatedAt.Before(recs[j].UpdatedAt) })
	out := make([]ProgramStatusRecord, 0, len(recs))
	for _, r := range recs {
		w := ProgramStatusRecord{ID: r.ID, State: r.State, Kind: r.Kind, Progress: -1, App: r.Effective,
			Title: programStatusText(r.Title), Msg: programStatusText(r.Msg), At: r.UpdatedAt.UnixNano()}
		if w.App == "" {
			w.App = r.App
		}
		if r.Progress != nil {
			w.Progress = *r.Progress
		}
		out = append(out, w)
	}
	return out
}

func (l *rexDirLink) publish() {
	rows := make([]RexSessionRow, 0, len(l.order))
	for _, id := range l.order {
		if r, ok := l.rows[id]; ok {
			rows = append(rows, r)
		}
	}
	w := l.w
	w.dir.mu.Lock()
	w.status, w.reason, w.lastOK = "up", "", time.Now()
	w.sessions = rows
	w.dir.mu.Unlock()
	w.dir.changed()
}

func (dir *rexDirectory) changed() {
	d := dir.d
	if d == nil {
		return
	}
	d.goTracked(func() {
		d.syncRexPaneNames()
		d.syncRexPaneStatus()
		d.syncRexRuns()
	})
	dir.mu.Lock()
	defer dir.mu.Unlock()
	if dir.push != nil {
		return
	}
	dir.push = time.AfterFunc(rexDirPushGap, func() {
		dir.mu.Lock()
		dir.push = nil
		dir.mu.Unlock()
		d.broadcastRexChanged()
	})
}

func (d *Daemon) broadcastRexChanged() {
	msg, err := NewMessage(MsgHostsChanged, &HostsChangedPayload{Rex: true})
	if err != nil {
		return
	}
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()
	for _, cs := range d.clients {
		cs.mu.Lock()
		match := cs.isTUIClient && cs.attached
		cs.mu.Unlock()
		if match {
			d.queueBroadcast(cs, msg, "broadcastRexChanged")
		}
	}
}

func (d *Daemon) rexServers(all bool) []RexServerRow {
	dir := &d.rexDir
	dir.mu.Lock()
	defer dir.mu.Unlock()
	shown := map[string]map[string]PaneRef{}
	for window, link := range dir.panes {
		sess := d.sessionHoldingWindow(window)
		if sess == nil {
			continue
		}
		if shown[link.Endpoint] == nil {
			shown[link.Endpoint] = map[string]PaneRef{}
		}
		shown[link.Endpoint][link.Block] = PaneRef{Session: sess.Name(), Window: window}
	}
	out := make([]RexServerRow, 0, len(dir.watches))
	for _, w := range dir.watches {
		if w.status == "absent" && !all {
			continue
		}
		row := RexServerRow{Name: w.name, Target: w.target, Source: w.source, Status: w.status, Reason: w.reason}
		sessions := w.sessions
		if w.status == "connecting" && !w.lostAt.IsZero() && time.Since(w.lostAt) >= rexStaleGrace {
			row.Status, sessions = "down", nil
		}
		if !w.lastOK.IsZero() {
			row.LastOK = w.lastOK.UnixNano()
		}
		row.Sessions = make([]RexSessionRow, 0, len(sessions))
		for _, s := range sessions {
			s.Blocks = slices.Clone(s.Blocks)
			for i := range s.Blocks {
				if ref, ok := shown[w.endpoint][s.Blocks[i].ID]; ok {
					s.Blocks[i].Pane = &ref
				}
			}
			row.Sessions = append(row.Sessions, s)
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Source == "local") != (b.Source == "local") {
			return a.Source == "local"
		}
		return a.Name < b.Name
	})
	return out
}

func (d *Daemon) rexWatchNamed(name string) (*rexWatch, *rexclient.Control) {
	dir := &d.rexDir
	dir.mu.Lock()
	defer dir.mu.Unlock()
	w := dir.watches[name]
	if w == nil {
		for _, x := range dir.watches {
			if x.target == name || x.endpoint == name {
				w = x
				break
			}
		}
	}
	if w == nil {
		return nil, nil
	}
	return w, w.ctl
}

func (d *Daemon) noteRexPane(window string, link rexPaneLink) {
	dir := &d.rexDir
	dir.mu.Lock()
	if dir.panes == nil {
		dir.panes = map[string]*rexPaneLink{}
	}
	if old := dir.panes[window]; old != nil && old.Block == link.Block && old.Endpoint == link.Endpoint {
		link.Wrote = old.Wrote
	}
	dir.panes[window] = &link
	saveRexPaneLinks(dir.panes)
	dir.mu.Unlock()
	d.syncRexPaneNames()
	dir.changed()
}

func (d *Daemon) syncRexPaneNames() {
	type rename struct {
		sess          *Session
		window, label string
	}
	var todo []rename
	dir := &d.rexDir
	dir.mu.Lock()
	labels := map[string]map[string]string{}
	for _, w := range dir.watches {
		if w.endpoint == "" {
			continue
		}
		m := map[string]string{}
		for _, s := range w.sessions {
			for _, b := range s.Blocks {
				m[b.ID] = b.Label
			}
		}
		labels[w.endpoint] = m
	}
	dirty := false
	for window, link := range dir.panes {
		sess := d.sessionHoldingWindow(window)
		if sess == nil {
			delete(dir.panes, window)
			dirty = true
			continue
		}
		m, ok := labels[link.Endpoint]
		if !ok {
			continue
		}
		label, ok := m[link.Block]
		if !ok || label == link.Wrote {
			continue
		}
		cur := rexWindowName(sess, window)
		if cur == label {
			link.Wrote = label
			dirty = true
			continue
		}
		if cur != "" && cur != link.Wrote {
			continue
		}
		todo = append(todo, rename{sess, window, label})
		link.Wrote = label
		dirty = true
	}
	if dirty {
		saveRexPaneLinks(dir.panes)
	}
	dir.mu.Unlock()
	for _, r := range todo {
		if err := r.sess.RenameDaemonWindow(r.window, r.label); err != nil {
			logPrintf("[REX] Could not name the pane %s after its Rex block: %v", r.window, err)
		}
	}
}

func rexWindowName(sess *Session, window string) string {
	state := sess.GetState()
	if idx, err := findWindowStateIndex(state.Windows, window); err == nil {
		return state.Windows[idx].CustomName
	}
	return ""
}

func rexPanesPath() string {
	return filepath.Join(getResurrectionDir(), "rex", "panes.json")
}

func loadRexPaneLinks() map[string]*rexPaneLink {
	out := map[string]*rexPaneLink{}
	if b, err := os.ReadFile(rexPanesPath()); err == nil {
		_ = jsonx.Unmarshal(b, &out)
	}
	return out
}

func saveRexPaneLinks(panes map[string]*rexPaneLink) {
	path := rexPanesPath()
	if len(panes) == 0 {
		_ = os.Remove(path)
		return
	}
	b, err := jsonx.Marshal(panes)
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
