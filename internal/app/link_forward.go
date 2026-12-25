package app

import (
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/netutil"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const linkForwardIdle = 30 * time.Minute

const linkForwardMaxConns = 64

type linkForwardKey struct {
	host string
	port int
}

type linkForward struct {
	key     linkForwardKey
	local   int
	v6      bool
	pinned  bool
	watched bool
	lns     []net.Listener
	panes   map[string]bool
	conns   map[net.Conn]bool
	idle    *time.Timer
	slots   chan struct{}
	ctx     context.Context
	stop    context.CancelFunc
}

type linkForwardSet struct {
	mu    sync.Mutex
	byKey map[linkForwardKey]*linkForward
	dial  func(host string, port int) (net.Conn, error)
	idle  time.Duration
}

type linkForwardTarget struct {
	key  linkForwardKey
	u    *url.URL
	pane string
}

func loopbackWebPort(rawURL string) (*url.URL, int, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || u.Opaque != "" {
		return nil, 0, false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, 0, false
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if h != "localhost" && !strings.HasSuffix(h, ".localhost") && h != "127.0.0.1" && h != "::1" && !wildcardHost(h) {
		return nil, 0, false
	}
	p := u.Port()
	if p == "" {
		if scheme == "https" {
			return u, 443, true
		}
		return u, 80, true
	}
	port, err := strconv.Atoi(p)
	if err != nil || port < 1 || port > 65535 {
		return nil, 0, false
	}
	return u, port, true
}

func (m *OS) linkForwardRules() (on, ask bool) {
	if m.UserConfig == nil {
		return true, false
	}
	a := m.UserConfig.Appearance
	return a.LinkForwardOn(), a.LinkForwardAsk
}

func (m *OS) linkForwardFor(w *terminal.Window, rawURL string) (linkForwardTarget, bool) {
	if w == nil {
		return linkForwardTarget{}, false
	}
	if on, _ := m.linkForwardRules(); !on {
		return linkForwardTarget{}, false
	}
	host := m.paneFilesPlace(w).host
	if host == "" || isLocalHost(host) {
		return linkForwardTarget{}, false
	}
	u, port, ok := loopbackWebPort(rawURL)
	if !ok {
		return linkForwardTarget{}, false
	}
	return linkForwardTarget{key: linkForwardKey{host: host, port: port}, u: u, pane: w.ID}, true
}

func (m *OS) linkForwards() *linkForwardSet {
	if m.linkFwd == nil {
		version := m.clientVersionForReconnect()
		m.linkFwd = &linkForwardSet{
			byKey: map[linkForwardKey]*linkForward{},
			dial: func(host string, port int) (net.Conn, error) {
				return session.DialHostPort(host, version, port)
			},
			idle: linkForwardIdle,
		}
	}
	return m.linkFwd
}

type linkForwardDoneMsg struct {
	t     linkForwardTarget
	local int
	v6    bool
	err   error
}

func (m *OS) openLinkForward(t linkForwardTarget) tea.Cmd {
	if _, ask := m.linkForwardRules(); ask {
		m.offerLinkForward(t)
		return nil
	}
	return m.startLinkForward(t)
}

func (m *OS) startLinkForward(t linkForwardTarget) tea.Cmd {
	set := m.linkForwards()
	return func() tea.Msg {
		local, v6, err := set.open(t.key, t.pane)
		return linkForwardDoneMsg{t: t, local: local, v6: v6, err: err}
	}
}

func (m *OS) linkForwardDone(msg linkForwardDoneMsg) tea.Cmd {
	t := msg.t
	where := "port " + strconv.Itoa(t.key.port) + " on " + sanitizeLinkText(t.key.host)
	if msg.err != nil {
		m.LogError("Link forward to %s failed: %v", where, msg.err)
		m.ShowNotification("tuios did not open the link. It can not reach "+where+": "+sanitizeLinkText(linkForwardReason(msg.err))+" The link is on your clipboard.",
			"warning", m.Settings.NotificationWarningDuration)
		return tea.SetClipboard(t.u.String())
	}
	if m.windowByID(t.pane) == nil {
		m.linkForwards().paneClosed(t.pane)
	}
	u := *t.u
	host := u.Hostname()
	if wildcardHost(host) || !msg.v6 && (host == "::1" || strings.EqualFold(host, "localhost")) {
		host = "127.0.0.1"
	}
	if msg.local != t.key.port || host != u.Hostname() {
		u.Host = net.JoinHostPort(host, strconv.Itoa(msg.local))
	}
	return m.openWebLink(u.String(), "Forwarded "+where+" to localhost:"+strconv.Itoa(msg.local)+".")
}

func linkForwardReason(err error) string {
	s := strings.TrimSpace(err.Error())
	if s == "" {
		return "no reason given."
	}
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

func (s *linkForwardSet) open(key linkForwardKey, pane string) (int, bool, error) {
	return s.openAt(key, -1, pane, false)
}

func (s *linkForwardSet) openWatched(key linkForwardKey, pane string) (int, bool, error) {
	local, v6, err := s.openAt(key, -1, pane, false)
	if err != nil {
		return 0, false, err
	}
	s.mu.Lock()
	if f := s.byKey[key]; f != nil {
		f.watched = true
		if f.idle != nil {
			f.idle.Stop()
			f.idle = nil
		}
	}
	s.mu.Unlock()
	return local, v6, nil
}

func (s *linkForwardSet) dropPane(key linkForwardKey, pane string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.byKey[key]
	if f == nil || !f.watched {
		return
	}
	delete(f.panes, pane)
	if len(f.panes) == 0 && !f.pinned {
		s.closeLocked(f)
	}
}

func wildcardHost(h string) bool {
	return h == "0.0.0.0" || h == "::" || h == "[::]"
}

func (s *linkForwardSet) openAt(key linkForwardKey, local int, pane string, pinned bool) (int, bool, error) {
	if local, v6, ok := s.reuse(key, pane, pinned); ok {
		return local, v6, nil
	}
	probe, err := s.dial(key.host, key.port)
	if err != nil {
		return 0, false, err
	}
	_ = probe.Close()
	var lns []net.Listener
	if local >= 0 {
		lns, err = listenLinkForwardAt(local)
	} else {
		lns, err = listenLinkForward(key.port)
	}
	if err != nil {
		return 0, false, err
	}
	local = lns[0].Addr().(*net.TCPAddr).Port
	s.mu.Lock()
	if f := s.byKey[key]; f != nil {
		f.addLocked(pane, pinned)
		local, v6 := f.local, f.v6
		s.mu.Unlock()
		for _, ln := range lns {
			_ = ln.Close()
		}
		return local, v6, nil
	}
	ctx, stop := context.WithCancel(context.Background())
	f := &linkForward{
		key: key, local: local, v6: len(lns) > 1, lns: lns,
		panes: map[string]bool{}, conns: map[net.Conn]bool{},
		slots: make(chan struct{}, linkForwardMaxConns), ctx: ctx, stop: stop,
	}
	f.addLocked(pane, pinned)
	s.byKey[key] = f
	s.armIdleLocked(f)
	s.mu.Unlock()
	for _, ln := range lns {
		go s.accept(f, ln)
	}
	return f.local, f.v6, nil
}

func (s *linkForwardSet) reuse(key linkForwardKey, pane string, pinned bool) (int, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.byKey[key]
	if f == nil {
		return 0, false, false
	}
	f.addLocked(pane, pinned)
	if pinned && f.idle != nil {
		f.idle.Stop()
		f.idle = nil
	}
	return f.local, f.v6, true
}

func (f *linkForward) addLocked(pane string, pinned bool) {
	if pane != "" {
		f.panes[pane] = true
	}
	f.pinned = f.pinned || pinned
}

const linkForwardTries = 20

func listenLinkForward(port int) ([]net.Listener, error) {
	var ln net.Listener
	var err error
	for p := port; p <= min(port+linkForwardTries, 65535); p++ {
		if ln, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p))); err == nil {
			break
		}
	}
	if ln == nil {
		if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			return nil, err
		}
	}
	lns := []net.Listener{ln}
	if ln6, err := net.Listen("tcp", net.JoinHostPort("::1", strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))); err == nil {
		lns = append(lns, ln6)
	}
	return lns, nil
}

func listenLinkForwardAt(local int) ([]net.Listener, error) {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(local)))
	if err != nil {
		return nil, err
	}
	lns := []net.Listener{ln}
	if ln6, err := net.Listen("tcp", net.JoinHostPort("::1", strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))); err == nil {
		lns = append(lns, ln6)
	}
	return lns, nil
}

func (s *linkForwardSet) accept(f *linkForward, ln net.Listener) {
	var delay time.Duration
	for {
		c, err := ln.Accept()
		if err != nil {
			if f.ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			delay = min(max(2*delay, 5*time.Millisecond), time.Second)
			select {
			case <-time.After(delay):
			case <-f.ctx.Done():
				return
			}
			continue
		}
		delay = 0
		if !netutil.PeerIsUs(c) {
			_ = c.Close()
			continue
		}
		select {
		case f.slots <- struct{}{}:
		default:
			_ = c.Close()
			continue
		}
		if !s.begin(f, c) {
			<-f.slots
			_ = c.Close()
			continue
		}
		go func() {
			defer func() { <-f.slots }()
			defer s.end(f, c)
			s.splice(f, c)
		}()
	}
}

func (s *linkForwardSet) splice(f *linkForward, c net.Conn) {
	remote, err := s.dial(f.key.host, f.key.port)
	if err != nil {
		return
	}
	defer remote.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		session.SpliceHalfClose(c, remote)
	}()
	select {
	case <-done:
	case <-f.ctx.Done():
	}
}

func (s *linkForwardSet) begin(f *linkForward, c net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.ctx.Err() != nil {
		return false
	}
	f.conns[c] = true
	if f.idle != nil {
		f.idle.Stop()
		f.idle = nil
	}
	return true
}

func (s *linkForwardSet) end(f *linkForward, c net.Conn) {
	_ = c.Close()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(f.conns, c)
	if len(f.conns) == 0 && f.ctx.Err() == nil {
		s.armIdleLocked(f)
	}
}

func (s *linkForwardSet) armIdleLocked(f *linkForward) {
	if f.idle != nil {
		f.idle.Stop()
		f.idle = nil
	}
	if f.pinned || f.watched {
		return
	}
	f.idle = time.AfterFunc(s.idle, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if len(f.conns) == 0 && s.byKey[f.key] == f {
			s.closeLocked(f)
		}
	})
}

func (s *linkForwardSet) closeLocked(f *linkForward) {
	if s.byKey[f.key] == f {
		delete(s.byKey, f.key)
	}
	f.stop()
	if f.idle != nil {
		f.idle.Stop()
		f.idle = nil
	}
	for _, ln := range f.lns {
		_ = ln.Close()
	}
	for c := range f.conns {
		_ = c.Close()
	}
}

func (s *linkForwardSet) close(key linkForwardKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.byKey[key]
	if f == nil {
		return false
	}
	s.closeLocked(f)
	return true
}

func (s *linkForwardSet) paneClosed(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.byKey {
		if !f.panes[id] {
			continue
		}
		delete(f.panes, id)
		if len(f.panes) == 0 && !f.pinned {
			s.closeLocked(f)
		}
	}
}

type linkForwardRow struct {
	key    linkForwardKey
	local  int
	v6     bool
	pinned bool
	panes  []string
}

func (s *linkForwardSet) rows() []linkForwardRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]linkForwardRow, 0, len(s.byKey))
	for k, f := range s.byKey {
		panes := make([]string, 0, len(f.panes))
		for k := range f.panes {
			panes = append(panes, k)
		}
		slices.Sort(panes)
		out = append(out, linkForwardRow{key: k, local: f.local, v6: f.v6, pinned: f.pinned, panes: panes})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].key, out[j].key
		if a.host != b.host {
			return a.host < b.host
		}
		return a.port < b.port
	})
	return out
}

func (m *OS) linkForwardPaneClosed(id string) {
	m.portSeenPaneClosed(id)
	if m.linkFwd != nil {
		m.linkFwd.paneClosed(id)
	}
}

func (m *OS) linkForwardPaletteItems() []CommandPaletteItem {
	if m.linkFwd == nil {
		return nil
	}
	rows := m.linkFwd.rows()
	items := make([]CommandPaletteItem, 0, len(rows)+1)
	for _, r := range rows {
		key := r.key
		where := "port " + strconv.Itoa(key.port) + " on " + sanitizeLinkText(key.host)
		items = append(items, CommandPaletteItem{
			Name:     "Stop forwarding " + sanitizeLinkText(key.host) + ":" + strconv.Itoa(key.port),
			Also:     "Port forward " + key.host,
			Shortcut: "localhost:" + strconv.Itoa(r.local),
			Category: "Session",
			Action: func(m *OS) (*OS, tea.Cmd) {
				if m.linkForwards().close(key) {
					m.ShowNotification("Closed the forward of "+where+".", "success", m.Settings.NotificationDuration)
				} else {
					m.ShowNotification("The forward of "+where+" was closed already.", "info", m.Settings.NotificationDuration)
				}
				return m, nil
			},
		})
	}
	if len(rows) > 1 {
		items = append(items, CommandPaletteItem{
			Name:     "Stop every link forward",
			Also:     "Port forward",
			Shortcut: strconv.Itoa(len(rows)) + " open",
			Category: "Session",
			Action: func(m *OS) (*OS, tea.Cmd) {
				set := m.linkForwards()
				for _, r := range set.rows() {
					set.close(r.key)
				}
				m.ShowNotification("Closed every link forward.", "success", m.Settings.NotificationDuration)
				return m, nil
			},
		})
	}
	return items
}

const linkForwardAskMax = 16

type linkForwardAsks struct {
	next uint64
	asks map[uint64]linkForwardTarget
}

func (m *OS) offerLinkForward(t linkForwardTarget) {
	st := &m.linkFwdAsks
	if st.asks == nil {
		st.asks = map[uint64]linkForwardTarget{}
	}
	st.next++
	st.asks[st.next] = t
	delete(st.asks, st.next-linkForwardAskMax)
	text := "Click to forward port " + strconv.Itoa(t.key.port) + " on " + sanitizeLinkText(t.key.host) + " here."
	m.ShowNotificationFrom(text, "info", m.Settings.NotificationWarningDuration, NotifTarget{LinkForward: st.next})
}

func isLinkForwardAsk(t *NotifTarget) bool { return t != nil && t.LinkForward != 0 }

func (m *OS) acceptLinkForward(id uint64) {
	t, ok := m.linkFwdAsks.asks[id]
	if !ok {
		m.ShowNotification("That offer ended. Click the link again.", "info", m.Settings.NotificationDuration)
		return
	}
	delete(m.linkFwdAsks.asks, id)
	m.queueSidebarCmd(m.startLinkForward(t))
}
