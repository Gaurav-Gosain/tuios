package app

import (
	"image/color"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/charmbracelet/x/ansi"
)

type answerRow struct {
	line string
	idx  int
	on   bool
}

func answerHints(esc string) []overlay.Hint {
	return []overlay.Hint{{Key: overlay.EnterKey(), Label: "choose"}, {Key: "esc", Label: esc}}
}

func answerRows(labels []string, cursor, destructive, width int, pal chromekit.Palette) []answerRow {
	rows := make([]answerRow, len(labels))
	for i, l := range labels {
		rows[i] = answerRow{line: dialogAnswerRow(l, i == cursor, i == destructive, width, pal), idx: i, on: i == cursor}
	}
	return rows
}

const answerDialogFrame = 3

func withoutEmptyLines(text []string) []string {
	return slices.DeleteFunc(slices.Clone(text), func(l string) bool { return strings.TrimSpace(ansi.Strip(l)) == "" })
}

func fitDialogText(text []string, room, width int, pal chromekit.Palette) []string {
	if room <= 0 || len(text) <= room {
		return text
	}
	text = withoutEmptyLines(text)
	if len(text) > room {
		text = append(text[:room-1], dialogBodyLine("Make the terminal larger to see all.", width, pal.Warn, pal.Canvas))
	}
	return text
}

func (m *OS) renderAnswerDialog(d overlay.Dialog, text []string, rows []answerRow, pal chromekit.Palette) (string, overlay.Geometry, []overlayRowHit) {
	bg := pal.Canvas
	text = fitDialogText(text, m.GetRenderHeight()-answerDialogFrame-len(rows), d.Width, pal)
	body := append(slices.Clone(text), chromekit.Fill(overlay.Style(bg).Render(" ")+overlay.DashRule(max(d.Width-2, 0), bg, pal), d.Width, bg))
	top := len(body)
	for _, r := range rows {
		body = append(body, r.line)
	}
	d.Body, d.Room = strings.Join(body, "\n"), m.askPanelRoom()
	content, geo := d.Render(pal)
	hits := make([]overlayRowHit, 0, len(rows))
	for i, r := range rows {
		if r.idx < 0 {
			continue
		}
		y := geo.BodyY + top + i
		hits = append(hits, overlayRowHit{Rect: overlay.Rect{X0: 0, Y0: y, X1: geo.Width, Y1: y + 1}, Idx: r.idx, Focus: r.on})
	}
	return content, geo, hits
}

func dialogAnswerRow(label string, cursor, destructive bool, width int, pal chromekit.Palette) string {
	ink := pal.FgDim
	switch {
	case destructive && cursor:
		ink = pal.Warn
	case destructive:
		ink = pal.FgMute
	case cursor:
		ink = pal.Fg
	}
	return dialogAnswerLine(label, "", ink, cursor, width, pal)
}

func dialogAnswerLine(label, key string, ink color.Color, cursor bool, width int, pal chromekit.Palette) string {
	if pal.Wait {
		ink, cursor = pal.FgMute, false
	}
	st := chromekit.RowState{Cursor: cursor, Focused: true}
	bg := pal.Ground(st, pal.Canvas)
	bar, sigil := " ", " "
	if cursor {
		bar, sigil = answerBar(), chromekit.SigilMark()
	}
	mark := overlay.Style(bg).Foreground(pal.AccentBright).Bold(true)
	row := mark.Render(bar) + mark.Render(sigil) + overlay.Style(bg).Render(" ") +
		overlay.Style(bg).Foreground(ink).Bold(cursor).Render(overlay.Truncate(label, max(width-4, 1)))
	if gap := width - 1 - ansi.StringWidth(row) - ansi.StringWidth(key); key != "" && gap > 0 {
		row += overlay.Style(bg).Render(strings.Repeat(" ", gap)) + overlay.Style(bg).Foreground(pal.FgMute).Render(key)
	}
	return pal.Row(row, width, st, pal.Canvas)
}

func answerBar() string {
	if chromekit.UseASCII() {
		return "|"
	}
	return "▎"
}
