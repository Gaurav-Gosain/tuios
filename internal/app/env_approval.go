package app

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/direnv"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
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
	case "up", "shift+tab":
		st.selected = max(st.selected-1, 0)
	case "down", "tab":
		st.selected = min(st.selected+1, len(envApprovalRows)-1)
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

func (m *OS) renderEnvApproval() (string, overlay.Geometry, []overlayRowHit) {
	st := &m.envApproval
	a := st.open
	pal := m.overlayUI()
	bg := pal.Canvas
	width := overlay.DialogFitWidth(envApprovalWidth, m.modalRoomWidth())
	inner := max(width-2, 1)
	var body []string
	line := func(text string, ink color.Color) {
		body = append(body, dialogBodyLine(text, width, ink, bg))
	}
	body = append(body, dialogTitleLine("Approve the variables in this file?", inner, width, pal.Fg, bg))
	line(truncPathLeft(shortenHome(a.Path), inner), pal.FgDim)
	status := "It is not approved. New shells in its folder do not get its variables."
	switch {
	case a.Reason != "":
		status = "tuios cannot use this file: " + a.Reason + "."
	case a.Approved:
		status = "It is approved. New shells in its folder get its variables."
	}
	for _, w := range wrapPlain(status, inner) {
		line(w, pal.FgDim)
	}
	for _, p := range a.Problems {
		for _, w := range wrapPlain(p+".", inner) {
			line(w, pal.Warn)
		}
	}
	body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(width-2, 0), bg, pal), width, bg))
	gutter := len(strconv.Itoa(max(len(st.lines), 1)))
	end := min(st.top+envViewRows, len(st.lines))
	for i := st.top; i < end; i++ {
		num := fmt.Sprintf("%*d ", gutter, i+1)
		row := overlay.Style(bg).Render(" ") +
			overlay.Style(bg).Foreground(pal.FgMute).Render(num) +
			overlay.Style(bg).Foreground(pal.Fg).Render(overlay.Truncate(st.lines[i], max(inner-len(num)-1, 1)))
		body = append(body, chromekit.Fill(row, width, bg))
	}
	if len(st.lines) == 0 && a.Reason == "" {
		line("The file is empty.", pal.FgMute)
	}
	note, ink := "", pal.FgMute
	if len(st.lines) > envViewRows {
		note = fmt.Sprintf("Lines %d to %d of %d. Page Down and Page Up move the view.", st.top+1, end, len(st.lines))
	}
	switch {
	case st.busy:
		note = "Sending your answer..."
	case st.err != "":
		note, ink = st.err, pal.Warn
	}
	if note != "" {
		for _, w := range wrapPlain(note, inner) {
			line(w, ink)
		}
	}
	body = append(body, chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(width-2, 0), bg, pal), width, bg))
	top := len(body)
	for i, label := range envApprovalRows {
		body = append(body, dialogAnswerRow(label, st.selected == i, i == envRowRevoke, width, pal))
	}
	hints := []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}}
	if len(st.lines) > envViewRows {
		hints = append(hints, overlay.Hint{Key: "pgdn", Label: "scroll"})
	}
	hints = append(hints, overlay.Hint{Key: "esc", Label: "not now"})
	content, geo := overlay.Dialog{
		Title: "env approval",
		Width: width,
		Body:  strings.Join(body, "\n"),
		Hints: hints,
	}.Render(pal)
	hits := make([]overlayRowHit, 0, len(envApprovalRows))
	for i := range envApprovalRows {
		y := geo.BodyY + top + i
		hits = append(hits, overlayRowHit{Rect: overlay.Rect{X0: 0, Y0: y, X1: geo.Width, Y1: y + 1}, Idx: i})
	}
	return content, geo, hits
}
