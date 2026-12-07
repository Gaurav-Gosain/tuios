package app

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/markdown"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/releasenotes"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const overlayKindReleaseNotes = "releasenotes"

const releaseNotesWidth = 96

type releaseNotesState struct {
	open    bool
	version string
	text    string
	scroll  int
	width   int
	key     ckLookKey
	lines   []string
}

func (m *OS) releaseNotesOnStart(cfg *config.UserConfig, local bool) {
	version, _ := buildIdentity()
	text, ok := releasenotes.For(version)
	if !ok || !local || m.welcomeAsk {
		return
	}
	notes, _ := releasenotes.Current()
	if m.releaseNotesSeen == notes {
		return
	}
	show := m.sidebarStateFound
	if cfg.Startup.ReleaseNotes != nil && !*cfg.Startup.ReleaseNotes {
		show = false
	}
	m.releaseNotesSeen = notes
	m.saveSidebarState()
	if show {
		m.relNotes = releaseNotesState{open: true, version: notes, text: text}
	}
}

// OpenReleaseNotes shows the release notes built into this binary. It
// reports false when the binary has none.
func (m *OS) OpenReleaseNotes() bool {
	version, text := releasenotes.Current()
	if text == "" {
		return false
	}
	m.relNotes = releaseNotesState{open: true, version: version, text: text}
	return true
}

// ReleaseNotesOpen reports whether the release notes are on the screen.
func (m *OS) ReleaseNotesOpen() bool { return m.relNotes.open }

// CloseReleaseNotes takes the release notes off the screen.
func (m *OS) CloseReleaseNotes() { m.relNotes = releaseNotesState{} }

func (m *OS) releaseNotesHints() []overlay.Hint {
	return []overlay.Hint{
		{Key: hintListMoveLetters, Label: "scroll"},
		{Key: "esc", Label: "close"},
	}
}

func (m *OS) releaseNotesLayout() (width int, lines []string, rows, maxScroll int, hints []overlay.Hint) {
	width = m.panelWidth(releaseNotesWidth)
	pal := m.overlayUI()
	pal.Canvas = pal.Surface
	key := ckLookKey{theme: theme.Generation(), depth: pal.Depth, ascii: chromekit.UseASCII(), plain: m.Settings.NoNerdFont,
		canvas: pal.Canvas, panel: pal.Panel, fg: pal.Fg, accent: pal.Accent, glyphs: theme.Glyphs()}
	rn := &m.relNotes
	if rn.lines == nil || rn.width != width || rn.key != key {
		l := m.buildCockpitLook(pal)
		inner := max(width-2, 1)
		md := &ckMD{m: m, l: l, open: true, wrap: true}
		lead := overlay.Style(pal.Surface).Render(" ")
		var c *ckCanvas
		rn.lines = rn.lines[:0]
		for _, ln := range md.layout(rn.text, inner, markdown.Options{Max: quickLookMarkdownMax, Dark: quickLookDark(l)}) {
			c = c.reset(inner, 1, l.canvas)
			rn.lines = append(rn.lines, lead+ckRender(c, inner, ln))
		}
		rn.width, rn.key = width, key
	}
	hints = m.releaseNotesHints()
	rows, fitted := m.panelBody(len(rn.lines), 0, width, nil, hints)
	if len(rn.lines) > rows {
		rows, fitted = m.panelBody(len(rn.lines), 1, width, nil, hints)
	}
	return width, rn.lines, rows, max(len(rn.lines)-rows, 0), fitted
}

// ReleaseNotesScroll moves the notes by delta lines.
func (m *OS) ReleaseNotesScroll(delta int) {
	_, _, _, maxScroll, _ := m.releaseNotesLayout()
	m.relNotes.scroll = max(0, min(m.relNotes.scroll+delta, maxScroll))
}

// ReleaseNotesPage moves the notes by half a page, down when dir is positive.
func (m *OS) ReleaseNotesPage(dir int) {
	_, _, rows, _, _ := m.releaseNotesLayout()
	m.ReleaseNotesScroll(dir * max(rows/2, 1))
}

// ReleaseNotesTop jumps to the first line of the notes.
func (m *OS) ReleaseNotesTop() { m.relNotes.scroll = 0 }

// ReleaseNotesBottom jumps to the last line of the notes.
func (m *OS) ReleaseNotesBottom() {
	_, _, _, maxScroll, _ := m.releaseNotesLayout()
	m.relNotes.scroll = maxScroll
}

func (m *OS) renderReleaseNotes(layers []*lipgloss.Layer) []*lipgloss.Layer {
	if !m.relNotes.open {
		return layers
	}
	pal := m.overlayUI()
	bg := pal.Surface
	width, lines, rows, maxScroll, hints := m.releaseNotesLayout()
	rn := &m.relNotes
	rn.scroll = max(0, min(rn.scroll, maxScroll))
	body := make([]string, 0, rows+1)
	end := min(rn.scroll+rows, len(lines))
	body = append(body, lines[rn.scroll:end]...)
	for range rows - (end - rn.scroll) {
		body = append(body, overlay.Style(bg).Render(" "))
	}
	if maxScroll > 0 {
		body = append(body, overlay.Style(bg).Foreground(pal.FgMute).Italic(true).
			Render(fmt.Sprintf("  Lines %d to %d of %d", rn.scroll+1, end, len(lines))))
	}
	panel := overlay.Panel{
		Title: "What is new in tuios " + rn.version,
		Width: width,
		Body:  strings.Join(body, "\n"),
		Hints: hints,
	}
	content, geo := panel.Render(pal)
	return m.placeOverlayPanel(layers, overlayKindReleaseNotes, content, geo, nil)
}
