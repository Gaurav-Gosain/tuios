package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/terminal"
	"github.com/Gaurav-Gosain/mygo/transfer"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/clipgate"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/hints"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type connState int

const (
	connConnecting connState = iota
	connReady
	connVersion
	connFailed
	connAlias
)

type prefs struct {
	Selected      string                 `json:"selected,omitempty"`
	SidebarWidth  float32                `json:"sidebarWidth,omitempty"`
	SidebarHidden bool                   `json:"sidebarHidden,omitempty"`
	Collapsed     map[string]bool        `json:"collapsed,omitempty"`
	FontSize      float32                `json:"fontSize,omitempty"`
	Side          string                 `json:"side,omitempty"`
	SideTab       string                 `json:"sideTab,omitempty"`
	RightWidth    float32                `json:"rightWidth,omitempty"`
	SideWidth     float32                `json:"sideWidth,omitempty"`
	EndedOpen     bool                   `json:"endedOpen,omitempty"`
	ArchivedOpen  bool                   `json:"archivedOpen,omitempty"`
	Spawn         map[string]spawnPreset `json:"spawn,omitempty"`
	PaneAccents   map[string]string      `json:"paneAccents,omitempty"`
}

const (
	defaultSidebar = 268
	minSidebar     = 200
	maxSidebar     = 440
	defaultFont    = 13
	maxTerms       = 12
)

type termEntry struct {
	term    *terminal.Terminal
	stream  *client.Stream
	gate    *gated
	err     string
	started time.Time
}

type App struct {
	seenDark bool
	tillyS   tillyState

	diffW       map[uint64]float32
	tmls        map[string]*tmlView
	tmlSent     func(map[string]any)
	tmlWork     func(work func() func())
	diffClip    ui.Rect
	diffScrollY float32
	diffLine    func(l diffLinePick)
	diffHunk    func(c *ui.Context, hi int)
	diffWide    map[*transcriptview.Diff]float32
	diffAt      map[*transcriptview.Diff]diffBuilt

	leftCrowded, leftForced bool

	quitting  bool
	ck        cockpit
	sbNeeds   []ckNeed
	sbLabels  map[string]string
	sbSeen    map[[2]string]int
	motion    motionWatch
	usage     *usageView
	usageOpen bool
	sampler   usageSampler

	holds  map[string]*wsHold
	slides map[string]*wsSlide
	wsLeft map[string]leftWS
	area   ui.Rect

	win     *mygo.Window
	winOpen bool
	tray    trayIcon

	hosts        []*host
	hostsWatch   atomic.Int64
	hostsTicking atomic.Bool
	hostsMu      sync.Mutex
	hostsKey     string
	hostsLast    map[string]client.HostReport
	hostsKnown   bool
	localLoad    client.HostReport
	xfer         transfers
	owner        map[string]*host
	st           proto.State
	loaded       bool

	prefs         prefs
	set           settings.Settings
	applied       settings.Settings
	setWin        *mygo.Window
	ss            settingsState
	selected      string
	lastSession   string
	terms         map[string]*termEntry
	railCustom    railCustom
	dockCells     dockCells
	railPaneAsked map[string]string
	railPaneSeen  map[string]string
	webs          map[string]*webEntry
	ads           adBlock
	icons         favicons
	lru           []string
	closedPane    proto.CreateParams
	refs          map[string]*ui.Handle
	focus         map[string]string
	focusAsk      map[string]string
	keyAt         time.Time
	keyPane       string
	layoutDrag    struct {
		session, split string
		ratio          float64
	}
	fdrag      floatDrag
	gest       paneGesture
	mdrag      masterDrag
	floatHere  map[string]bool
	splitting  map[string]bool
	splitQueue map[string][]func()
	cardBox    map[string]ui.Rect
	stageShown bool
	guesses    map[string]*splitGuess
	palWarm    struct {
		at   time.Time
		done bool
	}
	sidebarSlide              sideSlide
	cmdAt                     time.Time
	wantFocus                 string
	popShown                  string
	tour                      tourState
	grid, gridSeen            [2]int
	cell                      cellSize
	paintScale                float32
	screenScale               float32
	winSeen, winGrew          [2]float32
	panesCrowded, crowdedLast bool
	narrowed                  map[string]bool
	early                     map[string][]byte
	nest, spotlight           bool
	mf                        multifocus
	shots                     map[string]*paneShot
	nav                       navigator
	go2                       gotoState
	fw                        fwdState
	pip                       pipState
	cast                      keycast
	saver                     saverState
	party                     celebration
	subOpen                   map[string]bool
	ka                        keepAwake
	sb                        sidebarKeys
	xp                        transfersPanel
	calm                      bool
	calmHeld                  int
	notes                     noteState
	pop                       popState
	notifyCfg                 config.NotifyConfig
	fromPane                  bool
	lastPal                   *palette
	badge                     int
	dbg                       debugCard
	sbr                       scrollBrowser
	prompt                    *promptState
	help                      helpState
	cm                        *copyMode
	mc                        *multiCopy
	cmScale                   float32
	refocused                 string

	active   bool
	focused  bool
	statuses map[string]proto.Status

	renaming        string
	renamingProject string
	renameBuf       string

	renameFrames int
	chrome       chrome

	pal          paletteState
	plugins      []pluginRow
	find         findState
	confirm      *confirmation
	pdlg         pluginDialogs
	wtAsk        *worktreeAsk
	endedAll     bool
	skills       skillCache
	sideDrag     float32
	pendingToast string
	lastToast    string
	tk           tuiosKeys

	copyFlash      time.Duration
	copyFlashColor ui.Color
	later          []func()

	hoverPane string
	hoverAt   [2]float32

	lastZone     dropZone
	previewKey   string
	previewSince time.Time
	previewShown bool
	copyText     string
	copyNote     string
	copyQuiet    bool
	copiedKey    string
	copiedAt     time.Time
	peek         peek

	picker              folderPicker
	side                sideState
	quick               quickTerm
	sw                  switchState
	ko                  keyOwner
	sf                  sheetField
	focusPrev, focusNow string
	cfgWatch            *config.Watcher
}

type confirmation struct {
	open       bool
	title      string
	detail     string
	action     string
	destroy    bool
	run        func()
	alt        string
	altRun     func()
	altDestroy bool
}

func newApp() *App {
	a := &App{terms: map[string]*termEntry{}, railPaneAsked: map[string]string{}, railPaneSeen: map[string]string{}, webs: map[string]*webEntry{}, statuses: map[string]proto.Status{}, active: true, focused: true, badge: -1,
		refs: map[string]*ui.Handle{}, focus: map[string]string{}}
	a.loadPrefs()
	a.loadBackup()
	a.set = settings.Load()
	loadTuiosSettings(&a.set)
	client.SetPaneEnv(a.set.Env)
	a.ss.problems = settings.Problems()
	a.applied = a.set.Clone()
	a.selected = a.prefs.Selected
	a.hosts = []*host{{conn: connConnecting}}
	return a
}

func prefsPath() string { return filepath.Join(proto.Dir(), "app.json") }

func (a *App) loadPrefs() {
	if b, err := os.ReadFile(prefsPath()); err == nil {
		if err := json.Unmarshal(b, &a.prefs); err != nil {
			log.Printf("guios: %s: %v", prefsPath(), err)
		}
	}
	if a.prefs.SidebarWidth == 0 {
		a.prefs.SidebarWidth = defaultSidebar
	}
	a.prefs.SidebarWidth = min(max(a.prefs.SidebarWidth, minSidebar), maxSidebar)
	if a.prefs.RightWidth != 0 {
		a.prefs.RightWidth = min(max(a.prefs.RightWidth, minSidebar), maxSidebar)
	}
	if a.prefs.FontSize == 0 {
		a.prefs.FontSize = defaultFont
	}
	if a.prefs.Collapsed == nil {
		a.prefs.Collapsed = map[string]bool{}
	}
}

func (a *App) savePrefs() {
	a.prefs.Selected = a.selected
	b, err := json.MarshalIndent(a.prefs, "", "  ")
	if err != nil {
		return
	}
	if err := writePrivate(prefsPath(), b); err != nil {
		log.Printf("guios: save %s: %v", prefsPath(), err)
	}
}

func writePrivate(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (a *App) update(fn func()) {
	if a.win != nil {
		a.win.Update(fn)
	}
}

func (a *App) event(h *host, cl *client.Client, m proto.Message) {
	if h.cl != cl {
		return
	}
	switch m.Event {
	case "state":
		if m.State != nil {
			a.setState(h, *m.State)
		}
		if !h.remote() {
			a.nudgeUsage()
		}
	case "daemon":
		if !h.remote() && m.Daemon != nil && m.Daemon.Type == "option-set" {
			a.tuiosOptionSet(m.Daemon.Key, m.Daemon.Value)
			return
		}
		if !h.remote() && m.Daemon != nil && m.Daemon.Type == "plugin-ui" {
			a.pluginUIEvent(m.Daemon.PluginUI)
			return
		}
		if !h.remote() && m.Daemon != nil && m.Daemon.Type == "tml-surface" {
			a.tmlEvent(m.Daemon)
			return
		}
		if !h.remote() {
			a.cockpitEvent(m.Daemon)
			a.nudgeUsage()
		}
	case "notice":
		n := m.Notice
		s := a.session(n.Session)
		if s == nil || a.watching(n.Session) {
			return
		}
		if a.calm {
			a.calmHeld++
			return
		}
		title := n.Title
		if title == "" {
			title = s.DisplayName(a.set.SessionName)
		}
		if h.remote() {
			title = h.name + ": " + title
		}
		a.showNotification(n.Session, title, n.Body)
	}
}

func (a *App) setState(h *host, st proto.State) {
	first, hostFirst := !a.loaded, !h.loaded
	h.loaded = true
	if st.Conversations != h.convGen || hostFirst {
		h.convGen, h.convKnown = st.Conversations, false
	}
	var dragged *proto.Layout
	if s := a.session(a.layoutDrag.session); s != nil {
		dragged = s.Layout
	}
	before := a.snapshotSessions()
	prevFocus := map[string]string{}
	for _, s := range a.st.Sessions {
		if a.hostOf(s.ID) == h {
			prevFocus[s.ID] = s.Focus
		}
	}
	order := a.visibleOrder()
	inPane := ""
	if s := a.session(a.selected); s != nil {
		inPane = a.focusOf(s)
	}
	if old := a.session(a.selected); old != nil && a.hostOf(old.ID) == h {
		for i := range st.Sessions {
			if st.Sessions[i].ID == old.ID {
				a.rememberClosed(old, &st.Sessions[i])
				break
			}
		}
	}
	a.mergeState(h, st)
	a.loaded = true
	a.adoptDaemonFocus(prevFocus)
	if !h.remote() {
		a.followPanes()
	}
	a.shareAgentStates()
	a.holdSwitches(before)
	if s := a.session(a.layoutDrag.session); s != nil && s.Layout.SameShape(dragged) {
		s.Layout = dragged
	}
	live := map[string]bool{}
	for _, s := range a.st.Sessions {
		for _, p := range s.Panes {
			live[p.ID] = true
		}
		for _, p := range s.Popups {
			live[p.ID] = true
		}
	}
	a.heldPanes(live)
	for sid, v := range a.side.views {
		if a.session(sid) == nil && v.file != nil && v.file.look != nil {
			v.file.look.close()
			v.file.look = nil
		}
	}
	for id := range a.terms {
		if !live[id] {
			a.dropTerm(id)
		}
	}
	for id := range a.webs {
		if !live[id] {
			a.dropWeb(id)
		}
	}
	a.quickChanged()
	if s := a.session(a.selected); s != nil {
		for _, id := range shownPanes(s) {
			a.ensureTerm(id)
		}
	}
	switch s := a.session(a.selected); {
	case s == nil:
		if next := neighbor(order, a.selected, a.session); next != "" {
			a.selectSession(next)
		} else {
			a.reselect()
		}
	case first || hostFirst && a.hostOf(a.selected) == h:
		a.selectSession(a.selected)
	case inPane != "" && s.PaneByID(inPane) == nil && !live[inPane]:
		a.defer_(a.focusTerminal)
	}
	a.notify(first)
	a.updateTitle()
}

func (a *App) showNotification(id, title, body string) {
	if !mygo.NotificationsSupported() {
		return
	}
	n := mygo.NewNotification(mygo.NotificationOptions{ID: "session/" + id, Group: id, Title: title, Body: body, Silent: !a.set.NotifySound})
	n.OnClick(func() {
		a.update(func() {
			a.selectSession(id)
			a.showWindow()
		})
		n.Close()
	})
	go func() {
		if err := n.Show(); err != nil {
			log.Printf("guios: notification: %v", err)
		}
	}()
}

func (a *App) notify(first bool) {
	waiting := 0
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		if h := a.hostOf(s.ID); h.remote() && h.conn != connReady {
			continue
		}
		prev, seen := a.statuses[s.ID]
		a.statuses[s.ID] = s.Status
		if s.Status == proto.Waiting {
			waiting++
		}
		if first || !seen || prev == s.Status || a.watching(s.ID) {
			continue
		}
		if !a.hostOf(s.ID).remote() && a.inboxNotifies() {
			continue
		}
		var title, body string
		switch {
		case s.Status == proto.Waiting && a.set.NotifyWaiting:
			title, body = locales.NotifyNeedsYouTitle(a.hostedName(s)), s.Message
			if body == "" {
				body = locales.NotifyWaitingBody()
			}
		case s.Status == proto.Failed && a.set.NotifyFailed:
			title, body = locales.NotifyFailedTitle(a.hostedName(s)), s.Message
			if body == "" {
				body = locales.NotifyFailedBody(s.PaneName())
			}
		case a.calm && s.Status == proto.Idle && prev == proto.Working && s.Unread && a.set.NotifyDone:
			a.calmHeld++
			continue
		case s.Status == proto.Idle && prev == proto.Working && s.Unread && a.set.NotifyDone && (s.Agent != "" || s.Message != ""):
			title, body = locales.NotifyDoneTitle(a.hostedName(s)), s.Message
			if body == "" {
				body = locales.NotifyDoneBody(s.Agent, a.hostOf(s.ID).shortDir(s.WorkDir()))
			}
		default:
			continue
		}
		if a.set.BounceDock && (s.Status == proto.Waiting || s.Status == proto.Failed) {
			mygo.App.Dock.Bounce(false)
		}
		a.showNotification(s.ID, title, body)
	}
	for id := range a.statuses {
		if h := a.hostOf(id); a.session(id) == nil || h.remote() && h.conn != connReady {
			delete(a.statuses, id)
		}
	}
	if !a.set.DockBadge {
		waiting = 0
	}
	if waiting != a.badge {
		a.badge = waiting
		mygo.App.SetBadgeCount(waiting)
	}
}

func (a *App) updateTitle() {
	if a.win == nil {
		return
	}
	title := "guios"
	if s := a.session(a.selected); s != nil {
		title = a.hostedName(s)
	}
	a.win.SetTitle(title)
}

func (a *App) localSession(name string) *proto.Session {
	if name == "" {
		return nil
	}
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		if !a.hostOf(s.ID).remote() && (s.ID == name || a.sessionName(s.ID) == name) {
			return s
		}
	}
	return nil
}

func (a *App) session(id string) *proto.Session {
	if id == "" {
		return nil
	}
	for i := range a.st.Sessions {
		if a.st.Sessions[i].ID == id {
			return &a.st.Sessions[i]
		}
	}
	return nil
}

func (a *App) project(id string) *proto.Project {
	for i := range a.st.Projects {
		if a.st.Projects[i].ID == id {
			return &a.st.Projects[i]
		}
	}
	return nil
}

type group struct {
	host     *host
	project  proto.Project
	sessions []*proto.Session
	first    bool
}

func (g group) key() string {
	if g.project.ID == "" && g.host.remote() {
		return "other:" + g.host.name
	}
	return g.project.ID
}

func (a *App) groups() []group {
	var gs []group
	for _, h := range a.hosts {
		gs = append(gs, a.hostGroups(h)...)
	}
	return gs
}

func (a *App) hostGroups(h *host) []group {
	var gs []group
	known := map[string]bool{}
	for _, p := range a.st.Projects {
		if a.hostOf(p.ID) != h {
			continue
		}
		known[p.ID] = true
		g := group{host: h, project: p}
		for i := range a.st.Sessions {
			if a.st.Sessions[i].Project == p.ID {
				g.sessions = append(g.sessions, &a.st.Sessions[i])
			}
		}
		gs = append(gs, g)
	}
	other := group{host: h, project: proto.Project{ID: "", Name: locales.SidebarOtherProject()}}
	for i := range a.st.Sessions {
		if s := &a.st.Sessions[i]; !known[s.Project] && a.hostOf(s.ID) == h {
			other.sessions = append(other.sessions, s)
		}
	}
	if len(other.sessions) > 0 {
		gs = append(gs, other)
	}
	return gs
}

func (a *App) collapsed(g group) bool { return a.prefs.Collapsed[g.key()] }

func (a *App) visibleOrder() []string {
	var ids []string
	for _, g := range a.groups() {
		for _, s := range g.sessions {
			if !a.collapsed(g) || s.ID == a.selected {
				ids = append(ids, s.ID)
			}
		}
	}
	return ids
}

func (a *App) selectSession(id string) {
	if a.session(id) == nil {
		return
	}
	changed := a.selected != id
	if changed {
		a.lastSession = a.selected
	}
	a.selected = id
	s := a.session(id)
	if h := a.hostOf(id); h.remote() && h.conn != connReady {
		a.pokeHost(h)
	}
	for _, p := range s.Panes {
		a.ensureTerm(p.ID)
	}
	if pane := a.focusOf(s); pane != "" {
		a.touch(pane)
	}
	a.focusTerminal()
	a.reportView()
	a.updateTitle()
	if changed {
		a.savePrefs()
	}
}

func (a *App) watching(id string) bool {
	return id != "" && id == a.selected && a.active && a.focused && !a.ck.open
}

func (a *App) reportView() {
	shown := a.selectedHost()
	for _, h := range a.hosts {
		if h.cl == nil {
			continue
		}
		id := ""
		switch {
		case a.watching(a.selected) && h == shown:
			id = a.selected
		}
		if h.viewSent != nil && *h.viewSent == id {
			continue
		}
		h.viewSent = &id
		h.cl.Go("view", proto.ViewParams{ID: id}, nil)
	}
}

func (a *App) touch(id string) {
	a.lru = slices.DeleteFunc(a.lru, func(x string) bool { return x == id })
	a.lru = append(a.lru, id)
	for len(a.lru) > maxTerms {
		a.dropTerm(a.lru[0])
	}
}

func (a *App) dropTerm(id string) {
	if e := a.terms[id]; e != nil {
		a.paneGoes(id, false)
		if e.term != nil {
			e.term.Close()
		}
		if e.stream != nil {
			e.stream.Close()
		}
		delete(a.terms, id)
	}
	delete(a.early, id)
	a.dropCopyPane(id)
	if a.find.pane == id {
		a.find.pane = ""
	}
	a.lru = slices.DeleteFunc(a.lru, func(x string) bool { return x == id })
}

func (g *gated) UseTheme(th *terminal.Theme) error {
	if th == nil {
		return nil
	}
	rgba := func(c ui.Color) color.RGBA { return color.RGBA{c.R, c.G, c.B, c.A} }
	pal := make([]color.RGBA, len(th.Palette))
	for i, c := range th.Palette {
		pal[i] = rgba(c)
	}
	return g.UseColors(client.Colors{Background: rgba(th.Background), Foreground: rgba(th.Foreground), Palette: pal})
}

type gated struct {
	*client.Stream
	ready chan struct{}
	app   *App
	pane  string

	mu   sync.Mutex
	past [][]byte

	resize paneResize
}

func (g *gated) Write(p []byte) (int, error) {
	if g.passed(p) {
		keyAudit("write", string(p), g.pane+" past")
		return g.Stream.Write(p)
	}
	if g.app != nil && g.app.fillSlot(g.pane, p) {
		keyAudit("write", string(p), g.pane+" slot")
		return len(p), nil
	}
	keyAudit("write", string(p), g.pane)
	return g.Stream.Write(p)
}

func (g *gated) sendPast(t *terminal.Terminal, p []byte) {
	g.mu.Lock()
	g.past = append(g.past, p)
	g.mu.Unlock()
	t.Send(p)
}

func (g *gated) passed(p []byte) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.past) == 0 || string(g.past[0]) != string(p) {
		return false
	}
	g.past = g.past[1:]
	return true
}

func (g *gated) Read(p []byte) (int, error) {
	<-g.ready
	return g.Stream.Read(p)
}

func (a *App) ensureTerm(id string) {
	h := a.hostOf(id)
	if a.terms[id] != nil || h.conn != connReady || !h.loaded || a.isBrowser(id) {
		return
	}
	e := &termEntry{started: time.Now()}
	a.terms[id] = e
	dialer := h.dialer()
	go func() {
		if attachDelay > 0 {
			time.Sleep(attachDelay)
		}
		stream, err := client.AttachVia(dialer, id)
		if err != nil {
			a.update(func() {
				if a.terms[id] == e {
					e.err = err.Error()
				}
			})
			return
		}
		g := &gated{Stream: stream, ready: make(chan struct{}), app: a, pane: id}
		o := a.termOptions(id, g)
		o.ResizeByConn = true
		term, err := terminal.New(o)
		if err != nil {
			stream.Close()
			a.update(func() {
				if a.terms[id] == e {
					e.err = err.Error()
				}
			})
			return
		}
		term.Resize(stream.Welcome.Cols, stream.Welcome.Rows)
		stream.OnResized = term.Resize
		stream.OnHistory = func(ids bool) { term.SetScrollback(a.set.PaneScrollback(ids)) }
		stream.OnLink = func(up bool) {
			a.update(func() {})
			if !up {
				go a.pokeWhileLost(id, stream)
			}
		}
		close(g.ready)
		a.update(func() {
			if a.terms[id] != e {
				term.Close()
				stream.Close()
				return
			}
			e.term, e.stream, e.gate = term, stream, g
			a.flushTypeahead(id, e)
			if a.selected == id {
				a.focusTerminal()
			}
		})
	}()
}

const (
	termPadX = 10
	termPadY = 6
)

func (a *App) termFont() terminal.Font {
	f := terminal.Font{Family: a.termFamily(), Size: a.set.FontSize, Weight: a.set.FontWeight,
		LineHeight: a.set.LineHeight, Thicken: a.set.Thicken}
	if !a.set.Ligatures {
		f.Features = []string{"-calt", "-liga", "-dlig"}
	}
	return f
}

func (a *App) termThemes() (light, dark *terminal.Theme) {
	l := a.looks()
	return l.light.term, l.dark.term
}

var commandKeys = map[ui.Key]byte{
	ui.KeyBackspace: 0x15,
	ui.KeyLeft:      0x01,
	ui.KeyRight:     0x05,
}

func (a *App) termOptions(id string, conn *gated) terminal.Options {
	light, dark := a.termThemes()
	o := terminal.Options{
		Conn:             conn,
		Font:             a.termFont(),
		Theme:            light,
		DarkTheme:        dark,
		Cursor:           map[string]terminal.CursorStyle{"block": terminal.CursorBlock, "bar": terminal.CursorBar, "underline": terminal.CursorUnderline}[a.set.Cursor],
		NoBlink:          !a.set.CursorBlink || a.calm,
		OptionAsAlt:      a.set.OptionAsAlt,
		ClipboardRead:    map[string]terminal.ClipboardAccess{"ask": terminal.ClipboardAsk, "allow": terminal.ClipboardAllow, "deny": terminal.ClipboardDeny}[a.set.Clipboard],
		NoClipboardWrite: clipgate.Off(),
		AllowClipboardWrite: func(_ string, focused bool) bool {
			return clipgate.Allows(focused)
		},
		RightClick:       map[string]terminal.RightClickAction{"menu": terminal.RightClickContextMenu, "paste": terminal.RightClickPaste, "copyOrPaste": terminal.RightClickCopyOrPaste}[a.set.RightClick],
		Transparent:      true,
		Padding:          terminal.Padding{X: termPadX, Y: termPadY},
		PaddingColor:     terminal.PaddingExtend,
		MinimumContrast:  a.set.MinContrast,
		ScrollMultiplier: terminal.ScrollMultiplier{Precision: a.set.ScrollPrecision, Discrete: a.set.ScrollDiscrete},
		Scrollback:       a.set.ScrollbackBytes(),
		OnZoom: func(z terminal.Zoom) bool {
			a.zoom(z.Steps, z.Reset)
			return true
		},
		OnClear: func(terminal.Clear) bool {
			go func() {
				if err := conn.Clear(proto.ClearScreen); err != nil {
					a.update(func() { a.toast(err.Error()) })
				}
			}()
			return true
		},
		OnKeyEvent: func(ev ui.InputEvent) bool {
			mods, key := ev.Mods, ev.Key
			a.keyAt, a.keyPane = time.Now(), id
			if a.saverTakes() {
				return true
			}
			if a.ownKey(id, ev) || a.keyDown(id, mods, key) {
				return true
			}
			a.mirrorKey(id, mods, key)
			if runtime.GOOS != "darwin" || mods != ui.Super {
				return false
			}
			b, ok := commandKeys[key]
			if !ok {
				return false
			}
			t := a.termFor(id)
			if t == nil {
				return false
			}
			t.Send([]byte{b})
			return true
		},
		OnText: func(ev ui.InputEvent) bool {
			if a.saverTakes() {
				return true
			}
			if a.ownText(id, ev) || a.takeTyped([]byte(ev.Text)) {
				return true
			}
			a.mirrorText(id, ev.Text)
			return false
		},
		OnNearTop: func() {
			if t := a.termFor(id); t != nil {
				go conn.FetchHistory(t)
			}
		},
		OpenLink: func(link string) bool { return a.openPaneLink(id, link) },
		OnPaste: func(d transfer.Data) bool {
			if a.viewerBlocks(id) || a.pasteImage(id, d) {
				return true
			}
			a.mirrorPaste(id, d)
			return false
		},
		CopyFlash:      a.copyFlash,
		CopyFlashColor: a.copyFlashColor,
		OnCopy: func(_ string, by terminal.CopySource) {
			if by == terminal.CopySelect && (a.copyFlash <= 0 || mygo.Theme.Preferences().ReduceMotion) {
				a.toast(locales.ToastCopiedToClipboard())
				if a.win != nil {
					a.win.Invalidate()
				}
			}
		},
	}
	if a.set.CopyOnSelect {
		o.CopyOnSelect = terminal.CopyOnSelectClipboard
	}
	if a.hostOf(id).remote() {
		o.OnPaste = func(d transfer.Data) bool { return a.remotePaste(id, d) }
	}
	return o
}

func (a *App) zoom(steps int, reset bool) {
	s := a.set
	s.FontSize = min(max(s.FontSize+float32(steps), 8), 36)
	if reset {
		s.FontSize = settings.Default().FontSize
	}
	if s.FontSize != a.set.FontSize {
		a.applySettings(s)
	}
}

func (a *App) applySettings(s settings.Settings) { a.apply(s, true) }

func (a *App) apply(s settings.Settings, save bool) {
	old := a.applied
	a.set, a.applied = s, s.Clone()
	if save {
		if err := settings.Save(s); err != nil {
			a.toast(locales.ToastSaveSettingsFailed(err.Error()))
		}
		go func() {
			if err := saveTuiosSettings(old, s); err != nil {
				a.update(func() { a.toast(locales.ToastSaveSettingsFailed(err.Error())) })
			}
		}()
	}
	client.SetPaneEnv(s.Env)
	if old.ShowKeys != s.ShowKeys {
		a.cast.on = nil
	}
	font := old.FontFamily != s.FontFamily || old.FontSize != s.FontSize || old.FontWeight != s.FontWeight ||
		old.LineHeight != s.LineHeight || old.Ligatures != s.Ligatures || old.Thicken != s.Thicken
	themes := old.LightTheme != s.LightTheme || old.DarkTheme != s.DarkTheme
	anew := old.Cursor != s.Cursor || old.CursorBlink != s.CursorBlink || old.OptionAsAlt != s.OptionAsAlt ||
		old.Clipboard != s.Clipboard || old.RightClick != s.RightClick
	light, dark := a.termThemes()
	retune := func(t *terminal.Terminal) {
		if font {
			t.SetFont(a.termFont())
		}
		if themes {
			t.SetTheme(light, dark)
		}
		if old.MinContrast != s.MinContrast {
			t.SetMinimumContrast(s.MinContrast)
		}
		if old.ScrollPrecision != s.ScrollPrecision || old.ScrollDiscrete != s.ScrollDiscrete {
			t.SetScrollMultiplier(terminal.ScrollMultiplier{Precision: s.ScrollPrecision, Discrete: s.ScrollDiscrete})
		}
		if old.CopyOnSelect != s.CopyOnSelect {
			mode := terminal.CopyOnSelectNone
			if s.CopyOnSelect {
				mode = terminal.CopyOnSelectClipboard
			}
			t.SetCopyOnSelect(mode)
		}
	}
	for id, e := range a.terms {
		if e.term == nil {
			continue
		}
		if anew {
			a.dropTerm(id)
			continue
		}
		retune(e.term)
	}
	if t := a.quickTermFor(a.quick.pane); t != nil {
		if anew {
			a.dropQuick()
			if a.quick.shown {
				a.attachQuick()
			}
		} else {
			retune(t)
		}
	}
	if old.Appearance != s.Appearance && a.win != nil {
		mygo.Theme.SetSource(mygo.ThemeSource(s.Appearance))
	}
	if old.Language != s.Language && a.win != nil {
		mygo.App.SetLocale(localeTag(s.Language))
	}
	if old.Vibrancy != s.Vibrancy && a.win != nil {
		a.win.SetVibrancy(vibrancyFor(s))
	}
	if old.DockBadge != s.DockBadge {
		a.notify(true)
	}
	if old.TrayCounts != s.TrayCounts {
		a.trayChanged()
	}
	if old.AppIcon != s.AppIcon && a.win != nil {
		a.changeAppIcon()
	}
	if (old.BlockAds != s.BlockAds || !slices.Equal(old.AdLists, s.AdLists)) && (a.ads.started || len(a.webs) > 0) {
		a.applyAdBlock()
	}
	if !slices.Equal(old.Hosts, s.Hosts) && a.win != nil {
		a.syncHosts()
	}
	if a.win != nil {
		a.win.Invalidate()
	}
	if a.setWin != nil {
		a.setWin.Invalidate()
	}
	if a.quick.win != nil {
		a.quick.win.Invalidate()
	}
}

func (a *App) watchConfig() {
	dir := filepath.Dir(settings.Path())
	for {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return
		}
		ctx, stop := context.WithCancel(context.Background())
		w, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{HintsOnly: true})
		if err != nil {
			stop()
			return
		}
		linked := filepath.Dir(settings.Target())
		if linked != dir {
			go a.watchLinkedConfig(ctx, linked)
		}
		for {
			if _, err := w.Next(context.Background()); err != nil {
				break
			}
			a.reloadConfig()
			if filepath.Dir(settings.Target()) != linked {
				break
			}
		}
		stop()
		w.Close()
	}
}

func (a *App) watchLinkedConfig(ctx context.Context, dir string) {
	w, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{HintsOnly: true})
	if err != nil {
		return
	}
	defer w.Close()
	for {
		if _, err := w.Next(ctx); err != nil {
			return
		}
		a.reloadConfig()
	}
}

func (a *App) reloadConfig() {
	cur := settings.Load()
	problems := settings.Problems()
	a.update(func() {
		changed := strings.Join(problems, "\n") != strings.Join(a.ss.problems, "\n")
		a.ss.problems = problems
		tuiosHeld(&cur, a.applied)
		if !reflect.DeepEqual(cur, a.applied) {
			a.apply(cur, false)
		}
		if changed && len(problems) > 0 {
			a.toast(locales.ToastConfigProblems(len(problems)))
		}
		if a.setWin != nil {
			a.setWin.Invalidate()
		}
	})
}

func vibrancyFor(s settings.Settings) mygo.Vibrancy {
	if s.Vibrancy {
		return mygo.VibrancySidebar
	}
	return mygo.VibrancyNone
}

var lineSuffix = regexp.MustCompile(`(:\d+){1,2}$`)

func (a *App) openPaneLink(id, link string) bool {
	if a.openLink(id, link) {
		return true
	}
	if hints.OpenableScheme(link) {
		return false
	}
	a.toast(locales.LinkNoFile(link))
	return true
}

func (a *App) openLink(id, link string) bool {
	if h := a.hostOf(id); h.remote() {
		if u, err := url.Parse(link); err == nil && strings.Contains(link, "://") {
			switch strings.ToLower(u.Scheme) {
			case "http", "https":
				return false
			case "file":
				a.openRemotePath(h, id, u.Path)
			default:
				a.toast(locales.HostLinkRefused(h.name, u.Scheme))
			}
			return true
		}
		a.openRemotePath(h, id, link)
		return true
	}
	scheme := linkScheme(link)
	if strings.Contains(link, "://") {
		return a.openSchemeLink(id, link, scheme)
	}
	if path := a.resolvePath(id, link); path != "" {
		a.openPath(path)
		return true
	}
	if scheme != "" {
		return a.openSchemeLink(id, link, scheme)
	}
	if name, _, found := strings.Cut(link, ":"); found && !strings.ContainsAny(name, "/\\") {
		a.toast(locales.LinkRefused(name))
		return true
	}
	return false
}

func (a *App) openSchemeLink(id, link, scheme string) bool {
	switch {
	case scheme == "file":
		u, err := url.Parse(link)
		if err != nil {
			return true
		}
		if path := a.resolvePath(id, u.Path); path != "" {
			a.openPath(path)
		}
	case hints.OpenableScheme(link):
		a.openExternal(link)
	default:
		a.toast(locales.LinkRefused(scheme))
	}
	return true
}

func linkScheme(link string) string {
	u, err := url.Parse(link)
	if err != nil || len(u.Scheme) < 2 || u.Opaque != "" && strings.Trim(u.Opaque, "0123456789:") == "" {
		return ""
	}
	return strings.ToLower(u.Scheme)
}

func networkPath(goos, path string) bool {
	return goos == "windows" && len(path) > 1 && strings.ContainsRune("/\\", rune(path[0])) && strings.ContainsRune("/\\", rune(path[1]))
}

func (a *App) resolvePath(id, link string) string {
	path := lineSuffix.ReplaceAllString(link, "")
	if networkPath(runtime.GOOS, path) {
		return ""
	}
	if strings.HasPrefix(path, "~/") || runtime.GOOS == "windows" && strings.HasPrefix(path, `~`) {
		path = filepath.Join(proto.Home(), path[2:])
	}
	if !filepath.IsAbs(path) {
		if dir := a.workDir(id); dir != "" {
			path = filepath.Join(dir, path)
		}
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

func (a *App) workDir(id string) string {
	for i := range a.st.Sessions {
		if p := a.st.Sessions[i].PaneByID(id); p != nil {
			return p.WorkDir()
		}
	}
	if s := a.session(id); s != nil {
		return s.WorkDir()
	}
	return ""
}

func (a *App) call(id, method string, params any, done func(err error)) {
	a.callOn(a.hostOf(id), method, params, done)
}

func (a *App) callOn(h *host, method string, params any, done func(err error)) {
	if h.cl == nil {
		err := errors.New(locales.HostNotConnected(h.label()))
		if done != nil {
			done(err)
		} else {
			a.toast(err.Error())
		}
		return
	}
	h.cl.Go(method, params, func(err error) {
		if done != nil || err != nil {
			a.update(func() {
				if done != nil {
					done(err)
				} else {
					a.toast(err.Error())
				}
			})
		}
	})
}

func (a *App) toast(msg string) {
	msg = a.plainText(msg)
	a.pendingToast, a.lastToast = msg, msg
}

func (a *App) newSession(projectID string) {
	h := a.selectedHost()
	if projectID != "" {
		h = a.hostOf(projectID)
	}
	a.newSessionOn(h, projectID)
}

func (a *App) newSessionOn(h *host, projectID string) { a.newNamedSession(h, projectID, "") }

func (a *App) newNamedSession(h *host, projectID, name string) {
	if h.cl == nil {
		return
	}
	p := proto.CreateParams{Project: projectID, Name: name}
	if cur := a.session(a.selected); cur != nil && a.hostOf(cur.ID) == h {
		if projectID == "" || cur.Project == projectID {
			p.Project, p.After = cur.Project, cur.ID
			if a.set.NewSessionDir == "current" {
				p.Dir = cur.WorkDir()
			}
		}
		p.Cols, p.Rows = max(cur.Cols, shownPaneCols), cur.Rows
	}
	home := proto.Home()
	if h.remote() {
		home = "~"
	}
	if a.set.NewSessionDir == "home" {
		p.Dir = home
	}
	if p.Project == "" && len(a.projectsOf(h)) == 0 {
		p.Dir = home
	}
	a.create(h, p, "")
}

func (a *App) create(h *host, p proto.CreateParams, expand string) {
	cl := h.cl
	if cl == nil {
		return
	}
	go func() {
		var s proto.Session
		err := cl.Call("create", p, &s)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			if expand != "" {
				delete(a.prefs.Collapsed, expand)
			}
			a.addPending(h, s)
			a.selectSession(s.ID)
		})
	}()
}

func (a *App) addPending(h *host, s proto.Session) {
	if a.session(s.ID) != nil {
		return
	}
	a.own(h, s)
	a.st.Sessions = append(a.st.Sessions, s)
	if a.project(s.Project) == nil {
		a.st.Projects = append(a.st.Projects, proto.Project{ID: s.Project, Name: proto.DirName(s.Dir), Dir: s.Dir})
	}
}

func (a *App) openProject() {
	if h := a.selectedHost(); h.remote() || len(a.hosts) > 1 {
		a.openProjectOn(h)
		return
	}
	h := a.local()
	if h.cl == nil {
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win, Title: locales.OpenProjectTitle(), Directory: true, ButtonLabel: locales.CommonOpen(),
			Message: locales.OpenProjectMessage(),
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.update(func() { a.openProjectAt(h, paths[0]) })
	}()
}

func (a *App) openProjectAt(h *host, dir string) {
	cl, local := h.cl, !h.remote()
	if cl == nil {
		return
	}
	go a.openProjectDirs(h, cl, []string{dir}, local)
}

func (a *App) openProjectDirs(h *host, cl *client.Client, dirs []string, local bool) {
	seen := map[string]bool{}
	var errs []error
	for _, dir := range dirs {
		if local && !filepath.IsAbs(dir) {
			errs = append(errs, fmt.Errorf("not an absolute directory: %s", dir))
			continue
		}
		var p proto.Project
		if err := cl.Call("project.create", proto.ProjectParams{Dir: dir}, &p); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dir, err))
			continue
		}
		if seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		var s proto.Session
		if err := cl.Call("create", proto.CreateParams{Project: p.ID, Dir: dir}, &s); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dir, err))
			continue
		}
		a.update(func() {
			if h.cl != cl {
				return
			}
			delete(a.prefs.Collapsed, p.ID)
			if a.project(p.ID) == nil {
				a.st.Projects = append(a.st.Projects, p)
			}
			a.addPending(h, s)
			a.selectSession(s.ID)
		})
	}
	if err := errors.Join(errs...); err != nil {
		a.update(func() {
			if h.cl == cl {
				a.toast(err.Error())
			}
		})
	}
}

func busy(s *proto.Session) bool {
	return s.Status != proto.Exited && s.Running
}

func (a *App) closeSession(id string, ask bool) {
	s := a.session(id)
	if s == nil {
		return
	}
	if ask && s.Worktree != nil && a.hostOf(id).cl != nil {
		a.askCloseWorktree(id)
		return
	}
	if ask && a.set.ConfirmClose && busy(s) {
		name := s.DisplayName(a.set.SessionName)
		a.confirm = &confirmation{
			open:    true,
			title:   locales.ConfirmCloseTitle(name),
			detail:  locales.ConfirmCloseSessionDetail(s.Process),
			action:  locales.ActionCloseSession(),
			destroy: true,
			run:     func() { a.closeSession(id, false) },
		}
		return
	}
	a.endSession(id, proto.CloseParams{ID: id})
}

func (a *App) endSession(id string, p proto.CloseParams) {
	s := a.session(id)
	if s == nil {
		return
	}
	h := a.hostOf(id)
	if id == a.selected {
		ids := a.visibleOrder()
		i := slices.Index(ids, id)
		next := ""
		if i >= 0 && i+1 < len(ids) {
			next = ids[i+1]
		} else if i > 0 {
			next = ids[i-1]
		}
		a.selected = next
		if next != "" {
			a.selectSession(next)
		}
	}
	for _, p := range s.Panes {
		a.dropTerm(p.ID)
	}
	a.st.Sessions = slices.DeleteFunc(a.st.Sessions, func(x proto.Session) bool { return x.ID == id })
	a.callOn(h, "close", p, nil)
}

func (a *App) closeAllSessions(g group) {
	ids := make([]string, len(g.sessions))
	for i, s := range g.sessions {
		ids[i] = s.ID
	}
	for _, id := range ids {
		a.closeSession(id, false)
	}
}

func (a *App) restartSession(id string) {
	a.call(id, "restart", proto.IDParams{ID: id}, nil)
}

func (a *App) startRename(id string) {
	s := a.session(id)
	if s == nil {
		return
	}
	a.renaming, a.renamingProject, a.renameBuf, a.renameFrames = id, "", "", 0
}

func (a *App) commitRename() {
	id, name := a.renaming, strings.TrimSpace(a.renameBuf)
	a.renaming = ""
	s := a.session(id)
	if s == nil || name == "" || name == s.DisplayName(a.set.SessionName) {
		a.focusTerminal()
		return
	}
	s.Name = name
	a.call(id, "rename", proto.RenameParams{ID: id, Name: name}, nil)
	a.focusTerminal()
	a.updateTitle()
}

func (a *App) startProjectRename(id string) {
	for _, p := range a.st.Projects {
		if p.ID == id {
			a.renaming, a.renamingProject, a.renameBuf, a.renameFrames = "", id, p.Name, 0
		}
	}
}

func (a *App) commitProjectRename() {
	id, name := a.renamingProject, strings.TrimSpace(a.renameBuf)
	a.renamingProject = ""
	for i := range a.st.Projects {
		if p := &a.st.Projects[i]; p.ID == id && name != "" && name != p.Name {
			p.Name = name
			a.call(id, "project.rename", proto.ProjectParams{ID: id, Name: name}, nil)
		}
	}
	a.focusTerminal()
}

func (a *App) moveSession(id, project string) {
	if s := a.session(id); s != nil {
		s.Project = project
	}
	a.call(id, "move", proto.MoveParams{ID: id, Project: project, Index: -1}, func(err error) {
		if err != nil {
			a.toast(locales.SpaceFailed(err.Error()))
		}
	})
}

func (a *App) selectOffset(d int) {
	ids := a.visibleOrder()
	if len(ids) == 0 {
		return
	}
	i := slices.Index(ids, a.selected)
	if i < 0 {
		i = 0
	} else {
		i = (i + d + len(ids)) % len(ids)
	}
	a.selectSession(ids[i])
}

func (a *App) jumpTo(want func(*proto.Session) bool) bool {
	var ids []string
	for _, g := range a.groups() {
		for _, s := range g.sessions {
			ids = append(ids, s.ID)
		}
	}
	i := slices.Index(ids, a.selected)
	for k := 1; k <= len(ids); k++ {
		id := ids[(i+k+len(ids))%len(ids)]
		if s := a.session(id); s != nil && id != a.selected && want(s) {
			delete(a.prefs.Collapsed, s.Project)
			a.selectSession(id)
			return true
		}
	}
	return false
}

func (a *App) toggleSidebar() {
	if a.leftCrowded && !a.prefs.SidebarHidden {
		a.leftForced = !a.leftForced
		return
	}
	a.prefs.SidebarHidden = !a.prefs.SidebarHidden
	a.leftForced = a.leftCrowded && !a.prefs.SidebarHidden
	a.savePrefs()
}

func (a *App) toggleProject(id string) {
	a.prefs.Collapsed[id] = !a.prefs.Collapsed[id]
	if !a.prefs.Collapsed[id] {
		delete(a.prefs.Collapsed, id)
	}
	a.savePrefs()
}

func (a *App) quitAndEnd() {
	n := len(a.sessionsOf(a.local()))
	a.confirm = &confirmation{
		open:    true,
		title:   locales.ConfirmQuitAllTitle(),
		detail:  quitAllDetail(n, len(a.hosts) > 1),
		action:  locales.ConfirmQuitAllAction(),
		destroy: true,
		run: func() {
			cl := a.local().cl
			go func() {
				if cl != nil {
					if err := cl.Call("shutdown", nil, nil); err != nil {
						log.Printf("guios: stop the daemon: %v", err)
					}
				}
				mygo.App.Quit()
			}()
		},
	}
}

func (a *App) daemonStale() bool { return a.local().stale() }

func (a *App) offerRestart() {
	h := a.local()
	n := a.busyCount(h)
	if n == 0 {
		a.restartDaemon()
		return
	}
	was := locales.RestartEarlierVersion()
	if h.daemonApp != "" {
		was = h.daemonApp
	}
	a.confirm = &confirmation{
		open:    true,
		title:   locales.ConfirmRestartServiceTitle(),
		detail:  locales.RestartStaleDetail(was, mygo.App.Version(), locales.RestartRunning(n)),
		action:  locales.CommonRestartService(),
		destroy: true,
		run:     a.restartDaemon,
	}
}

func (a *App) busyCount(h *host) int {
	n := 0
	for _, s := range a.sessionsOf(h) {
		if busy(&s) {
			n++
		}
	}
	return n
}

func (a *App) restartDaemon() {
	h := a.local()
	h.conn = connConnecting
	go func() {
		err := cli.RestartDaemon()
		a.update(func() {
			if err != nil {
				h.conn, h.err = connFailed, err.Error()
				return
			}
			a.connect()
		})
	}()
}

func quitAllDetail(n int, hosts bool) string {
	d := locales.ConfirmQuitAllDetail(n)
	if hosts {
		d += " " + locales.ConfirmQuitAllHosts()
	}
	return d
}

const narrowWindow = 900

func (a *App) sidebarShown() bool {
	return !a.prefs.SidebarHidden && (!a.leftCrowded || a.leftForced)
}
