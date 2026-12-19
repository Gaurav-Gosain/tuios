//go:build !js

package app

import (
	"os"
	"path/filepath"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/projectnotice"
	"github.com/Gaurav-Gosain/tuios/internal/tape/trust"
	kcell "tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
)

const (
	overlayKindProjectNotice = "projectnotice"
	projectNoticeWidth       = 60
	projectNoticeMaxRows     = 12
)

type projectNoticeState struct {
	open    bool
	title   string
	md      kit.Markdown
	measure *ui.Frame
	rect    overlay.Rect
}

func (m *OS) projectNoticeOnStart(local bool) {
	if !local {
		return
	}
	if dir, err := os.Getwd(); err == nil {
		m.checkProjectNotice(dir)
	}
}

func (m *OS) checkProjectNotice(dir string) {
	p, ok := projectnotice.Find(dir)
	if !ok {
		return
	}
	store := m.ensureTapeTrust()
	if store == nil {
		return
	}
	n := projectnotice.Check(store, p)
	switch n.Status {
	case trust.StatusTrusted:
		if n.Body == "" {
			return
		}
		if n.Show != projectnotice.ShowAlways && m.noticeSeen(n.Key()) {
			return
		}
		m.markNoticeSeen(n.Key())
		title := n.Title
		if title == "" {
			title = "Notice for " + filepath.Base(n.Root)
		}
		m.projectNotice = projectNoticeState{open: true, title: title, md: kit.Markdown{Source: n.Body}}
	case trust.StatusUntrusted:
		key := "hint\x00" + n.Key()
		if m.noticeSeen(key) {
			return
		}
		m.markNoticeSeen(key)
		m.ShowNotification("This project has a notice. To show it, run 'tuios notice trust' in "+filepath.Base(n.Root)+".", "info", 2*m.Settings.NotificationDuration)
	}
}

func (m *OS) noticeSeen(key string) bool { return m.noticesSeen[key] }

func (m *OS) markNoticeSeen(key string) {
	if m.noticesSeen == nil {
		m.noticesSeen = map[string]bool{}
	}
	m.noticesSeen[key] = true
	m.saveSidebarState()
}

// ProjectNoticeOpen reports whether the project notice card is up.
func (m *OS) ProjectNoticeOpen() bool { return m.projectNotice.open }

// CloseProjectNotice takes the project notice card off the screen.
func (m *OS) CloseProjectNotice() { m.projectNotice = projectNoticeState{} }

// ProjectNoticeEsc closes the card on esc. It takes esc only while no other
// overlay is open, so esc still closes the top overlay first.
func (m *OS) ProjectNoticeEsc() bool {
	if !m.projectNotice.open || m.AnyOverlayOpen() {
		return false
	}
	m.CloseProjectNotice()
	return true
}

// ProjectNoticeClick closes the card on a click inside it.
func (m *OS) ProjectNoticeClick(x, y int) bool {
	r := m.projectNotice.rect
	if !m.projectNotice.open || x < r.X0 || x >= r.X1 || y < r.Y0 || y >= r.Y1 {
		return false
	}
	m.CloseProjectNotice()
	return true
}

func (m *OS) renderProjectNotice(layers []*lipgloss.Layer) []*lipgloss.Layer {
	pn := &m.projectNotice
	pn.rect = overlay.Rect{}
	if !pn.open {
		return layers
	}
	rw := m.GetRenderWidth()
	res := m.viewReserve()
	cardW := min(projectNoticeWidth, rw-res.Left-res.Right-4)
	if cardW < 28 {
		return layers
	}
	pal := m.overlayUI()
	inner := cardW - 4
	if pn.measure == nil {
		pn.measure = ui.NewFrame(inner, 1, kitlook.Theme(pal))
	}
	pn.measure.Glyph = kitlook.Glyphs(!m.Settings.NerdFontsOff())
	rows := min(pn.md.Height(pn.measure, inner-1), projectNoticeMaxRows)
	p := kitpanel.Panel{
		Title: pn.title,
		Width: inner,
		Body:  max(rows, 1),
		Hints: []overlay.Hint{{Key: "esc", Label: "close"}},
		Boxed: kitpanel.Boxed(pal),
	}
	content, _ := m.drawKitPanel(overlayKindProjectNotice, p, pal, func(f *ui.Frame, r kcell.Rect) {
		pn.md.Draw(f, r)
	})
	w, h := p.Size()
	x := max(rw-res.Right-w-2, res.Left)
	y := res.Top + 1
	pn.rect = overlay.Rect{X0: x, Y0: y, X1: x + w, Y1: y + h}
	return append(layers, lipgloss.NewLayer(content).X(x).Y(y).Z(config.ZIndexOverlayBase-1).ID(overlayKindProjectNotice))
}
