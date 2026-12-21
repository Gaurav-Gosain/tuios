package app

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"image/color"
	"maps"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/internal/tmldraw"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/loom"
	"tuios.dev/tml"
)

type tmlClient struct {
	mu      sync.Mutex
	pending []*session.TMLSurfacePayload
	cmds    []tea.Cmd
	wake    chan struct{}

	views       map[string]*tmlView
	clockArmed  bool
	setGen, gen uint64
	shownDirty  bool
	frameDue    time.Time
	frameFired  bool
	local       inboxVerbCall
	far         tmlFar
	settleWin   string
	settleUntil time.Time
	hoverWin    string
	typedAt     time.Time
	enterWin    string
	enterAt     time.Time
}

// TMLClockMsg is the minute tick of the surfaces that call ago().
type TMLClockMsg struct{}

func (m *OS) tmlClockCmd() tea.Cmd {
	if m.tml.clockArmed {
		return nil
	}
	for _, v := range m.tml.views {
		if v.surface != nil && v.surface.NeedsClock() {
			m.tml.clockArmed = true
			return m.tickUntilStop(time.Minute, func(time.Time) tea.Msg { return TMLClockMsg{} })
		}
	}
	return nil
}

func (m *OS) handleTMLClock() tea.Cmd {
	m.tml.clockArmed = false
	for id, v := range m.tml.views {
		if v.surface != nil && v.surface.NeedsClock() {
			v.surface.Tick()
			m.markTMLDirty(id)
		}
	}
	return m.tmlClockCmd()
}

func (m *OS) tmlMotion(v *tmlView) {
	v.surface.SetMotion(m.Settings.MotionAllows(config.MotionBasic))
}

func (m *OS) tmlArmFrame(v *tmlView) {
	wait, ok := v.surface.NextFrame()
	if !ok {
		return
	}
	due := time.Now().Add(wait)
	if d := m.tml.frameDue; !d.IsZero() && !d.After(due) {
		return
	}
	m.tml.frameDue = due
	time.AfterFunc(wait, func() {
		m.tml.mu.Lock()
		m.tml.frameFired = true
		m.tml.mu.Unlock()
		m.signalTML()
	})
}

type tmlView struct {
	id         string
	title      string
	owner      string
	caller     string
	at         time.Time
	version    uint64
	docVersion uint64
	doc        *tml.Node
	surface    *loom.Surface
	palKey     string
	inflight   int
	deferred   *session.TMLSurfacePayload
	acked      uint64
	sent       chan struct{}
	content    string
	w, h       int
	refreshing bool
	confirm    *tmlPaneAction
	confirmed  map[string]bool
	sentView   []byte
	viewAt     time.Time
	viewDue    bool
	byPerson   bool
	armed      bool
	eatRelease bool
}

func tmlParam(a tmlPaneAction, name string) string {
	t, _ := a.Params[name].(string)
	return t
}

func tmlSessionOf(a tmlPaneAction, current string) string {
	return cmp.Or(tmlParam(a, "session"), current)
}

type tmlPaneRef struct {
	ID, Name, Kind string
}

func (m *OS) tmlPanes() []tmlPaneRef {
	panes := make([]tmlPaneRef, 0, len(m.Windows))
	for _, w := range m.Windows {
		if w != nil {
			panes = append(panes, tmlPaneRef{ID: w.ID, Name: w.CustomName, Kind: w.Kind})
		}
	}
	return panes
}

func (m *OS) tmlResolve(a tmlPaneAction) (tmlPaneAction, string) {
	return tmlResolveIn(a, m.SessionName, m.tmlPanes())
}

func tmlResolveIn(a tmlPaneAction, current string, panes []tmlPaneRef) (tmlPaneAction, string) {
	params := map[string]any{}
	maps.Copy(params, a.Params)
	params["session"] = tmlSessionOf(a, current)
	a = tmlPaneAction{Verb: a.Verb, Params: params}
	if a.Verb != "send-text" {
		return a, ""
	}
	if tmlSessionOf(a, current) != current {
		return a, "pane in another session"
	}
	win := tmlParam(a, "window")
	if win == "" {
		return a, "no pane named"
	}
	if _, err := strconv.Atoi(win); err == nil {
		return a, "name the pane, not a number"
	}
	found := ""
	for _, p := range panes {
		if p.Kind == session.WindowKindTML {
			continue
		}
		if p.ID == win || p.Name == win || (len(win) >= 8 && strings.HasPrefix(p.ID, win)) {
			if found != "" && found != p.ID {
				return a, "two panes match " + tmlQuote(win)
			}
			found = p.ID
		}
	}
	if found == "" {
		return a, "no pane " + tmlQuote(win)
	}
	params["window"] = found
	return a, ""
}

func (m *OS) tmlConfirmKey(a tmlPaneAction) string {
	return tmlConfirmKeyIn(a, m.SessionName)
}

func tmlConfirmKeyIn(a tmlPaneAction, current string) string {
	if a.Verb == "new-window" {
		raw, _ := jsonx.Marshal(map[string]any{"command": a.Params["command"], "cwd": a.Params["cwd"], "name": a.Params["name"], "session": tmlSessionOf(a, current)})
		return a.Verb + "\x00" + string(raw)
	}
	return a.Verb + "\x00" + tmlSessionOf(a, current) + "\x00" + tmlParam(a, "window")
}

func tmlAsks(a tmlPaneAction) bool {
	return a.Verb == "send-text" || a.Verb == "new-window"
}

func tmlCommandText(a tmlPaneAction) string {
	var words []string
	switch c := a.Params["command"].(type) {
	case []any:
		for _, w := range c {
			s, _ := w.(string)
			words = append(words, tmlQuote(s))
		}
	case string:
		words = []string{strconv.Quote(c)}
	}
	return strings.Join(words, " ")
}

func tmlQuote(s string) string {
	if s != "" && !strings.ContainsAny(s, " '\"\\$`;&|<>()*?#~=[]{}") && strconv.Quote(s) == "\""+s+"\"" {
		return s
	}
	return strconv.Quote(s)
}

func tmlWrap(text string, w int) []string {
	w = max(w, 8)
	var lines []string
	for text != "" {
		line := ansi.Truncate(text, w, "")
		if line == "" {
			break
		}
		lines = append(lines, line)
		text = text[len(line):]
	}
	return lines
}

func (m *OS) tmlQuestion(a tmlPaneAction, w int) []string {
	return tmlQuestionIn(a, m.SessionName, func(id string) string { return tmlWindowLabel(m, id) }, w)
}

func tmlQuestionIn(a tmlPaneAction, current string, label func(string) string, w int) []string {
	sess := tmlQuote(tmlSessionOf(a, current))
	if a.Verb == "new-window" {
		lines := tmlWrap("Let this surface run this in a new window in "+sess+"?", w)
		if cmdText := tmlCommandText(a); cmdText != "" {
			lines = append(lines, tmlWrap("  "+cmdText, w)...)
		} else {
			lines = append(lines, "  a shell")
		}
		if cwd, ok := a.Params["cwd"].(string); ok {
			lines = append(lines, tmlWrap("  in the folder "+tmlQuote(cwd), w)...)
		}
		if name, ok := a.Params["name"].(string); ok {
			lines = append(lines, tmlWrap("  with the window name "+tmlQuote(name), w)...)
		}
		return append(lines, "y yes  n no")
	}
	where := sess + "/" + label(tmlParam(a, "window"))
	text := "Let this surface type into pane " + where + "?"
	if ansi.StringWidth(text)+13 <= w {
		return []string{text + " y yes  n no"}
	}
	return append(tmlWrap("Type into "+where+"?", w), "y yes  n no")
}

func tmlWrapWords(text string, w int) []string {
	var lines []string
	line := ""
	for word := range strings.FieldsSeq(text) {
		if line != "" && ansi.StringWidth(line)+1+ansi.StringWidth(word) > w {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	return append(lines, line)
}

func tmlQuestionFits(n, h int) bool {
	return n <= min(12, h-1)
}

const tmlTooSmall = "Make this pane bigger to see the whole question."

func tmlWindowLabel(m *OS, id string) string {
	return tmlPaneLabel(m.tmlPanes(), id)
}

func tmlPaneLabel(panes []tmlPaneRef, id string) string {
	for _, p := range panes {
		if p.ID == id {
			short := id
			if len(short) > 8 {
				short = short[:8]
			}
			if p.Name != "" {
				return p.Name + " (" + short + ")"
			}
			return short
		}
	}
	return id
}

// TMLWakeMsg says a push, an answer or a side effect for a surface is waiting.
type TMLWakeMsg struct{}

func (m *OS) initTML() {
	if m.tml.wake == nil {
		m.tml.wake = make(chan struct{}, 1)
	}
}

func (m *OS) listenForTML() tea.Cmd {
	m.initTML()
	return listenOnce(m.stopSignal(), m.tml.wake, func(struct{}) tea.Msg { return TMLWakeMsg{} })
}

func (m *OS) signalTML() {
	select {
	case m.tml.wake <- struct{}{}:
	default:
	}
}

func (m *OS) queueTMLSurface(p *session.TMLSurfacePayload) {
	m.tml.mu.Lock()
	m.tml.pending = append(m.tml.pending, p)
	m.tml.mu.Unlock()
	m.signalTML()
}

func (m *OS) queueTMLCmd(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	m.tml.mu.Lock()
	m.tml.cmds = append(m.tml.cmds, cmd)
	m.tml.mu.Unlock()
	m.signalTML()
}

func (m *OS) handleTMLWake() tea.Cmd {
	m.tml.mu.Lock()
	pending := m.tml.pending
	m.tml.pending = nil
	cmds := m.tml.cmds
	m.tml.cmds = nil
	fired := m.tml.frameFired
	m.tml.frameFired = false
	m.tml.mu.Unlock()
	changed := false
	setGen := m.tml.setGen
	m.tml.shownDirty = false
	if fired {
		m.tml.frameDue = time.Time{}
		for id, v := range m.tml.views {
			if v.surface == nil {
				continue
			}
			if _, ok := v.surface.NextFrame(); ok {
				m.markTMLDirty(id)
				changed = true
			}
		}
	}
	for _, p := range pending {
		if m.applyTMLSurface(p) {
			changed = true
		}
	}
	for _, v := range m.tml.views {
		m.tml.mu.Lock()
		ready := v.inflight == 0 && v.deferred != nil
		var d *session.TMLSurfacePayload
		if ready {
			d, v.deferred = v.deferred, nil
		}
		m.tml.mu.Unlock()
		if d != nil && m.applyTMLSurface(d) {
			changed = true
		}
	}
	if !changed || !m.tml.shownDirty && setGen == m.tml.setGen {
		m.renderSkipped = len(cmds) == 0
	}
	cmds = append(cmds, m.listenForTML(), m.tmlClockCmd())
	return tea.Batch(cmds...)
}

func (m *OS) applyTMLSurface(p *session.TMLSurfacePayload) bool {
	if m.tml.views == nil {
		m.tml.views = map[string]*tmlView{}
	}
	v := m.tml.views[p.Surface]
	if p.Closed {
		if v == nil {
			return false
		}
		delete(m.tml.views, p.Surface)
		m.tml.setGen++
		m.markTMLDirty(p.Surface)
		return true
	}
	if v != nil && p.Version <= v.version {
		if len(p.State) > 0 {
			v.refreshing = false
		}
		return false
	}
	if v != nil && p.DocVersion == v.docVersion {
		m.tml.mu.Lock()
		busy := v.inflight > 0
		if busy {
			v.deferred = p
		}
		stale := !busy && p.Version < v.acked
		m.tml.mu.Unlock()
		if busy {
			return false
		}
		if stale {
			if len(p.State) > 0 {
				v.refreshing = false
			}
			return false
		}
	}
	if len(p.Ops) > 0 && len(p.State) == 0 {
		if v != nil && tmlPatch(v, p) {
			m.markTMLDirty(p.Surface)
			return true
		}
		if v == nil || !v.refreshing {
			if v != nil {
				v.refreshing = true
			}
			m.queueTMLCmd(m.tmlRefresh(p.Surface))
		}
		return false
	}
	if v == nil || p.DocVersion != v.docVersion || v.doc == nil {
		if len(p.Doc) == 0 {
			return false
		}
		lim := tml.PersonLimits()
		doc, err := tml.Parse(p.Doc, &tml.ParseOptions{Limits: &lim})
		if err != nil {
			clientLog("TML surface %s: the pushed document does not parse: %v", p.Surface, err)
			return false
		}
		if v == nil {
			v = &tmlView{id: p.Surface, at: time.Now()}
			m.tml.views[p.Surface] = v
			m.tml.setGen++
			defer m.cockpitArtifactArrived(v)
		}
		v.doc = doc
	}
	if err := tmlMount(v, p.State, m.tmlPalette, m.tmlPaletteKey()); err != nil {
		clientLog("TML surface %s: %v", p.Surface, err)
		return false
	}
	v.title, v.owner = p.Title, p.Owner
	if p.ByPerson || m.tml.local != nil || m.tmlRanByPerson(p.Caller) {
		v.byPerson = true
	}
	if p.Caller != "" {
		v.caller = p.Caller
	}
	v.refreshing = false
	v.version, v.docVersion = p.Version, p.DocVersion
	v.content = ""
	m.markTMLDirty(p.Surface)
	return true
}

func tmlPatch(v *tmlView, p *session.TMLSurfacePayload) bool {
	if v.surface == nil || p.DocVersion != v.docVersion || p.Version != v.version+1 {
		return false
	}
	lim := tml.PersonLimits()
	ops, err := tml.DecodePatch(p.Ops, &lim)
	if err != nil || v.surface.Patch(ops) != nil {
		return false
	}
	v.version = p.Version
	return true
}

func tmlMount(v *tmlView, state json.RawMessage, palette func() *loom.Palette, palKey string) error {
	doc := v.doc.Clone()
	if len(state) > 0 {
		doc.SetAttr("state", tml.Value{Kind: tml.KindObject, Raw: state})
	}
	if v.surface != nil {
		return v.surface.Replace(doc, false)
	}
	s, err := loom.New(doc, &loom.Options{Palette: palette(), Ground: loom.GroundNone, Limits: new(tml.PersonLimits())})
	if err != nil {
		return err
	}
	v.surface, v.palKey = s, palKey
	return nil
}

// DrawsTML reports whether this client draws w as a TML surface: a window of
// kind tml, in Learn mode, where the tab holds the surfaces, or on a client
// of a daemon that takes what the person does on it. Through a host that is
// a far daemon with surfaces over a link. A window of an older one says so
// instead; see renderTMLHostTooOld.
func (m *OS) DrawsTML(w *terminal.Window) bool {
	return w != nil && w.Kind == session.WindowKindTML && (m.tml.local != nil || m.DaemonClient != nil && m.DaemonClient.DrawsTML())
}

func (m *OS) tmlHoverAt(x, y int) bool {
	if m.tml.hoverWin != "" {
		return true
	}
	i := m.WindowAt(x, y)
	return i >= 0 && m.DrawsTML(m.Windows[i])
}

func (m *OS) tmlCaller() inboxVerbCall {
	if m.tml.local != nil {
		return m.tml.local
	}
	if m.Inbox.call == nil && m.AttachedHost != "" && m.DaemonClient != nil {
		return m.tml.far.caller(m.DaemonClient, m.verbDialer())
	}
	return m.inboxCaller()
}

func (m *OS) pruneTMLViews(state *session.SessionState) {
	if len(m.tml.views) == 0 || state == nil {
		return
	}
	shown := map[string]bool{}
	for _, w := range state.Windows {
		if w.Kind == session.WindowKindTML {
			shown[session.TMLSurfaceID(w.URI)] = true
		}
	}
	for id := range m.tml.views {
		if !shown[id] {
			delete(m.tml.views, id)
			m.tml.setGen++
		}
	}
}

func (m *OS) tmlRefresh(id string) tea.Cmd {
	call := m.tmlCaller()
	return func() tea.Msg {
		raw, err := call("tml-get", map[string]any{"surface": id}, tmlInputTimeout)
		if err != nil {
			raw, err = call("tml-get", map[string]any{"surface": id}, tmlInputTimeout)
		}
		if err != nil {
			clientLog("TML surface %s: tml-get: %v", id, err)
			m.queueTMLCmd(func() tea.Msg { return tmlRefreshFailedMsg{id: id} })
			return nil
		}
		if p := tmlGetPayload(id, raw); p != nil {
			m.queueTMLSurface(p)
		}
		return nil
	}
}

func tmlGetPayload(id string, raw json.RawMessage) *session.TMLSurfacePayload {
	var res struct {
		WindowID   string          `json:"window_id"`
		Title      string          `json:"title"`
		Owner      string          `json:"owner"`
		Version    uint64          `json:"version"`
		DocVersion uint64          `json:"doc_version"`
		Doc        json.RawMessage `json:"doc"`
		State      json.RawMessage `json:"state"`
	}
	if jsonx.Unmarshal(raw, &res) != nil {
		return nil
	}
	return &session.TMLSurfacePayload{Surface: id, WindowID: res.WindowID, Title: res.Title, Owner: res.Owner,
		Version: res.Version, DocVersion: res.DocVersion, Doc: res.Doc, State: res.State}
}

type tmlRefreshFailedMsg struct{ id string }

func (m *OS) tmlViewOf(w *terminal.Window) *tmlView {
	if w == nil || w.Kind != session.WindowKindTML {
		return nil
	}
	return m.tml.views[session.TMLSurfaceID(w.URI)]
}

func (m *OS) markTMLDirty(id string) {
	m.tml.gen++
	if m.ShowInbox {
		m.tml.shownDirty = true
	}
	for _, w := range m.Windows {
		if w != nil && w.Kind == session.WindowKindTML && session.TMLSurfaceID(w.URI) == id {
			w.MarkContentDirty()
			if !w.Minimized && w.Workspace == m.CurrentWorkspace {
				m.cachedViewContent = ""
				m.tml.shownDirty = true
			}
		}
	}
}

func (m *OS) renderTML(window *terminal.Window, dim int) string {
	cw, ch := max(window.ContentWidth(), 1), max(window.ContentHeight(), 1)
	v := m.tmlViewOf(window)
	if v == nil || v.surface == nil {
		out := tmlWaitingFrame(cw, ch)
		cacheRender(window, out, 0, 0, dim)
		return out
	}
	if key := m.tmlPaletteKey(); key != v.palKey {
		v.surface.SetPalette(m.tmlPalette())
		v.palKey = key
	}
	placement := "pane"
	var ground color.Color
	loomGround := loom.GroundNone
	if m.isTMLPopup(window) {
		placement = "popup"
		if pal := theme.UI(); overlay.Raised(pal) {
			ground, loomGround = overlay.DialogGround(pal), "surface"
		}
	}
	v.surface.SetPlacement(placement)
	v.surface.SetGround(loomGround)
	dx, dy, iw, ih := m.tmlInset(window)
	fullW, fullH := cw, ch
	cw, ch = max(iw, 1), max(ih, 1)
	sh := ch
	confirmText := ""
	if v.confirm != nil {
		if tmlQuestionFits(len(m.tmlQuestion(*v.confirm, cw)), ch) {
			confirmText = tmlConfirmText(m.tmlQuestion(*v.confirm, cw), ground)
		} else {
			ask := lipgloss.NewStyle().Foreground(theme.UI().Warning).Bold(true)
			if ground != nil {
				ask = ask.Background(ground)
			}
			var lines []string
			for _, l := range tmlWrapWords(tmlTooSmall, cw) {
				lines = append(lines, ask.Render(l))
			}
			confirmText = strings.Join(lines[:min(len(lines), max(ch-1, 1))], "\n")
		}
		sh = max(ch-strings.Count(confirmText, "\n")-1, 1)
	}
	m.tmlMotion(v)
	buf := m.renderSurface(v.surface, cw, sh)
	m.tmlArmFrame(v)
	if damage := v.surface.Damage(); len(damage) > 0 || v.content == "" || v.w != cw || v.h != sh {
		v.content, v.w, v.h = buf.Render(), cw, sh
	}
	out := v.content
	if confirmText != "" && sh < ch {
		out += "\n" + confirmText
	}
	out = tmldraw.PadOn(out, dx, dy, fullW, fullH, ground)
	cacheRender(window, out, 0, 0, dim)
	return out
}

func (m *OS) tmlConfirmLine(v *tmlView, w int) string {
	return tmlConfirmText(m.tmlQuestion(*v.confirm, w), nil)
}

func tmlConfirmText(lines []string, ground color.Color) string {
	pal := theme.UI()
	base := lipgloss.NewStyle()
	if ground != nil {
		base = base.Background(ground)
	}
	ask := base.Foreground(pal.Warning).Bold(true)
	plain := base.Foreground(pal.Fg)
	key := base.Foreground(pal.AccentBright).Bold(true)
	dim := base.Foreground(pal.FgDim)
	keys := key.Render("y") + dim.Render(" yes  ") + key.Render("n") + dim.Render(" no")
	var out []string
	for i, l := range lines {
		switch {
		case i == len(lines)-1 && l == "y yes  n no":
			out = append(out, keys)
		case i == len(lines)-1 && strings.HasSuffix(l, " y yes  n no"):
			out = append(out, ask.Render(strings.TrimSuffix(l, "y yes  n no"))+keys)
		case strings.HasPrefix(l, "Let this surface") || strings.HasPrefix(l, "Type into") || i == 0 && !strings.HasPrefix(l, "  "):
			out = append(out, ask.Render(l))
		default:
			out = append(out, plain.Render(l))
		}
	}
	return strings.Join(out, "\n")
}

func tmlWaitingFrame(w, h int) string {
	line := "Waiting for the surface."
	if len(line) > w {
		line = line[:w]
	}
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Foreground(theme.UI().FgDim).Render(line))
	for range h - 1 {
		b.WriteByte('\n')
	}
	return b.String()
}

func (m *OS) tmlPaletteKey() string {
	pal := theme.UI()
	var b strings.Builder
	b.WriteString(strconv.Itoa(int(chromekit.CurrentDepth())))
	b.WriteString(strconv.FormatBool(m.Settings.UseASCIIOnly))
	for _, c := range []color.Color{pal.Fg, pal.Accent, pal.Surface, pal.Panel, pal.Canvas, pal.Success, pal.Warn} {
		b.WriteByte('|')
		b.WriteString(colorKey(c))
	}
	return b.String()
}

func colorKey(c color.Color) string {
	if c == nil {
		return "-"
	}
	if _, none := c.(lipgloss.NoColor); none {
		return "0"
	}
	r, g, b, a := c.RGBA()
	return strconv.FormatUint(uint64(r)<<48|uint64(g)<<32|uint64(b)<<16|uint64(a), 36)
}

func (m *OS) tmlPalette() *loom.Palette {
	return tmldraw.Palette(theme.UI(), m.Settings.UseASCIIOnly)
}

// TMLKey gives a key to the surface of a TML window. A popup closes on an
// esc the surface does not use, with no value.
func (m *OS) TMLKey(w *terminal.Window, key string) tea.Cmd {
	v := m.tmlViewOf(w)
	if v == nil || v.surface == nil || m.tmlSettling(w) {
		return nil
	}
	if v.confirm != nil {
		a := *v.confirm
		if (key == "y" || key == "n") && !tmlQuestionFits(len(m.tmlQuestion(a, w.ContentWidth())), w.ContentHeight()) {
			return nil
		}
		switch key {
		case "y":
			v.confirm = nil
			if v.confirmed == nil {
				v.confirmed = map[string]bool{}
			}
			v.confirmed[m.tmlConfirmKey(a)] = true
			w.MarkContentDirty()
			m.cachedViewContent = ""
			return m.tmlInput(v, tmlInputReq{actions: []tmlPaneAction{a}})
		case "n", "esc":
			v.confirm = nil
			w.MarkContentDirty()
			m.cachedViewContent = ""
		}
		return nil
	}
	res, err := v.surface.Key(key)
	if err != nil {
		clientLog("TML surface %s: key %s: %v", v.id, key, err)
	}
	if key == "esc" && w.IsPopup && len(res.Changed) == 0 && !res.View && len(res.Effects) == 0 {
		return m.tmlInput(v, tmlInputReq{closing: true})
	}
	return m.tmlResult(w, v, res)
}

// TMLPaste puts pasted text into the focused text field of a TML window's
// surface. It reports whether a field took it. The state change goes to
// the daemon through the wake, as a click's does.
func (m *OS) TMLPaste(w *terminal.Window, text string) bool {
	v := m.tmlViewOf(w)
	if v == nil || v.surface == nil || v.confirm != nil {
		return false
	}
	res, err := v.surface.Paste(text)
	if err != nil {
		clientLog("TML surface %s: paste: %v", v.id, err)
	}
	if len(res.Changed) == 0 && !res.View {
		return false
	}
	m.queueTMLCmd(m.tmlResult(w, v, res))
	return true
}

// TMLMouse gives a mouse event, in the window's content cells, to the
// surface of a TML window. Its side effects run through the wake, since a
// mouse path returns no command.
func (m *OS) TMLMouse(w *terminal.Window, ev uv.MouseEvent) {
	v := m.tmlViewOf(w)
	if v == nil || v.surface == nil {
		return
	}
	dx, dy, _, _ := m.tmlInset(w)
	action := loom.Press
	switch ev.(type) {
	case uv.MouseReleaseEvent:
		action = loom.Release
	case uv.MouseMotionEvent:
		action = loom.Motion
	}
	lm := tmlLoomMouse(ev.Mouse(), action, dx, dy)
	if action == loom.Press && lm.Button == loom.MouseLeft && m.tml.settleWin == w.ID {
		m.tml.settleWin = ""
	}
	if lm.Button == loom.MouseLeft && !v.byPerson {
		switch {
		case action == loom.Press && !v.armed:
			v.armed, v.eatRelease = true, true
			return
		case action == loom.Release && v.eatRelease:
			v.eatRelease = false
			return
		}
	}
	if v.confirm != nil {
		return
	}
	res, err := v.surface.Mouse(lm)
	if err != nil {
		clientLog("TML surface %s: mouse: %v", v.id, err)
	}
	m.queueTMLCmd(m.tmlResult(w, v, res))
}

func tmlLoomMouse(mouse uv.Mouse, action loom.MouseAction, dx, dy int) loom.Mouse {
	lm := loom.Mouse{X: mouse.X - dx, Y: mouse.Y - dy, Action: action}
	switch mouse.Button {
	case uv.MouseLeft:
		lm.Button = loom.MouseLeft
	case uv.MouseMiddle:
		lm.Button = loom.MouseMiddle
	case uv.MouseRight:
		lm.Button = loom.MouseRight
	case uv.MouseWheelUp:
		lm.Button = loom.WheelUp
	case uv.MouseWheelDown:
		lm.Button = loom.WheelDown
	}
	return lm
}

func (m *OS) tmlResult(w *terminal.Window, v *tmlView, res loom.Result) tea.Cmd {
	if len(res.Changed) > 0 || res.View || len(res.Effects) > 0 || res.Redraw {
		m.tmlRepaint(w, v)
	}
	roomW, roomH := m.tmlRoom(w, v)
	r, cmds, asked := tmlEffects(osTMLHost{m}, v, res, roomW, roomH)
	if asked {
		m.tmlRepaint(w, v)
	}
	view, flush := tmlViewChange(v, res.View)
	if flush != nil {
		cmds = append(cmds, flush)
	}
	r.view = view
	if r.sends() {
		cmds = append(cmds, m.tmlInput(v, r))
	}
	return tea.Batch(cmds...)
}

type tmlHost interface {
	resolve(a tmlPaneAction) (tmlPaneAction, string)
	question(a tmlPaneAction, w int) []string
	confirmKey(a tmlPaneAction) string
	warn(text string)
	copy(text string) tea.Cmd
}

type osTMLHost struct{ m *OS }

func (h osTMLHost) resolve(a tmlPaneAction) (tmlPaneAction, string) { return h.m.tmlResolve(a) }
func (h osTMLHost) question(a tmlPaneAction, w int) []string        { return h.m.tmlQuestion(a, w) }
func (h osTMLHost) confirmKey(a tmlPaneAction) string               { return h.m.tmlConfirmKey(a) }
func (h osTMLHost) copy(text string) tea.Cmd                        { return h.m.CopyToClipboard(text) }
func (h osTMLHost) warn(text string) {
	h.m.ShowNotification(text, "warning", h.m.Settings.NotificationDuration)
}

func tmlEffects(h tmlHost, v *tmlView, res loom.Result, roomW, roomH int) (r tmlInputReq, cmds []tea.Cmd, asked bool) {
	r.ops = tmlStateOps(v.surface.State(), res.Changed)
	for _, e := range res.Effects {
		switch e.Action {
		case "pane":
			a := tmlPaneAction{Verb: e.Name}
			a.Params, _ = e.Value.(map[string]any)
			a, why := h.resolve(a)
			if why != "" {
				h.warn("Not run: " + why + ".")
				continue
			}
			if tmlAsks(a) && !tmlQuestionFits(len(h.question(a, roomW)), roomH) {
				h.warn("The surface's command is too long to show here, so tuios does not run it.")
				continue
			}
			if tmlAsks(a) && !v.confirmed[h.confirmKey(a)] {
				v.confirm = &a
				asked = true
				continue
			}
			r.actions = append(r.actions, a)
		case "emit":
			r.events = append(r.events, tmlEmit{Name: e.Name, Value: e.Value})
		case "close":
			if !r.closing {
				r.closing, r.value, r.hasValue = true, e.Value, true
			}
		case "copy":
			cmds = append(cmds, h.copy(tml.Stringify(e.Value)))
		default:
			clientLog("TML surface %s: %s is not carried out yet", v.id, e.Action)
		}
	}
	if len(r.actions) > tmlActionsPerPress {
		h.warn(fmt.Sprintf("One press can run at most %d pane actions. Nothing ran.", tmlActionsPerPress))
		r.actions = nil
	}
	return r, cmds, asked
}

const tmlViewGap = 250 * time.Millisecond

// TMLViewFlushMsg sends a view change that waited for tmlViewGap.
type TMLViewFlushMsg struct{ id string }

func tmlViewChange(v *tmlView, changed bool) (json.RawMessage, tea.Cmd) {
	if (!changed && !v.viewDue) || v.surface == nil {
		return nil, nil
	}
	view := v.surface.View()
	view.Text, view.Caret = nil, nil
	raw, err := jsonx.Marshal(view)
	if err != nil || bytes.Equal(raw, v.sentView) {
		v.viewDue = false
		return nil, nil
	}
	if wait := tmlViewGap - time.Since(v.viewAt); wait > 0 {
		if v.viewDue {
			return nil, nil
		}
		v.viewDue = true
		id := v.id
		return nil, tea.Tick(wait, func(time.Time) tea.Msg { return TMLViewFlushMsg{id: id} })
	}
	v.sentView, v.viewAt, v.viewDue = raw, time.Now(), false
	return raw, nil
}

func (m *OS) handleTMLViewFlush(id string) tea.Cmd {
	v := m.tml.views[id]
	if v == nil || !v.viewDue {
		return nil
	}
	v.viewAt = time.Time{}
	raw, _ := tmlViewChange(v, true)
	if raw == nil {
		return nil
	}
	return m.tmlInput(v, tmlInputReq{view: raw})
}

func (m *OS) tmlRepaint(w *terminal.Window, v *tmlView) {
	if w != nil {
		w.MarkContentDirty()
	}
	m.cachedViewContent = ""
	m.tml.gen++
	if v != nil {
		v.content = ""
	}
}

func (m *OS) tmlRoom(w *terminal.Window, v *tmlView) (int, int) {
	if w != nil {
		return w.ContentWidth(), w.ContentHeight()
	}
	return m.Inbox.ck.art.box.w, m.Inbox.ck.art.box.h
}

func tmlStateOps(state map[string]any, changed []string) []tml.Op {
	var ops []tml.Op
	var done []string
	for _, p := range changed {
		covered := false
		for _, d := range done {
			if p == d || strings.HasPrefix(p, d+"/") {
				covered = true
				break
			}
		}
		if covered || p == "" {
			continue
		}
		done = append(done, p)
		parent, val, ok := tmlLookup(state, p)
		if !ok {
			ops = append(ops, tml.Op{Op: "remove", Path: p})
			continue
		}
		raw, err := jsonx.Marshal(val)
		if err != nil {
			continue
		}
		op := "add"
		if _, inArray := parent.([]any); inArray {
			op = "replace"
		}
		ops = append(ops, tml.Op{Op: op, Path: p, Value: raw})
	}
	return ops
}

func tmlLookup(state map[string]any, pointer string) (any, any, bool) {
	toks := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	var parent any
	cur := any(state)
	for _, t := range toks {
		t = strings.ReplaceAll(strings.ReplaceAll(t, "~1", "/"), "~0", "~")
		parent = cur
		switch c := cur.(type) {
		case map[string]any:
			next, ok := c[t]
			if !ok {
				return parent, nil, false
			}
			cur = next
		case []any:
			i, err := strconv.Atoi(t)
			if err != nil || i < 0 || i >= len(c) {
				return parent, nil, false
			}
			cur = c[i]
		default:
			return parent, nil, false
		}
	}
	return parent, cur, true
}

// TMLInputFailedMsg says the daemon refused what the person did on a
// surface.
type TMLInputFailedMsg struct{ Text string }

const tmlInputTimeout = 5 * time.Second

type tmlEmit struct {
	Name  string `json:"name"`
	Value any    `json:"value,omitempty"`
}

const tmlActionsPerPress = 4

type tmlInputReq struct {
	ops      []tml.Op
	events   []tmlEmit
	actions  []tmlPaneAction
	closing  bool
	value    any
	hasValue bool
	view     json.RawMessage
}

func (r tmlInputReq) sends() bool {
	return len(r.ops) > 0 || r.closing || len(r.events) > 0 || len(r.actions) > 0 || r.view != nil
}

func (r tmlInputReq) params(surface, nonce string) map[string]any {
	params := map[string]any{"surface": surface, "human_nonce": nonce}
	if len(r.ops) > 0 {
		params["ops"] = r.ops
	}
	if len(r.events) > 0 {
		params["events"] = r.events
	}
	if len(r.actions) > 0 {
		params["actions"] = r.actions
	}
	if r.view != nil {
		params["view"] = r.view
	}
	if r.closing {
		params["close"] = true
		if r.hasValue {
			raw, err := jsonx.Marshal(r.value)
			if err != nil {
				raw = []byte("null")
			}
			params["value"] = json.RawMessage(raw)
		}
	}
	return params
}

func tmlInputAck(raw json.RawMessage) (version uint64, failed string, ok bool) {
	var res struct {
		Version uint64 `json:"version"`
		Actions []struct {
			Verb  string `json:"verb"`
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		} `json:"actions"`
	}
	if jsonx.Unmarshal(raw, &res) != nil {
		return 0, "", false
	}
	for _, a := range res.Actions {
		if !a.OK {
			return res.Version, "The surface could not run " + a.Verb + ": " + a.Error, true
		}
	}
	return res.Version, "", true
}

type tmlPaneAction struct {
	Verb   string         `json:"verb"`
	Params map[string]any `json:"params"`
}

// TMLActionFailedMsg says the daemon refused a pane() action of a surface.
type TMLActionFailedMsg struct{ Text string }

func (m *OS) tmlInput(v *tmlView, r tmlInputReq) tea.Cmd {
	nonce, ok := m.tmlNonce()
	if !ok {
		return nil
	}
	call := m.tmlCaller()
	params := r.params(v.id, nonce)
	done := make(chan struct{})
	m.tml.mu.Lock()
	v.inflight++
	prev := v.sent
	v.sent = done
	m.tml.mu.Unlock()
	return func() tea.Msg {
		if prev != nil {
			<-prev
		}
		raw, err := call("tml-input", params, tmlInputTimeout)
		var version uint64
		var failed string
		parsed := false
		if err == nil {
			version, failed, parsed = tmlInputAck(raw)
		}
		close(done)
		m.tml.mu.Lock()
		if parsed && version > v.acked {
			v.acked = version
		}
		v.inflight--
		m.tml.mu.Unlock()
		m.signalTML()
		if err != nil {
			clientLog("TML surface %s: tml-input: %v", v.id, err)
			return TMLInputFailedMsg{Text: "The surface could not send what you did: " + err.Error()}
		}
		if failed != "" {
			return TMLActionFailedMsg{Text: failed}
		}
		return nil
	}
}
