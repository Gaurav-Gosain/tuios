package app

import (
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/motion"
)

type attacher interface{ attach(m *Model) }

var motionLevels = []motion.Level{motion.Full, motion.Basic, motion.Off}

const (
	navPages = iota
	navThemes
	navDepths
	navMotion
)

func (m *Model) buildPalette() {
	m.pal = kit.Palette{ID: hit.Key("gallery.nav"), Placeholder: "Go to a page, or pick a theme",
		Groups: []string{"Pages", "Themes", "Colour depth", "Motion"}, Width: 64}
	m.palDo = m.palDo[:0]
	for i, p := range pages {
		icon := p.Icon
		if icon == 0 {
			icon = 0xf1b2
		}
		detail := "part"
		if p.App {
			detail = "app"
		}
		m.pal.Items = append(m.pal.Items, kit.PaletteItem{Icon: icon, Label: p.Title(), Group: navPages, Detail: detail})
		m.palDo = append(m.palDo, navAction{kind: navPages, i: i})
	}
	for i, t := range themes {
		m.pal.Items = append(m.pal.Items, kit.PaletteItem{Icon: 0xf1fc, Label: "Theme: " + t.Name, Group: navThemes})
		m.palDo = append(m.palDo, navAction{kind: navThemes, i: i})
	}
	for i, d := range Depths {
		m.pal.Items = append(m.pal.Items, kit.PaletteItem{Icon: 0xf53f, Label: "Colours: " + d.String(), Group: navDepths})
		m.palDo = append(m.palDo, navAction{kind: navDepths, i: i})
	}
	for i, l := range motionLevels {
		m.pal.Items = append(m.pal.Items, kit.PaletteItem{Icon: 0xf04b, Label: "Motion: " + l.String(), Group: navMotion})
		m.palDo = append(m.palDo, navAction{kind: navMotion, i: i})
	}
}

type navAction struct{ kind, i int }

func (m *Model) markPalette() {
	for i, a := range m.palDo {
		it := &m.pal.Items[i]
		switch a.kind {
		case navThemes:
			it.Toggle, it.On = true, a.i == m.theme
		case navDepths:
			it.Toggle, it.On = true, a.i == m.depth
		case navMotion:
			it.Toggle, it.On = true, motionLevels[a.i] == m.motion
		}
	}
}

func (m *Model) openPalette(now time.Time) {
	if !m.palBuilt {
		m.buildPalette()
		m.palBuilt = true
	}
	m.markPalette()
	m.pal.SetQuery("")
	m.pal.Open(now)
}

func (m *Model) navUpdate(ev ui.Event) bool {
	if !m.palBuilt || !m.pal.IsOpen() {
		return false
	}
	switch a := m.pal.Update(ev); a.Kind {
	case ui.Activate:
		m.pal.Close(m.last)
		if a.Index >= 0 && a.Index < len(m.palDo) {
			m.run(m.palDo[a.Index])
		}
	case ui.Dismiss:
		m.pal.Close(m.last)
	}
	return true
}

func (m *Model) run(a navAction) {
	switch a.kind {
	case navPages:
		m.Go(a.i)
	case navThemes:
		m.theme, m.themeSet = a.i, true
	case navDepths:
		m.depth = a.i
	case navMotion:
		m.motion = motionLevels[a.i]
	}
}

// Go shows page i.
func (m *Model) Go(i int) {
	if i >= 0 && i < len(pages) {
		m.page = i
	}
}

// GoName shows the page called name.
func (m *Model) GoName(name string) {
	for i, p := range pages {
		if p.Name == name {
			m.Go(i)
		}
	}
}

func (m *Model) drawPalette(f *ui.Frame) {
	m.pal.Draw(f, cell.Rect{X: 0, Y: 1, W: f.Buf.W, H: f.Buf.H - 1})
}
