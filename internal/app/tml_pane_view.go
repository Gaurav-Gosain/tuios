package app

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/loom"
	"tuios.dev/tml"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/internal/tmldraw"
)

// TMLPaneCall calls a verb of the daemon and returns its result.
type TMLPaneCall func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error)

// TMLPaneOptions say which surface a TMLPaneView draws and how it reaches
// the daemon.
type TMLPaneOptions struct {
	// Surface is the id of the surface, Session the name of its session.
	Surface string
	Session string
	// Popup draws the surface as a popup: esc that the surface does not
	// use closes it.
	Popup bool
	// Call reaches the daemon for tml-get, tml-input and list-windows.
	Call TMLPaneCall
	// Nonce is the human nonce that signs tml-input. While it returns "",
	// the surface takes no input.
	Nonce func() string
	// NoInput, when set, draws the surface read-only, with this line under
	// it to say why.
	NoInput string
}

// TMLPanePush is a tml-surface event of the surface a TMLPaneView draws.
type TMLPanePush struct {
	Version    uint64
	DocVersion uint64
	Ops        json.RawMessage
	Closed     bool
}

// TMLPaneReread says pushes may have been missed, so the view reads the
// whole surface again.
type TMLPaneReread struct{}

// TMLPaneLost ends the view: the surface's events can no longer be read.
type TMLPaneLost struct{ Err error }

// TMLPaneView is the model of tuios pane-view on a TML window: the surface
// alone, drawn at the full size of the terminal from tml-get and the
// tml-surface events, with what the person does sent back with tml-input.
type TMLPaneView struct {
	m      *OS
	o      TMLPaneOptions
	v      *tmlView
	w, h   int
	note   string
	panes  []tmlPaneRef
	closed bool
	err    error

	later      any
	readAgain  bool
	frameArmed bool
	clockArmed bool
}

type tmlPaneGot struct {
	p   *session.TMLSurfacePayload
	err error
}

type tmlPaneAcked struct {
	version uint64
	failed  string
	err     error
}

type tmlPaneFrame struct{}

type tmlPaneClock struct{}

// NewTMLPaneView returns the model that draws surface o.Surface with the
// theme and settings of m.
func NewTMLPaneView(m *OS, o TMLPaneOptions) *TMLPaneView {
	return &TMLPaneView{m: m, o: o, v: &tmlView{id: o.Surface, at: time.Now()}}
}

// Closed reports whether the view ended because the surface closed.
func (t *TMLPaneView) Closed() bool { return t.closed }

// Err is why the view ended when it was not the surface closing or a quit.
func (t *TMLPaneView) Err() error { return t.err }

func (t *TMLPaneView) Init() tea.Cmd { return t.refresh() }

func (t *TMLPaneView) read() tea.Cmd {
	if t.v.surface == nil {
		t.note = ""
	}
	call, id := t.o.Call, t.o.Surface
	return func() tea.Msg {
		raw, err := call("tml-get", map[string]any{"surface": id}, tmlInputTimeout)
		if err != nil {
			return tmlPaneGot{err: err}
		}
		p := tmlGetPayload(id, raw)
		if p == nil {
			return tmlPaneGot{err: errors.New("tml-get answered with no surface")}
		}
		return tmlPaneGot{p: p}
	}
}

func (t *TMLPaneView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := t.update(msg)
	if t.closed || t.err != nil {
		return t, t.m.QuitCmd()
	}
	return t, batchCmds(cmd, t.timers())
}

func (t *TMLPaneView) update(msg tea.Msg) tea.Cmd {
	v := t.v
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		t.w, t.h = msg.Width, msg.Height
		v.content = ""
	case tmlPaneGot:
		v.refreshing = false
		again := t.readAgain
		t.readAgain = false
		if msg.err != nil {
			var verr *session.VerbCallError
			if errors.As(msg.err, &verr) && verr.Code == session.ErrVerbNoSurface {
				t.closed = true
				return nil
			}
			if again {
				return t.refresh()
			}
			t.note = "Could not read the surface: " + msg.err.Error()
			return nil
		}
		cmd := t.load(msg.p)
		if again {
			return batchCmds(cmd, t.refresh())
		}
		return cmd
	case TMLPanePush:
		if msg.Closed {
			t.closed = true
			return nil
		}
		return t.push(msg)
	case TMLPaneReread:
		return t.refresh()
	case TMLPaneLost:
		t.err = msg.Err
	case tmlPaneAcked:
		v.inflight--
		if msg.err == nil && msg.version > v.acked {
			v.acked = msg.version
		}
		switch {
		case daemonclient.VerbReplyLost(msg.err):
			t.note = "No reply. Check the result before you try again."
		case msg.err != nil:
			t.note = "The surface could not send what you did: " + msg.err.Error()
		case msg.failed != "":
			t.note = msg.failed
		}
		if v.inflight == 0 && t.later != nil {
			later := t.later
			t.later = nil
			switch p := later.(type) {
			case TMLPanePush:
				return t.push(p)
			case *session.TMLSurfacePayload:
				return t.load(p)
			}
		}
	case TMLViewFlushMsg:
		if !v.viewDue {
			return nil
		}
		v.viewAt = time.Time{}
		if raw, _ := tmlViewChange(v, true); raw != nil {
			return t.input(tmlInputReq{view: raw})
		}
	case tmlPaneFrame:
		t.frameArmed = false
		v.content = ""
	case tmlPaneClock:
		t.clockArmed = false
		if v.surface != nil && v.surface.NeedsClock() {
			v.surface.Tick()
			v.content = ""
		}
	case tea.KeyPressMsg:
		return t.key(msg.String())
	case tea.PasteMsg:
		return t.paste(msg.Content)
	case tea.MouseClickMsg:
		return t.mouse(uv.Mouse(msg.Mouse()), loom.Press)
	case tea.MouseReleaseMsg:
		return t.mouse(uv.Mouse(msg.Mouse()), loom.Release)
	case tea.MouseMotionMsg:
		return t.mouse(uv.Mouse(msg.Mouse()), loom.Motion)
	case tea.MouseWheelMsg:
		return t.mouse(uv.Mouse(msg.Mouse()), loom.Press)
	}
	return nil
}

func (t *TMLPaneView) refresh() tea.Cmd {
	if t.v.refreshing {
		t.readAgain = true
		return nil
	}
	t.v.refreshing = true
	return t.read()
}

func (t *TMLPaneView) push(p TMLPanePush) tea.Cmd {
	v := t.v
	if v.surface != nil && p.Version <= v.version {
		return nil
	}
	if v.surface == nil || v.refreshing {
		return t.refresh()
	}
	if p.DocVersion == v.docVersion {
		if v.inflight > 0 {
			t.later = p
			return nil
		}
		if p.Version < v.acked {
			return nil
		}
	}
	if len(p.Ops) > 0 && tmlPatch(v, &session.TMLSurfacePayload{Surface: v.id, Version: p.Version, DocVersion: p.DocVersion, Ops: p.Ops}) {
		v.content = ""
		return nil
	}
	return t.refresh()
}

func (t *TMLPaneView) load(p *session.TMLSurfacePayload) tea.Cmd {
	v := t.v
	if v.surface != nil && p.Version <= v.version {
		return nil
	}
	if v.surface != nil && p.DocVersion == v.docVersion {
		if v.inflight > 0 {
			t.later = p
			return nil
		}
		if p.Version < v.acked {
			return nil
		}
	}
	if v.doc == nil || p.DocVersion != v.docVersion {
		lim := tml.PersonLimits()
		doc, err := tml.Parse(p.Doc, &tml.ParseOptions{Limits: &lim})
		if err != nil {
			t.note = "The surface's document does not parse: " + err.Error()
			return nil
		}
		v.doc = doc
	}
	if err := tmlMount(v, p.State, t.m.tmlPalette, t.m.tmlPaletteKey()); err != nil {
		t.note = err.Error()
		return nil
	}
	v.title, v.owner = p.Title, p.Owner
	v.version, v.docVersion = p.Version, p.DocVersion
	v.content = ""
	return nil
}

func (t *TMLPaneView) readOnly() bool { return t.o.NoInput != "" }

func (t *TMLPaneView) key(key string) tea.Cmd {
	v := t.v
	if v.surface == nil && key == "r" && !v.refreshing && t.note != "" {
		return t.refresh()
	}
	if v.surface == nil || t.readOnly() {
		return nil
	}
	t.note = ""
	if v.confirm != nil {
		a := *v.confirm
		roomW, roomH := t.room()
		if (key == "y" || key == "n") && !tmlQuestionFits(len(t.question(a, roomW)), roomH) {
			return nil
		}
		switch key {
		case "y":
			v.confirm = nil
			if v.confirmed == nil {
				v.confirmed = map[string]bool{}
			}
			v.confirmed[t.confirmKey(a)] = true
			v.content = ""
			return t.input(tmlInputReq{actions: []tmlPaneAction{a}})
		case "n", "esc":
			v.confirm = nil
			v.content = ""
		}
		return nil
	}
	res, err := v.surface.Key(key)
	if err != nil {
		clientLog("TML surface %s: key %s: %v", v.id, key, err)
	}
	if key == "esc" && t.o.Popup && len(res.Changed) == 0 && !res.View && len(res.Effects) == 0 {
		return t.input(tmlInputReq{closing: true})
	}
	return t.result(res)
}

func (t *TMLPaneView) paste(text string) tea.Cmd {
	v := t.v
	if v.surface == nil || v.confirm != nil || t.readOnly() {
		return nil
	}
	res, err := v.surface.Paste(text)
	if err != nil {
		clientLog("TML surface %s: paste: %v", v.id, err)
	}
	return t.result(res)
}

func (t *TMLPaneView) mouse(mouse uv.Mouse, action loom.MouseAction) tea.Cmd {
	v := t.v
	if v.surface == nil || v.confirm != nil || t.readOnly() {
		return nil
	}
	dx, dy, _, _ := tmldraw.Inset(t.room())
	res, err := v.surface.Mouse(tmlLoomMouse(mouse, action, dx, dy))
	if err != nil {
		clientLog("TML surface %s: mouse: %v", v.id, err)
	}
	return t.result(res)
}

func (t *TMLPaneView) result(res loom.Result) tea.Cmd {
	v := t.v
	if len(res.Changed) > 0 || res.View || len(res.Effects) > 0 {
		v.content = ""
	}
	roomW, roomH := t.room()
	r, cmds, _ := tmlEffects(t, v, res, roomW, roomH)
	view, flush := tmlViewChange(v, res.View)
	if flush != nil {
		cmds = append(cmds, flush)
	}
	r.view = view
	if r.sends() {
		cmds = append(cmds, t.input(r))
	}
	return batchCmds(cmds...)
}

func (t *TMLPaneView) input(r tmlInputReq) tea.Cmd {
	nonce := ""
	if t.o.Nonce != nil {
		nonce = t.o.Nonce()
	}
	if nonce == "" {
		t.note = "This pane-view holds no presence, so the surface takes no input."
		return nil
	}
	v := t.v
	params := r.params(v.id, nonce)
	call := t.o.Call
	done := make(chan struct{})
	v.inflight++
	prev := v.sent
	v.sent = done
	return func() tea.Msg {
		if prev != nil {
			<-prev
		}
		defer close(done)
		raw, err := call("tml-input", params, tmlInputTimeout)
		if err != nil {
			clientLog("TML surface %s: tml-input: %v", v.id, err)
			return tmlPaneAcked{err: err}
		}
		version, failed, _ := tmlInputAck(raw)
		return tmlPaneAcked{version: version, failed: failed}
	}
}

func (t *TMLPaneView) timers() tea.Cmd {
	s := t.v.surface
	if s == nil {
		return nil
	}
	var cmds []tea.Cmd
	if !t.frameArmed {
		if wait, ok := s.NextFrame(); ok {
			t.frameArmed = true
			cmds = append(cmds, tea.Tick(max(wait, time.Millisecond), func(time.Time) tea.Msg { return tmlPaneFrame{} }))
		}
	}
	if !t.clockArmed && s.NeedsClock() {
		t.clockArmed = true
		cmds = append(cmds, tea.Tick(time.Minute, func(time.Time) tea.Msg { return tmlPaneClock{} }))
	}
	return batchCmds(cmds...)
}

func (t *TMLPaneView) noteText() string {
	if t.v.surface == nil && t.note != "" {
		return "Press r to retry. " + t.note
	}
	if t.note != "" {
		return t.note
	}
	return t.o.NoInput
}

func (t *TMLPaneView) room() (int, int) {
	h := t.h
	if t.noteText() != "" {
		h--
	}
	return max(t.w, 1), max(h, 1)
}

func (t *TMLPaneView) placement() string {
	if t.o.Popup {
		return "popup"
	}
	return "pane"
}

func (t *TMLPaneView) frame() string {
	v := t.v
	fullW, fullH := t.room()
	if v.surface == nil {
		return tmlWaitingFrame(fullW, fullH)
	}
	m := t.m
	if key := m.tmlPaletteKey(); key != v.palKey {
		v.surface.SetPalette(m.tmlPalette())
		v.palKey = key
		v.content = ""
	}
	v.surface.SetPlacement(t.placement())
	dx, dy, iw, ih := tmldraw.Inset(fullW, fullH)
	cw, ch := max(iw, 1), max(ih, 1)
	sh := ch
	confirmText := ""
	if v.confirm != nil {
		lines := t.question(*v.confirm, cw)
		if tmlQuestionFits(len(lines), ch) {
			confirmText = tmlConfirmText(lines, nil)
		} else {
			ask := foregroundStyle(theme.UIPtr().Warning).Bold(true)
			var out []string
			for _, l := range tmlWrapWords(tmlTooSmall, cw) {
				out = append(out, ask.Render(l))
			}
			confirmText = strings.Join(out[:min(len(out), max(ch-1, 1))], "\n")
		}
		sh = max(ch-strings.Count(confirmText, "\n")-1, 1)
	}
	m.tmlMotion(v)
	buf := m.renderSurface(v.surface, cw, sh)
	if damage := v.surface.Damage(); len(damage) > 0 || v.content == "" || v.w != cw || v.h != sh {
		v.content, v.w, v.h = buf.Render(), cw, sh
	}
	out := v.content
	if confirmText != "" && sh < ch {
		out += "\n" + confirmText
	}
	return tmldraw.Pad(out, dx, dy, fullW, fullH)
}

func (t *TMLPaneView) View() tea.View {
	text := t.frame()
	if note := t.noteText(); note != "" && t.h > 1 {
		dim := foregroundStyle(theme.UIPtr().FgDim)
		text += "\n" + dim.Render(ansi.Truncate(note, max(t.w, 1), "…"))
	}
	view := tea.NewView(text)
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = t.v.title
	return view
}

func (t *TMLPaneView) resolve(a tmlPaneAction) (tmlPaneAction, string) {
	if a.Verb == "send-text" && tmlSessionOf(a, t.o.Session) == t.o.Session {
		t.panes = t.listPanes()
	}
	return tmlResolveIn(a, t.o.Session, t.panes)
}

func (t *TMLPaneView) listPanes() []tmlPaneRef {
	raw, err := t.o.Call("list-windows", map[string]any{"session": t.o.Session}, tmlInputTimeout)
	if err != nil {
		return nil
	}
	var res struct {
		Windows []struct {
			ID   string `json:"window_id"`
			Name string `json:"custom_name"`
			Kind string `json:"kind"`
		} `json:"windows"`
	}
	if jsonx.Unmarshal(raw, &res) != nil {
		return nil
	}
	panes := make([]tmlPaneRef, 0, len(res.Windows))
	for _, w := range res.Windows {
		panes = append(panes, tmlPaneRef{ID: w.ID, Name: w.Name, Kind: w.Kind})
	}
	return panes
}

func (t *TMLPaneView) question(a tmlPaneAction, w int) []string {
	return tmlQuestionIn(a, t.o.Session, func(id string) string { return tmlPaneLabel(t.panes, id) }, w)
}

func (t *TMLPaneView) confirmKey(a tmlPaneAction) string { return tmlConfirmKeyIn(a, t.o.Session) }

func (t *TMLPaneView) warn(text string) { t.note = text }

func (t *TMLPaneView) copy(text string) tea.Cmd {
	if text == "" {
		return nil
	}
	t.note = "Copied " + strconv.Itoa(len(text)) + " chars"
	return t.m.clipboardWriteCmd(text)
}
