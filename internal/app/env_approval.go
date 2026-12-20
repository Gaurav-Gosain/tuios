package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	kcell "tuios.dev/cell"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"

	"github.com/Gaurav-Gosain/tuios/internal/direnv"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"tuios.dev/ui"
)

const overlayKindEnvApproval = "envapproval"

const (
	envApprovalWidth = 72
	envViewRows      = 12
)

var envApprovalRows = []string{"Approve", "Revoke", "Not now"}

const (
	envRowApprove = iota
	envRowRevoke
	envRowLater
)

type envApprovalState struct {
	open     *session.DirEnvAsk
	lines    []string
	top      int
	seenEnd  bool
	selected int
	openedAt time.Time
	busy     bool
	err      string
}

// DirEnvMsg carries a .tuios-env file for the panel, or a notice.
type DirEnvMsg struct {
	Payload session.DirEnvPayload
}

type envApprovalDoneMsg struct {
	path, verb string
	err        error
}

var envCaller = callEnvVerb

func callEnvVerb(verb string, params map[string]any) error {
	client, err := session.DialVerbClient()
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	_, err = client.Call(verb, params)
	return err
}

// EnvApprovalOpen reports whether the .tuios-env panel owns the keyboard.
func (m *OS) EnvApprovalOpen() bool { return m.envApproval.open != nil }

// CloseEnvApproval closes the panel. Nothing changes.
func (m *OS) CloseEnvApproval() { m.envApproval = envApprovalState{} }

func (m *OS) handleDirEnv(p session.DirEnvPayload) {
	if p.Notice != "" {
		m.ShowNotification(p.Notice, "info", 2*m.Settings.NotificationDuration)
	}
	if p.Ask == nil {
		return
	}
	a := *p.Ask
	lines := strings.Split(strings.TrimSuffix(a.Content, "\n"), "\n")
	if a.Content == "" {
		lines = nil
	}
	for i, l := range lines {
		lines[i] = direnv.Visible(l)
	}
	m.envApproval = envApprovalState{open: &a, lines: lines, selected: envRowLater, openedAt: pluginApprovalNow()}
	m.envApproval.seenEnd = len(lines) <= envViewRows
}

func (m *OS) envApprovalSettled() bool {
	return pluginApprovalNow().Sub(m.envApproval.openedAt) >= pluginApprovalSettle
}

// EnvApprovalSelect puts the cursor on a row, as a hover does.
func (m *OS) EnvApprovalSelect(idx int) {
	if idx >= 0 && idx < len(envApprovalRows) && m.envApprovalSettled() {
		m.envApproval.selected = idx
	}
}

func (m *OS) envMoveFocus(delta int) {
	btns := m.envButtons()
	at := 0
	for i, b := range btns {
		if b == m.envApproval.selected {
			at = i
		}
	}
	m.envApproval.selected = btns[(at+delta+len(btns))%len(btns)]
}

func (m *OS) envScroll(delta int) {
	st := &m.envApproval
	st.top = min(max(st.top+delta, 0), max(len(st.lines)-envViewRows, 0))
	if st.top+envViewRows >= len(st.lines) {
		st.seenEnd = true
	}
}

// EnvApprovalKey handles a key while the panel is open. Keys a script or
// a pane sent through the client answer nothing.
func (m *OS) EnvApprovalKey(key string) tea.Cmd {
	st := &m.envApproval
	if st.open == nil || !m.envApprovalSettled() || m.ProcessingRemoteKeys || m.pressingTapeKeys {
		return nil
	}
	switch key {
	case "esc", "q":
		m.CloseEnvApproval()
	case "a":
		return m.EnvApprovalActivate(envRowApprove)
	case "r":
		if st.open.Approved {
			return m.EnvApprovalActivate(envRowRevoke)
		}
	case "left", "shift+tab", "up":
		m.envMoveFocus(-1)
	case "right", "tab", "down":
		m.envMoveFocus(1)
	case "pgdown", "space", "ctrl+d":
		m.envScroll(envViewRows - 1)
	case "pgup", "ctrl+u":
		m.envScroll(-(envViewRows - 1))
	case "enter":
		return m.EnvApprovalActivate(st.selected)
	}
	return nil
}

// EnvApprovalActivate answers with row idx, from enter or a click.
// Approve needs the whole file to have been on the screen.
func (m *OS) EnvApprovalActivate(idx int) tea.Cmd {
	st := &m.envApproval
	if st.open == nil || st.busy || !m.envApprovalSettled() {
		return nil
	}
	st.selected = idx
	a := st.open
	switch idx {
	case envRowLater:
		m.CloseEnvApproval()
		return nil
	case envRowApprove:
		if a.Reason != "" {
			st.err = "tuios cannot use this file, so you cannot approve it."
			return nil
		}
		if !st.seenEnd {
			st.err = "Read the whole file first. Press Page Down to see the rest."
			return nil
		}
	}
	verb, params := "env-revoke", map[string]any{"path": a.Path}
	if idx == envRowApprove {
		verb, params["hash"] = "env-approve", a.Hash
	}
	st.busy, st.err = true, ""
	path := a.Path
	return func() tea.Msg { return envApprovalDoneMsg{path: path, verb: verb, err: envCaller(verb, params)} }
}

func (m *OS) envApprovalDone(msg envApprovalDoneMsg) {
	st := &m.envApproval
	if st.open == nil || st.open.Path != msg.path {
		return
	}
	st.busy = false
	if msg.err != nil {
		st.err = msg.err.Error()
		return
	}
	text := "You approved " + shortenHome(msg.path) + ". New shells in its folder get its variables."
	if msg.verb == "env-revoke" {
		text = "You revoked " + shortenHome(msg.path) + ". New shells do not get its variables."
	}
	m.CloseEnvApproval()
	m.ShowNotification(text, "info", m.Settings.NotificationDuration)
}

func (m *OS) envButtons() []int {
	if m.envApproval.open != nil && m.envApproval.open.Approved {
		return []int{envRowLater, envRowRevoke, envRowApprove}
	}
	return []int{envRowLater, envRowApprove}
}

var envButtonKeys = [...]string{envRowApprove: "a", envRowRevoke: "r", envRowLater: "esc"}

var (
	envSlotCode    = ui.SlotOf("code")
	envSlotGutter  = ui.SlotOf("code.gutter")
	envSlotComment = ui.SlotOf("code.comment")
	envSlotWarn    = ui.DefineSlot("envapproval.warn", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Warning})
)

func (m *OS) renderEnvApproval() (string, overlay.Geometry, []overlayRowHit) {
	st := &m.envApproval
	a := st.open
	pal := m.overlayUI()
	inner := max(min(envApprovalWidth, m.modalRoomWidth()-6), 30)

	status := "It is not approved. New shells in its folder do not get its variables."
	switch {
	case a.Reason != "":
		status = "tuios cannot use this file: " + a.Reason + "."
	case a.Approved:
		status = "It is approved. New shells in its folder get its variables."
	}
	statusLines := wrapPlain(status, inner)
	var alert kit.Alert
	alertH := 0
	if len(a.Problems) > 0 {
		body := make([]string, len(a.Problems))
		for i, p := range a.Problems {
			body[i] = p + "."
		}
		alert = kit.Alert{Tone: ui.Warning, Title: "tuios does not use some lines", Body: strings.Join(body, "\n")}
		alertH = alert.Height(inner)
	}
	shown := min(len(st.lines), envViewRows)
	blockH := max(shown, 1) + 2
	end := min(st.top+envViewRows, len(st.lines))
	note, noteWarn := "", false
	if len(st.lines) > envViewRows {
		note = fmt.Sprintf("Lines %d to %d of %d. Press Page Down to see more.", st.top+1, end, len(st.lines))
	}
	switch {
	case st.busy:
		note = "Sending your answer..."
	case st.err != "":
		note, noteWarn = st.err, true
	}
	var noteLines []string
	if note != "" {
		noteLines = wrapPlain(note, inner)
	}

	rows := 1 + len(statusLines) + 1 + blockH + 1
	if alertH > 0 {
		rows += alertH + 1
	}
	if len(noteLines) > 0 {
		rows += len(noteLines)
	}
	rows++

	hints := []overlay.Hint{{Key: "tab", Label: "move"}, {Key: overlay.EnterKey(), Label: "choose"}}
	if len(st.lines) > envViewRows {
		hints = append(hints, overlay.Hint{Key: "pgdn", Label: "more"})
	}
	p := kitpanel.Panel{
		Title: "Approve the variables in this file?",
		Width: inner,
		Body:  rows,
		Hints: hints,
		Boxed: kitpanel.Boxed(pal),
	}
	var hits []overlayRowHit
	content, geo := m.drawKitPanel(overlayKindEnvApproval, p, pal, func(f *ui.Frame, r kcell.Rect) {
		muted, ink := f.Style(ui.TextMuted, 0), f.Style(ui.TextInk, 0)
		y := r.Y
		f.TextCut(r.X, y, truncPathLeft(shortenHome(a.Path), r.W), ink, r.W)
		y++
		for _, l := range statusLines {
			f.TextCut(r.X, y, l, muted, r.W)
			y++
		}
		y++
		if alertH > 0 {
			alert.Draw(f, kcell.Rect{X: r.X, Y: y, W: r.W, H: alertH})
			y += alertH + 1
		}
		block := kcell.Rect{X: r.X, Y: y, W: r.W, H: blockH}
		code := f.Style(envSlotCode, 0)
		f.Fill(block, code)
		gw := len(strconv.Itoa(max(len(st.lines), 1))) + 3
		tx := block.X + gw
		tw := max(block.X+block.W-1-tx, 1)
		if len(st.lines) == 0 {
			f.TextCut(tx, y+1, "The file is empty.", f.Style(envSlotComment, 0), tw)
		}
		for i := st.top; i < end; i++ {
			ry := y + 1 + i - st.top
			f.TextR(block.X+gw-2, ry, strconv.Itoa(i+1), f.Style(envSlotGutter, 0))
			line := st.lines[i]
			s := code
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				s = f.Style(envSlotComment, 0)
			}
			f.TextCut(tx, ry, line, s, tw)
		}
		y += blockH
		if len(noteLines) > 0 {
			ns := muted
			if noteWarn {
				ns = f.Style(envSlotWarn, 0)
			}
			for _, l := range noteLines {
				f.TextCut(r.X, y, l, ns, r.W)
				y++
			}
		}
		y = r.Y + r.H - 1
		btns := m.envButtons()
		x := r.X + r.W
		for i := len(btns) - 1; i >= 0; i-- {
			idx := btns[i]
			label := envApprovalRows[idx]
			key := envButtonKeys[idx]
			bw := kit.ButtonKeyWidth(key, label)
			x -= bw
			kind := kit.Secondary
			var bs token.State
			if idx == envRowApprove {
				kind = kit.Primary
				if a.Reason != "" {
					bs |= token.Disabled
				}
			}
			if st.selected == idx {
				bs |= token.Focused
			}
			kit.ButtonKey(f, x, y, key, label, kind, bs)
			hits = append(hits, overlayRowHit{Rect: overlay.Rect{X0: x, Y0: y, X1: x + bw, Y1: y + 1}, Idx: idx, Focus: st.selected == idx})
			x -= 2
		}
	})
	return content, geo, hits
}
