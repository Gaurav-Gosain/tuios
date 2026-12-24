package main

import (
	"errors"
	"fmt"
	"log"
	"path"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/session"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type host struct {
	name      string
	cfg       settings.Host
	rep       client.HostReport
	cl        *client.Client
	conn      connState
	err       string
	dialFail  int
	daemonApp string
	daemonFP  string
	info      proto.HostInfo
	retries   int
	gen       int
	dialing   bool
	loaded    bool
	convs     []proto.Conversation
	convGen   uint64
	convKnown bool
	convAsked bool
	viewSent  *string
	busy      string
	poked     time.Time
	alias     string
}

func (h *host) remote() bool { return h.name != "" }

func (h *host) dialer() client.Dialer {
	if h.remote() {
		return client.Host(h.name)
	}
	return client.Local{NoStart: true}
}

func (h *host) addr() string { return h.rep.Addr }

func (h *host) label() string {
	if !h.remote() {
		return locales.HostThisComputer()
	}
	return h.name
}

func (h *host) windows() bool {
	if !h.remote() {
		return runtime.GOOS == "windows"
	}
	return h.info.OS == "windows"
}

func (h *host) shortDir(dir string) string {
	if !h.remote() {
		return proto.ShortDir(dir)
	}
	sep, same := "/", func(a, b string) bool { return a == b }
	if h.windows() {
		sep, same = `\`, strings.EqualFold
	}
	home := strings.TrimSuffix(h.info.Home, sep)
	switch {
	case home == "":
	case same(dir, home):
		return "~"
	case len(dir) > len(home) && same(dir[:len(home)], home) && dir[len(home):len(home)+1] == sep:
		return "~" + dir[len(home):]
	}
	return dir
}

func (h *host) joinPath(dir, name string) string {
	if h.windows() {
		return strings.TrimRight(dir, `\/`) + `\` + name
	}
	return path.Join(dir, name)
}

func (h *host) stale() bool {
	if h.remote() || h.conn != connReady || h.daemonApp == "" {
		return false
	}
	return kerodStale(h.daemonApp, h.daemonFP)
}

func (h *host) version() string {
	if h.rep.DaemonVersion != "" {
		return h.rep.DaemonVersion
	}
	return h.daemonApp
}

func (a *App) local() *host { return a.hosts[0] }

func (a *App) hostOf(id string) *host {
	if h := a.owner[id]; h != nil {
		return h
	}
	return a.local()
}

func (a *App) hostNamed(name string) *host {
	for _, h := range a.hosts[1:] {
		if strings.EqualFold(h.name, name) {
			return h
		}
	}
	return nil
}

func (a *App) selectedHost() *host { return a.hostOf(a.selected) }

func (a *App) syncHosts() {
	for _, h := range a.hosts[1:] {
		h.cfg = a.hostPrefs(h.name)
	}
}

func (a *App) hostPrefs(name string) settings.Host {
	if cfg := a.set.Host(name); cfg != nil {
		return *cfg
	}
	return settings.Host{Name: name}
}

const hostsEvery = 60 * time.Second

func (a *App) refreshHosts() {
	if cl := a.local().cl; cl != nil {
		a.refreshHostsOn(cl)
	}
}

func (a *App) refreshHostsOn(cl *client.Client) {
	go func() {
		reps, load, err := cl.Hosts()
		if err != nil {
			return
		}
		a.hostsMu.Lock()
		for i, r := range reps {
			if last, ok := a.hostsLast[r.Host]; ok && r.Status == client.HostConnecting && failedLink(last.Status) {
				reps[i].Status, reps[i].Reason, reps[i].Detail = last.Status, last.Reason, last.Detail
			}
		}
		a.hostsLast = map[string]client.HostReport{}
		for _, r := range reps {
			a.hostsLast[r.Host] = r
		}
		key := hostsShown(reps)
		same := key == a.hostsKey
		a.hostsKey = key
		a.hostsMu.Unlock()
		if same {
			return
		}
		a.update(func() { a.applyHosts(reps, load) })
	}()
}

func failedLink(status string) bool {
	switch status {
	case client.HostUnreachable, client.HostNoDaemon, client.HostNoTuios, client.HostIncompatible, client.HostSignIn:
		return true
	}
	return false
}

func hostsShown(reps []client.HostReport) string {
	var b strings.Builder
	for _, r := range reps {
		fmt.Fprintf(&b, "%s|%s|%s|%s|%s|%s|%s|%d|%.1f|%d|%d|%d|%s\n", r.Host, r.Addr, r.Status, r.Reason, r.Detail,
			r.ApprovalURL, r.DaemonVersion, r.Cores, r.Load1, r.RTTMillis, r.Drops, r.Queued, r.Command)
	}
	return b.String()
}

func (a *App) watchHosts(cl *client.Client) {
	cl.WatchHosts(func() { a.refreshHostsOn(cl) })
	a.refreshHostsOn(cl)
	a.hostsWatch.Add(1)
	a.tickHosts(cl)
}

func (a *App) tickHosts(cl *client.Client) {
	if !a.hostsTicking.CompareAndSwap(false, true) {
		return
	}
	gen := a.hostsWatch.Load()
	var tick func()
	tick = func() {
		a.hostsMu.Lock()
		linked := len(a.hostsLast) > 0
		a.hostsMu.Unlock()
		if gen != a.hostsWatch.Load() || !linked {
			a.hostsTicking.Store(false)
			return
		}
		a.refreshHostsOn(cl)
		time.AfterFunc(hostsEvery, tick)
	}
	time.AfterFunc(hostsEvery, tick)
}

func (a *App) applyHosts(reps []client.HostReport, load client.HostReport) {
	a.localLoad = load
	if cl := a.local().cl; cl != nil && len(reps) > 0 {
		a.tickHosts(cl)
	}
	keep := []*host{a.local()}
	for _, r := range reps {
		h := a.hostNamed(r.Host)
		if h == nil {
			h = &host{name: r.Host, conn: connConnecting}
		}
		h.rep = r
		h.cfg = a.hostPrefs(r.Host)
		keep = append(keep, h)
	}
	for _, h := range a.hosts[1:] {
		if !slices.Contains(keep, h) {
			a.closeHost(h)
		}
	}
	a.hosts = keep
	a.hostsKnown = true
	first := map[string]string{}
	for _, h := range keep[1:] {
		h.alias = ""
		if in := h.rep.Instance; in != "" {
			if name, ok := first[in]; ok {
				h.alias = name
			} else {
				first[in] = h.name
			}
		}
	}
	a.mergeState(a.local(), proto.State{Projects: a.projectsOf(a.local()), Sessions: a.sessionsOf(a.local())})
	for _, h := range keep[1:] {
		a.followLink(h)
	}
	a.reselect()
	a.updateTitle()
	if a.setWin != nil {
		a.setWin.Invalidate()
	}
}

func (a *App) followLink(h *host) {
	if h.alias != "" {
		if h.cl != nil || h.dialing || h.loaded {
			a.closeHost(h)
			h.dialing = false
		}
		h.conn, h.err = connAlias, ""
		return
	}
	switch h.rep.Status {
	case client.HostUp:
		client.LinkBack(h.name)
		if h.cl != nil {
			h.conn, h.err = connReady, ""
		} else if !h.dialing && h.busy == "" {
			a.connectHost(h)
		}
	case client.HostIncompatible:
		h.conn, h.err = connVersion, h.rep.Reason
	case client.HostConnecting, client.HostReconnecting, "":
		h.conn = connConnecting
	default:
		h.conn, h.err = connFailed, h.rep.Reason
	}
}

func (a *App) closeHost(h *host) {
	h.gen++
	a.dropTerms(h)
	if h.cl != nil {
		go h.cl.Close()
		h.cl = nil
	}
	a.mergeState(h, proto.State{})
	h.loaded = false
	for id := range a.webs {
		if a.sessionOfPane(id) == nil {
			a.dropWeb(id)
		}
	}
}

func (a *App) connect() { a.connectHost(a.local()) }

func (a *App) connectHost(h *host) {
	h.gen++
	gen := h.gen
	if h.conn != connReady {
		h.conn = connConnecting
	}
	h.dialing = true
	go func() {
		var cl *client.Client
		var err error
		if !h.remote() {
			cl, err = client.Connect(false)
		} else {
			cl, err = client.ConnectHost(h.name)
		}
		a.update(func() { a.connected(h, gen, cl, err) })
	}()
}

const (
	dialOK = iota
	dialStopped
	dialProtocol
)

func hostDialError(name string, err error) (string, int) {
	if pm, ok := errors.AsType[*session.ProtocolMismatchError](err); ok {
		if _, refused := errors.AsType[*session.VerbCallError](pm.Cause); refused {
			return locales.HostOtherProtocol(name), dialProtocol
		}
		return locales.HostDaemonStopped(name), dialStopped
	}
	msg := err.Error()
	if strings.Contains(msg, "kill-server") {
		msg = strings.ReplaceAll(msg, "'tuios kill-server'", "'tuios kill-server' on "+name)
	}
	return msg, dialOK
}

func (a *App) connected(h *host, gen int, cl *client.Client, err error) {
	if h.gen != gen || !slices.Contains(a.hosts, h) {
		if cl != nil {
			go cl.Close()
		}
		return
	}
	h.dialing = false
	if err != nil {
		h.cl = nil
		if errors.Is(err, client.ErrVersion) {
			h.conn, h.err = connVersion, ""
			return
		}
		h.retries++
		if h.remote() && h.rep.Status == client.HostUp {
			h.conn = connFailed
			h.err, h.dialFail = hostDialError(h.name, err)
		} else if h.remote() {
			a.followLink(h)
		} else {
			h.conn, h.err = connFailed, err.Error()
		}
		a.retryLater(h)
		if !h.loaded {
			a.reselect()
		}
		return
	}
	h.loaded = false
	h.cl, h.conn, h.err, h.retries, h.dialFail = cl, connReady, "", 0, dialOK
	if !h.remote() {
		go func() {
			person := cl.ActsAsPerson()
			a.update(func() {
				if h.cl == cl {
					a.fromPane = !person
				}
			})
		}()
	}
	h.daemonApp, h.daemonFP = cl.Welcome.App, cl.Welcome.Build
	cl.OnEvent(func(m proto.Message) { a.update(func() { a.event(h, cl, m) }) })
	cl.Go("subscribe", nil, nil)
	h.viewSent = nil
	a.reportView()
	if !h.remote() {
		a.sendGrid(h, [2]int{})
	}
	if !h.remote() {
		a.watchHosts(cl)
		a.watchTransfers(cl)
		a.refreshCockpit()
	} else {
		go func() {
			goos, home := cl.HostInfo()
			a.update(func() {
				if h.cl == cl {
					h.info.OS, h.info.Home = goos, home
				}
			})
		}()
	}
	go func() {
		<-cl.Done()
		a.update(func() { a.disconnected(h, cl) })
	}()
}

func (a *App) retryLater(h *host) {
	gen := h.gen
	var wait time.Duration
	switch {
	case !h.remote():
		if h.retries >= 4 {
			return
		}
		wait = time.Duration(h.retries) * 400 * time.Millisecond
	default:
		wait = min(time.Second<<min(h.retries-1, 5), 30*time.Second)
	}
	time.AfterFunc(wait, func() {
		a.update(func() {
			if h.gen == gen && h.cl == nil && !h.dialing && slices.Contains(a.hosts, h) &&
				(!h.remote() || h.rep.Status == client.HostUp) {
				a.connectHost(h)
			}
		})
	})
}

func (a *App) reconnect(h *host) {
	if slices.Contains(a.hosts, h) && h.cl == nil && h.busy == "" && !h.dialing {
		a.connectHost(h)
	}
}

func (a *App) disconnected(h *host, cl *client.Client) {
	if h.cl != cl {
		return
	}
	h.cl = nil
	h.conn = connConnecting
	if !h.remote() {
		a.dropTerms(h)
		for _, s := range a.sessionsOf(h) {
			delete(a.statuses, s.ID)
		}
		time.AfterFunc(300*time.Millisecond, func() { a.update(func() { a.reconnect(h) }) })
		return
	}
	a.refreshHosts()
	time.AfterFunc(time.Second, func() {
		a.update(func() {
			if h.rep.Status == client.HostUp {
				a.reconnect(h)
			}
		})
	})
}

func (a *App) newPaneOn(s *proto.Session, host string) {
	if s == nil {
		return
	}
	at := a.focusOf(s)
	if at == "" {
		at = s.ID
	}
	a.split(s, proto.CreateParams{Split: at, Direction: "right", Host: host})
}

func (a *App) pokeHost(h *host) {
	local := a.local().cl
	if local == nil || time.Since(h.poked) < pokeEvery {
		return
	}
	h.poked = time.Now()
	name := h.name
	go func() {
		if err := local.RetryHost(name); err != nil {
			log.Printf("guios: dial %s: %v", name, err)
		}
	}()
}

func (a *App) pokeWhileLost(id string, st *client.Stream) {
	t := time.NewTicker(pokeEvery)
	defer t.Stop()
	for range t.C {
		if !st.Lost() {
			return
		}
		select {
		case <-st.Gone:
			return
		default:
		}
		a.update(func() {
			if s := a.session(a.selected); s != nil && slices.Contains(shownPanes(s), id) {
				a.pokeHost(a.hostOf(id))
			}
		})
	}
}

const pokeEvery = 5 * time.Second

func (a *App) dropTerms(h *host) {
	for id := range a.terms {
		if a.hostOf(id) == h {
			a.dropTerm(id)
		}
	}
}

func (a *App) sessionsOf(h *host) []proto.Session {
	var out []proto.Session
	for _, s := range a.st.Sessions {
		if a.hostOf(s.ID) == h {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) projectsOf(h *host) []proto.Project {
	var out []proto.Project
	for _, p := range a.st.Projects {
		if a.hostOf(p.ID) == h {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) mergeState(h *host, st proto.State) {
	var projects []proto.Project
	var sessions []proto.Session
	owner := map[string]*host{}
	for _, o := range a.hosts {
		ps, ss := st.Projects, st.Sessions
		if o != h {
			ps, ss = a.projectsOf(o), a.sessionsOf(o)
		}
		for _, p := range ps {
			owner[p.ID] = o
		}
		for _, s := range ss {
			owner[s.ID] = o
			for i := range s.Panes {
				p := &s.Panes[i]
				if e := a.webs[p.ID]; e != nil && !p.Named && p.URL == e.url && e.title != "" {
					p.Title = e.title
				}
				owner[p.ID] = o
			}
			for _, p := range s.Scratch {
				owner[p.ID] = o
			}
			for _, p := range s.Popups {
				owner[p.ID] = o
			}
		}
		projects = append(projects, ps...)
		sessions = append(sessions, ss...)
	}
	a.st.Projects, a.st.Sessions, a.owner = projects, sessions, owner
}

func (a *App) own(h *host, s proto.Session) {
	if a.owner == nil {
		a.owner = map[string]*host{}
	}
	a.owner[s.ID] = h
	a.owner[s.Project] = h
	for _, p := range s.Panes {
		a.owner[p.ID] = h
	}
	for _, p := range s.Popups {
		a.owner[p.ID] = h
	}
}

func (a *App) hostedName(s *proto.Session) string {
	name := a.railName(s)
	if h := a.hostOf(s.ID); h.remote() {
		return name + " · " + h.name
	}
	return name
}

func (a *App) allLoaded() bool {
	for _, h := range a.hosts {
		if !h.loaded && h.conn == connConnecting {
			return false
		}
	}
	return true
}

func neighbor(order []string, id string, have func(string) *proto.Session) string {
	i := slices.Index(order, id)
	if i < 0 {
		return ""
	}
	for _, x := range order[i+1:] {
		if have(x) != nil {
			return x
		}
	}
	for j := i - 1; j >= 0; j-- {
		if have(order[j]) != nil {
			return order[j]
		}
	}
	return ""
}

func (a *App) reselect() {
	if a.session(a.selected) != nil {
		return
	}
	ids := a.visibleOrder()
	switch {
	case len(ids) == 0 && a.allLoaded():
		a.selected = ""
	case len(ids) > 0 && (a.selected == "" || a.allLoaded()):
		a.selectSession(ids[0])
	}
}
