package app

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const overlayKindPluginApproval = "pluginapproval"

const pluginApprovalWidth = 64

var pluginApprovalRows = []string{"Allow", "Deny", "Not now"}

const (
	pluginRowAllow = iota
	pluginRowDeny
	pluginRowLater
)

type pluginApprovalState struct {
	asks      []session.PluginApprovalAsk
	seen      map[string]bool
	open      *session.PluginApprovalAsk
	selected  int
	typed     string
	denyArmed bool
	openedAt  time.Time
	err       string
	busy      bool
	pager     askPager
}

// PluginApprovalsMsg carries the daemon's list of plugins that wait.
type PluginApprovalsMsg struct {
	Asks []session.PluginApprovalAsk
}

type pluginApprovalDoneMsg struct {
	id, trust string
	allow     bool
	err       error
}

// PluginApprovalOpen reports whether the dialog owns the keyboard.
func (m *OS) PluginApprovalOpen() bool { return m.pluginApproval.open != nil }

func pluginAskKey(a session.PluginApprovalAsk) string { return a.ID + "\x00" + a.Trust }

func pluginAskAdmin(a *session.PluginApprovalAsk) bool {
	return a != nil && slices.Contains(a.Grants, "admin")
}

func (m *OS) setPluginAsks(asks []session.PluginApprovalAsk) {
	st := &m.pluginApproval
	st.asks = asks
	if st.seen == nil {
		st.seen = map[string]bool{}
	}
	if st.open != nil {
		if slices.ContainsFunc(asks, func(a session.PluginApprovalAsk) bool { return pluginAskKey(a) == pluginAskKey(*st.open) }) {
			return
		}
		st.open = nil
	}
	m.openNextPluginAsk()
}

func (m *OS) openNextPluginAsk() {
	st := &m.pluginApproval
	for i := range st.asks {
		if a := st.asks[i]; !st.seen[pluginAskKey(a)] {
			st.seen[pluginAskKey(a)] = true
			st.open, st.selected, st.typed, st.err, st.busy = &a, pluginRowLater, "", "", false
			st.openedAt = pluginApprovalNow()
			st.denyArmed = false
			return
		}
	}
}

// ClosePluginApproval closes the dialog. The plugin keeps waiting.
func (m *OS) ClosePluginApproval() {
	m.pluginApproval.open = nil
	m.openNextPluginAsk()
}

const pluginApprovalSettle = 500 * time.Millisecond

var pluginApprovalNow = time.Now

func (m *OS) pluginApprovalSettled() bool {
	return pluginApprovalNow().Sub(m.pluginApproval.openedAt) >= pluginApprovalSettle
}

func pluginApprovalWord(a *session.PluginApprovalAsk) string {
	if pluginAskAdmin(a) {
		return "admin"
	}
	return "allow"
}

// PluginApprovalSelect puts the cursor on an answer row, as a hover does.
func (m *OS) PluginApprovalSelect(idx int) {
	if idx >= 0 && idx < len(pluginApprovalRows) && m.pluginApprovalSettled() {
		m.pluginApproval.selected = idx
	}
}

// PluginApprovalKey handles a key while the dialog is open.
//
// Allow takes a typed word: allow, or admin for a plugin that asks for it,
// then Enter. No row and no key alone allows, so keys meant for a pane, such
// as Tab and Enter or Up, Up and Enter, cannot. The cursor does not wrap.
func (m *OS) PluginApprovalKey(key, text string) tea.Cmd {
	st := &m.pluginApproval
	if st.open == nil || !m.pluginApprovalSettled() || m.ProcessingRemoteKeys || m.pressingTapeKeys {
		return nil
	}
	if key != "enter" {
		st.denyArmed = false
	}
	switch key {
	case "esc":
		m.ClosePluginApproval()
		return nil
	case "up":
		st.selected = max(st.selected-1, 0)
		return nil
	case "down":
		st.selected = min(st.selected+1, len(pluginApprovalRows)-1)
		return nil
	case "pgdown":
		st.pager.next()
		return nil
	case "pgup":
		st.pager.back()
		return nil
	case "enter":
		if strings.TrimSpace(st.typed) == pluginApprovalWord(st.open) {
			return m.pluginApprovalAnswer(true)
		}
		return m.pluginApprovalChoose(st.selected)
	case "backspace":
		if r := []rune(st.typed); len(r) > 0 {
			st.typed = string(r[:len(r)-1])
		}
		st.err = ""
		return nil
	case "ctrl+u":
		st.typed, st.err = "", ""
		return nil
	}
	if text != "" {
		st.typed += printableRunes(text)
	} else if len(key) == 1 && key[0] > 32 && key[0] <= 126 {
		st.typed += key
	}
	st.err = ""
	return nil
}

// PluginApprovalActivate is a click on row idx. Not now closes at once.
// Deny takes a second click or Enter. Allow never answers to a click: it
// asks for the typed word.
func (m *OS) PluginApprovalActivate(idx int) tea.Cmd {
	st := &m.pluginApproval
	if st.open == nil || st.busy || !m.pluginApprovalSettled() {
		return nil
	}
	if idx != pluginRowDeny {
		st.denyArmed = false
	}
	return m.pluginApprovalChoose(idx)
}

func (m *OS) pluginApprovalChoose(idx int) tea.Cmd {
	st := &m.pluginApproval
	st.selected = idx
	switch idx {
	case pluginRowLater:
		m.ClosePluginApproval()
		return nil
	case pluginRowAllow:
		st.err = "Type " + pluginApprovalWord(st.open) + ", then press Enter."
		return nil
	}
	if !st.denyArmed {
		st.denyArmed = true
		st.err = "Press Enter or click Deny again."
		return nil
	}
	return m.pluginApprovalAnswer(false)
}

func (m *OS) pluginApprovalAnswer(allow bool) tea.Cmd {
	st := &m.pluginApproval
	if st.open == nil || st.busy {
		return nil
	}
	admin := allow && pluginAskAdmin(st.open)
	st.busy, st.err = true, ""
	id, trust := st.open.ID, st.open.Trust
	params := map[string]any{"plugin_id": id, "trust": trust, "allow": allow, "admin": admin}
	return func() tea.Msg {
		return pluginApprovalDoneMsg{id: id, trust: trust, allow: allow, err: pluginCaller("plugin.approve", params)}
	}
}

func (m *OS) pluginApprovalDone(msg pluginApprovalDoneMsg) {
	st := &m.pluginApproval
	if st.open != nil && st.open.ID == msg.id && st.open.Trust == msg.trust {
		st.busy = false
		if msg.err != nil {
			st.err = msg.err.Error()
			return
		}
		st.open = nil
	}
	st.asks = sortx.DeleteFunc(st.asks, func(a session.PluginApprovalAsk) bool { return a.ID == msg.id && a.Trust == msg.trust })
	if msg.err == nil {
		text := fmt.Sprintf("You allowed the plugin %s. It runs now.", msg.id)
		if !msg.allow {
			text = fmt.Sprintf("You denied the plugin %s. It does not run.", msg.id)
		}
		m.ShowNotification(text, "info", m.Settings.NotificationDuration)
	}
	m.openNextPluginAsk()
}

const pluginApprovalMaxRuns = 4

func (m *OS) renderPluginApproval() (string, overlay.Geometry, []overlayRowHit) {
	st := &m.pluginApproval
	a := st.open
	pal := m.overlayUI()
	bg := pal.Canvas
	width := overlay.DialogFitWidth(pluginApprovalWidth, m.modalRoomWidth())
	inner := max(width-2, 1)

	var details []string
	line := func(text string, ink color.Color) {
		details = append(details, dialogBodyLine(text, width, ink, bg))
	}
	name := herdrplugin.ShownName(a.Name)
	if name == "" {
		name = a.ID
	}
	title := dialogTitleLine("Allow the plugin "+name+"?", inner, width, pal.Fg, bg)
	pluginAskLines(a, inner, false, pal, line)

	word := pluginApprovalWord(a)
	field := func(empty string) string {
		typed := fieldTail(printableRunes(st.typed), max(width-4, 1))
		if typed != "" {
			empty = ""
		}
		return chromekit.Fill(
			overlay.Style(bg).Render(" ")+
				overlay.Style(bg).Foreground(pal.AccentBright).Bold(true).Render(chromekit.FieldSigil())+
				overlay.Style(bg).Foreground(pal.Fg).Render(typed)+
				overlay.Cursor(" ", bg, pal.Fg)+
				overlay.Style(bg).Foreground(pal.FgMute).Render(overlay.Truncate(empty, max(width-5, 1))), width, bg)
	}
	note, ink := "Not now leaves it off. You can answer later with tuios plugins approve.", pal.FgMute
	switch {
	case st.busy:
		note = "Sending your answer..."
	case st.err != "":
		note, ink = st.err, pal.Warn
	case len(st.asks) > 1:
		note = fmt.Sprintf("%d plugins wait for your answer.", len(st.asks))
	}
	prompt := []string{dialogBodyLine("To allow it, type "+word+" and press Enter:", width, pal.Fg, bg), field("")}
	tail := dialogWrapped(append([]string{dialogBodyLine("", width, pal.FgDim, bg)}, prompt...), note, width, ink, bg)
	rows := answerRows(pluginApprovalRows, st.selected, pluginApprovalRisky(st), width, pal)
	hints := answerHints("answer later")

	room := m.GetRenderHeight() - answerDialogFrame - len(rows)
	page := len(details)
	if room > 0 && 1+len(details)+len(tail) > room {
		if page = room - 2 - len(prompt); page < askPageRows {
			prompt = []string{field(" Type " + word + " and press Enter")}
			page = room - 2 - len(prompt)
		}
		page = max(page, 0)
	}
	shown := st.pager.show(details, page)
	if page < len(details) {
		p := &st.pager
		notes := []string{dialogBodyLine(note, width, ink, bg)}
		switch {
		case st.busy:
		case st.err != "":
			notes = dialogWrapped(nil, st.err, width, pal.Warn, bg)
			notes = notes[:min(len(notes), page+1)]
			shown = shown[:len(shown)-min(len(notes)-1, len(shown))]
		case p.page > 0 && !p.unread():
			notes = []string{dialogBodyLine(p.position("PgDn", width), width, pal.FgMute, bg)}
		default:
			notes = []string{dialogBodyLine(p.position("PgDn", width), width, pal.Warn, bg)}
		}
		tail = append(notes, prompt...)
		hints = answerHints("later")
		if page > 0 {
			hints[0].Priority = overlay.HintOptional
			hints = slices.Insert(hints, 1, overlay.Hint{Key: "pgdn", Label: "more"})
		}
	}
	text := append(append([]string{title}, shown...), tail...)
	if over := len(text) - room; page == 0 && over > 0 {
		text = text[min(over, len(text)-1):]
	}
	return m.renderAnswerDialog(overlay.Dialog{Title: "Plugin approval", Width: width, Hints: hints}, text, rows, pal)
}

func pluginApprovalRisky(st *pluginApprovalState) int {
	if st.selected == pluginRowAllow && pluginAskAdmin(st.open) {
		return pluginRowAllow
	}
	return -1
}

func pluginPowers(a *session.PluginApprovalAsk) []string {
	var out []string
	switch {
	case slices.Contains(a.Grants, "admin"):
		out = append(out, "Admin: it does all that you can do in tuios.")
	case slices.Contains(a.Grants, "write"):
		out = append(out, "Write: it types in your panes and can run commands as you.")
	}
	own, asked := false, false
	for _, r := range a.Runs {
		switch kind, _, _ := strings.Cut(r, " "); kind {
		case "actions", "panes", "links":
			asked = true
		case "themes", "cells":
		default:
			own = true
		}
	}
	switch {
	case own:
		out = append(out, "It runs programs on its own, with your rights.")
	case asked:
		out = append(out, "It runs programs with your rights when you use it.")
	}
	return out
}

func pluginAskLines(a *session.PluginApprovalAsk, inner int, all bool, pal chromekit.Palette, line func(string, color.Color)) {
	if len(a.Grants) == 0 {
		line("It can use tuios only for what every pane may do.", pal.FgDim)
	} else {
		line("It can use tuios with these grants:", pal.FgDim)
		for _, g := range a.Grants {
			ink := pal.FgDim
			if g == "admin" || g == "write" {
				ink = pal.Warn
			}
			for i, w := range wrapPlain(herdrplugin.GrantMeaning(g), max(inner-9, 10)) {
				label := ""
				if i == 0 {
					label = g
				}
				line(fmt.Sprintf("  %-6s %s", label, w), ink)
			}
		}
	}
	line("It runs on its own, with your rights:", pal.FgDim)
	runs := a.Runs
	if len(runs) == 0 {
		runs = []string{"nothing"}
	}
	for i, r := range runs {
		if !all && i == pluginApprovalMaxRuns {
			line(fmt.Sprintf("  and %d more. Run tuios plugins info %s to see all.", len(runs)-pluginApprovalMaxRuns, a.ID), pal.FgDim)
			break
		}
		if !all {
			line("  "+r, pal.FgDim)
			continue
		}
		for j, w := range breakEvery(printableRunes(r), max(inner-4, 1)) {
			indent := "  "
			if j > 0 {
				indent = "    "
			}
			line(indent+w, pal.FgDim)
		}
	}
	line("Grants are not a sandbox. It can read your files.", pal.FgDim)
	line("", pal.FgDim)
	from, src := "from ", a.Source
	if p, ok := strings.CutPrefix(src, "folder "); ok {
		from, src = "from the folder ", p
	}
	src, commit, _ := strings.Cut(src, " @ ")
	id := a.ID + " " + herdrplugin.ShownName(a.Version)
	if all {
		for _, s := range []string{id, from + src} {
			for _, l := range breakEvery(printableRunes(s), inner) {
				line(l, pal.FgDim)
			}
		}
	} else {
		line(id, pal.FgDim)
		line(from+truncPathLeft(src, max(inner-len(from), 1)), pal.FgDim)
	}
	if commit != "" {
		line("commit "+overlay.Truncate(commit, max(inner-7, 1)), pal.FgDim)
	}
	if len(a.Report) > 0 {
		line("", pal.FgDim)
	}
	for _, r := range a.Report {
		for i, w := range wrapPlain(r.Text, max(inner-8, 10)) {
			label := ""
			if i == 0 {
				label = r.Label
			}
			line(fmt.Sprintf("%-7s %s", label, w), pal.FgDim)
		}
	}
}
