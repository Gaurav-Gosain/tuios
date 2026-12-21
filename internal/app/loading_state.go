package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

type loadingShownMsg struct{}

func (m *OS) loadingFrameCmd() tea.Cmd {
	var now, due time.Time
	consider := func(loading bool, since time.Time) {
		if !loading || since.IsZero() {
			return
		}
		if now.IsZero() {
			now = time.Now()
		}
		at := since.Add(overlay.LoadingDelay)
		if at.After(now) && at.After(m.loadingFrameAt) && (due.IsZero() || at.Before(due)) {
			due = at
		}
	}
	consider(m.ShowAgentMail && m.AgentMail.Loading, m.AgentMail.LoadingSince)
	if p := m.Inbox.Peek; p != nil {
		consider(p.Loading, p.LoadingSince)
	}
	consider(m.review.loading, m.review.loadingSince)
	consider(m.ShowLauncher && len(m.LauncherItems) == 0, m.LauncherOpenedAt)
	if due.IsZero() {
		return nil
	}
	m.loadingFrameAt = due
	return tea.Tick(due.Sub(now), func(time.Time) tea.Msg { return loadingShownMsg{} })
}

func (m *OS) emptyPanel(kind, title string, preferredWidth, rows int, message string, detail []string, hint overlay.Hint, hints []overlay.Hint) (string, overlay.Geometry, []overlayRowHit) {
	pal := m.overlayUI()
	width := m.panelWidth(preferredWidth)
	var wrapped []string
	for _, d := range detail {
		wrapped = append(wrapped, wrapPlain(d, max(width-4, 1))...)
	}
	rows, hints = m.kitPanelRows(max(rows, len(wrapped)+4), 0, true, false, false, m.listHints(hints))
	p := kitpanel.Panel{Title: title, Width: width, Body: rows, Hints: hints, Boxed: kitpanel.Boxed(pal)}
	content, geo := m.drawKitPanel(kind, p, pal, func(f *ui.Frame, r kcell.Rect) {
		y := r.Y + max(0, (r.H-len(wrapped)-3)/2)
		center := func(w int) int { return r.X + max(0, (r.W-w)/2) }
		f.TextCut(center(min(ui.Width(message), r.W)), y, message, f.Style(ui.TextStrong, 0), r.W)
		for i, d := range wrapped {
			f.TextCut(center(min(ui.Width(d), r.W)), y+1+i, d, f.Style(ui.TextMuted, 0), r.W)
		}
		h := kit.Hint{Key: overlay.HintKey(hint.Key), Label: hint.Label}
		look := kit.HintLookOf(f)
		kit.DrawHintAs(f, center(kit.HintWidthAs(h, look)), y+2+len(wrapped), h, look)
	})
	return content, geo, nil
}
