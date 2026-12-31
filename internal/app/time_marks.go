package app

import (
	"image"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/internal/timemarks"
)

const timeMarksMinGap = 500 * time.Millisecond

type timeMarkKey struct {
	scrollback int
	marks      int
	seq        uint64
	state      string
	alt        bool
}

type paneTimeMarks struct {
	labels   []timemarks.Label
	key      timeMarkKey
	read     bool
	inFlight bool
	last     time.Time
	retry    bool
}

type timeLabelHit struct {
	rect image.Rectangle
	at   int64
}

type timeMarksState struct {
	panes   map[string]*paneTimeMarks
	hits    []timeLabelHit
	hover   int64
	hoverOn bool
}

type timeMarksMsg struct {
	window string
	key    timeMarkKey
	labels []timemarks.Label
	err    error
}

type timeMarksRetryMsg struct{ window string }

// TimeMarksOn reports whether the time marks view is on.
func (m *OS) TimeMarksOn() bool { return m.Settings.TimeMarks }

// ToggleTimeMarks shows or hides the time marks on every pane.
func (m *OS) ToggleTimeMarks() tea.Cmd {
	m.Settings.TimeMarks = !m.Settings.TimeMarks
	if !m.Settings.TimeMarks {
		m.timeMarks = timeMarksState{}
		m.MarkAllDirty()
		m.ShowNotification("Time marks are off.", "info", m.Settings.NotificationDuration)
		return nil
	}
	m.ShowNotification("Time marks are on. Point at a time to see the date.", "info", m.Settings.NotificationDuration)
	m.MarkAllDirty()
	return m.timeMarksRefresh()
}

func (m *OS) timeMarkKeyOf(w *terminal.Window) timeMarkKey {
	k := timeMarkKey{
		scrollback: w.ScrollbackLenSync(),
		seq:        w.AgentCompletionSeq,
		state:      w.AgentState,
		alt:        w.IsAltScreen(),
	}
	if w.Terminal != nil {
		if l := w.Terminal.SemanticMarkers(); l != nil {
			k.marks = l.Len()
		}
	}
	return k
}

func (m *OS) timeMarksVisible(w *terminal.Window) bool {
	return w != nil && w.Terminal != nil && w.Workspace == m.CurrentWorkspace && !w.Minimized
}

func (m *OS) timeMarksRefresh() tea.Cmd {
	if !m.Settings.TimeMarks {
		return nil
	}
	if m.timeMarks.panes == nil {
		m.timeMarks.panes = make(map[string]*paneTimeMarks)
	}
	var cmds []tea.Cmd
	for _, w := range m.Windows {
		if !m.timeMarksVisible(w) {
			continue
		}
		p := m.timeMarks.panes[w.ID]
		if p == nil {
			p = &paneTimeMarks{}
			m.timeMarks.panes[w.ID] = p
		}
		key := m.timeMarkKeyOf(w)
		if p.read && p.key == key || p.inFlight || p.retry {
			continue
		}
		if wait := timeMarksMinGap - time.Since(p.last); wait > 0 {
			p.retry = true
			id := w.ID
			cmds = append(cmds, tea.Tick(wait, func(time.Time) tea.Msg { return timeMarksRetryMsg{window: id} }))
			continue
		}
		if c := m.readTimeMarks(w, p, key); c != nil {
			cmds = append(cmds, c)
		}
	}
	return batchCmds(cmds...)
}

func (m *OS) readTimeMarks(w *terminal.Window, p *paneTimeMarks, key timeMarkKey) tea.Cmd {
	p.last = time.Now()
	if !m.IsDaemonSession || m.DaemonClient == nil {
		p.key, p.read = key, true
		p.labels = m.localTimeLabels(w)
		m.repaintWindowID(w.ID)
		return nil
	}
	p.inFlight = true
	req := scrollbackCaptureRequest{
		Session: m.SessionName,
		Window:  w.ID,
		Host:    m.AttachedHost,
		Build:   m.DaemonClient.ClientVersion(),
	}
	clientSB := key.scrollback
	return func() tea.Msg {
		labels, err := fetchTimeLabels(req, clientSB)
		return timeMarksMsg{window: req.Window, key: key, labels: labels, err: err}
	}
}

func (m *OS) localTimeLabels(w *terminal.Window) []timemarks.Label {
	w.RLockIO()
	defer w.RUnlockIO()
	l := w.Terminal.SemanticMarkers()
	if l == nil {
		return nil
	}
	return timemarks.Labels(timemarks.FromMarkers(l.All()), 0)
}

func fetchTimeLabels(req scrollbackCaptureRequest, clientSB int) ([]timemarks.Label, error) {
	c, err := dialSessionDaemon(req.Host, req.Build)
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Close() }()
	raw, err := c.CallWithTimeout("time-marks", map[string]any{
		"session": req.Session,
		"window":  req.Window,
	}, scrollbackCaptureTimeout)
	if err != nil {
		return nil, err
	}
	var out struct {
		Marks      []timemarks.Mark `json:"marks"`
		Scrollback int              `json:"scrollback"`
	}
	if err := jsonx.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return timemarks.Labels(out.Marks, clientSB-out.Scrollback), nil
}

func (m *OS) handleTimeMarksMsg(msg timeMarksMsg) tea.Cmd {
	p := m.timeMarks.panes[msg.window]
	if !m.Settings.TimeMarks {
		delete(m.timeMarks.panes, msg.window)
		return nil
	}
	if p == nil {
		return nil
	}
	p.inFlight = false
	if msg.err != nil {
		m.LogError("time marks: %v", msg.err)
		p.key, p.read = msg.key, true
		return nil
	}
	p.key, p.read, p.labels = msg.key, true, msg.labels
	m.repaintWindowID(msg.window)
	return m.timeMarksRefresh()
}

func (m *OS) handleTimeMarksRetry(msg timeMarksRetryMsg) tea.Cmd {
	if p := m.timeMarks.panes[msg.window]; p != nil {
		p.retry = false
	}
	return m.timeMarksRefresh()
}

func (m *OS) renderTimeMarks() []*lipgloss.Layer {
	m.timeMarks.hits = m.timeMarks.hits[:0]
	if !m.Settings.TimeMarks || len(m.timeMarks.panes) == 0 {
		return nil
	}
	pal := theme.UIPtr()
	style := foregroundStyle(pal.FgDim).Background(pal.Card)
	var layers []*lipgloss.Layer
	zoomed := m.zoomedWindow()
	for i, w := range m.Windows {
		if !m.timeMarksVisible(w) || w.IsAltScreen() || (zoomed != nil && w != zoomed) {
			continue
		}
		p := m.timeMarks.panes[w.ID]
		if p == nil || len(p.labels) == 0 {
			continue
		}
		cw, ch := w.ContentWidth(), w.ContentHeight()
		border := w.BorderOffset()
		top := w.ScrollbackLenSync() - scrollbarViewOffset(w)
		z := windowLayerZ(w, false) + 1
		for _, l := range p.labels {
			y := l.Row - top
			if y < 0 || y >= ch {
				continue
			}
			text := " " + l.Text + " "
			tw := ansi.StringWidth(text)
			if tw+2 > cw {
				continue
			}
			sx := w.X + border + cw - tw - 1
			sy := w.Y + border + y
			if m.WindowAt(sx, sy) != i || m.WindowAt(sx+tw-1, sy) != i {
				continue
			}
			layers = append(layers, lipgloss.NewLayer(style.Render(text)).X(sx).Y(sy).Z(z).ID("time-mark"))
			m.timeMarks.hits = append(m.timeMarks.hits, timeLabelHit{rect: image.Rect(sx, sy, sx+tw, sy+1), at: l.At})
		}
	}
	return layers
}

func (m *OS) timeLabelAt(x, y int) (int64, bool) {
	if !m.Settings.TimeMarks {
		return 0, false
	}
	pt := image.Pt(x, y)
	for _, h := range m.timeMarks.hits {
		if pt.In(h.rect) {
			return h.at, true
		}
	}
	return 0, false
}

// TimeMarkHoverAt records the time under the pointer at layout (x, y), and
// reports whether there is one.
func (m *OS) TimeMarkHoverAt(x, y int) bool {
	at, ok := m.timeLabelAt(x, y)
	if ok == m.timeMarks.hoverOn && at == m.timeMarks.hover {
		return ok
	}
	m.timeMarks.hover, m.timeMarks.hoverOn = at, ok
	m.MarkAllDirty()
	return ok
}

// TimeMarkHoverActive reports whether a time label shows its date now.
func (m *OS) TimeMarkHoverActive() bool { return m.timeMarks.hoverOn }

func (m *OS) renderTimeMarkLabel() *lipgloss.Layer {
	if !m.Settings.TimeMarks || !m.timeMarks.hoverOn {
		return nil
	}
	label := tooltipLabel(timemarks.Full(m.timeMarks.hover, time.Now()), max(m.GetRenderWidth()-2, 1), theme.UIPtr())
	return m.pointerLabelLayer(label, "time-mark-label")
}
