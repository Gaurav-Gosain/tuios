package app

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const crashPanelWidth = 76

var crashHints = []overlay.Hint{
	{Key: "c", Label: "copy report"},
	{Key: "g", Label: "open an issue"},
	{Key: "esc", Label: "go back"},
}

var crashLead = []string{
	"tuios reached a state it does not expect.",
	"Your panes and your session are still running. Press esc to go back to them.",
	"Send the report and this gets fixed.",
}

// RenderCrashScreen draws the whole screen for a crash report.
//
// It returns a block width by height cells, ready to be handed straight to
// tea.View, because that is where it goes: View returns this instead of calling
// composeView, so nothing in the normal render path runs. A caller with no
// size yet gets a small block rather than nothing.
func RenderCrashScreen(report *CrashReport, notice string, width, height int) string {
	pal := theme.UIPtr()
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	panel := crashPanel(report, notice, width, height, pal)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, panel,
		lipgloss.WithWhitespaceStyle(lipgloss.NewStyle().Background(pal.Canvas)))
}

func crashPanel(report *CrashReport, notice string, width, height int, pal *chromekit.Palette) string {
	inner := max(overlay.FitWidth(crashPanelWidth, width), overlay.MinPanelWidth)
	boxed := kitpanel.Boxed(pal)
	body := max(height-kitpanel.Chrome(true, false, false, true, boxed), 1)
	p := kitpanel.Panel{Title: "tuios hit a bug", Width: inner, Body: body, Hints: crashHints, Boxed: boxed}
	content, _ := kitpanel.Render(p, pal, overlay.UseNerdFonts(), crashBody(report, notice, inner, body, pal))
	return content
}

func crashBody(report *CrashReport, notice string, width, rows int, pal *chromekit.Palette) []string {
	bg := pal.Surface

	var lines []string
	add := func(s string) {
		if len(lines) < rows {
			lines = append(lines, s)
		}
	}

	for _, s := range crashLead {
		for _, w := range wrapPlain(s, width) {
			add(overlay.Text(bg, pal.FgDim, w))
		}
	}
	add(overlay.PlainText(bg, " "))

	if report == nil {
		add(overlay.BoldText(bg, pal.Warn, true, "No report was captured."))
		return padCrashBody(lines, rows, bg)
	}

	for _, w := range wrapPlain(report.Panic, width) {
		add(overlay.BoldText(bg, pal.Warn, true, overlay.Truncate(w, width)))
	}
	add(overlay.PlainText(bg, " "))

	labelW := 0
	for _, f := range report.Facts {
		labelW = max(labelW, lipgloss.Width(f.Label))
	}
	labelW = min(labelW, max(width/3, 1))
	room := rows - len(lines)
	if notice != "" {
		room--
	}
	shown := report.Facts
	if len(shown) > room {
		shown = shown[:max(room-1, 0)]
	}
	for _, f := range shown {
		l := overlay.Truncate(f.Label, labelW)
		l += strings.Repeat(" ", max(labelW-lipgloss.Width(l), 0))
		v := overlay.Truncate(f.Value, max(width-labelW-2, 1))
		add(overlay.Text(bg, pal.FgMute, l+"  ") + overlay.Text(bg, pal.Fg, v))
	}
	if dropped := len(report.Facts) - len(shown); dropped > 0 {
		add(overlay.Text(bg, pal.FgMute, overlay.Truncate(
			strconv.Itoa(dropped)+" more details. Press c to copy the whole report.", width)))
	}

	if notice != "" {
		add(overlay.Text(bg, pal.Success, overlay.Truncate(notice, width)))
	}

	remaining := rows - len(lines)
	if remaining > 4 {
		add(overlay.PlainText(bg, " "))
		add(overlay.Rule(width, bg, pal))
		trace, dropped := clipStack(report.Stack, rows-len(lines)-1)
		for t := range strings.SplitSeq(trace, "\n") {
			add(overlay.Text(bg, pal.FgMute, overlay.Truncate(strings.ReplaceAll(t, "\t", "  "), width)))
		}
		if dropped > 0 {
			add(overlay.Text(bg, pal.FgMute, overlay.Truncate(
				strconv.Itoa(dropped)+" more lines. Press c to copy the whole report.", width)))
		}
	} else if report.LogPath != "" {
		add(overlay.Text(bg, pal.FgMute, overlay.Truncate("Crash log: "+report.LogPath, width)))
	}

	return padCrashBody(lines, rows, bg)
}

func padCrashBody(lines []string, rows int, bg color.Color) []string {
	blank := overlay.PlainText(bg, " ")
	for len(lines) < rows {
		lines = append(lines, blank)
	}
	if len(lines) > rows {
		lines = lines[:rows]
	}
	return lines
}
