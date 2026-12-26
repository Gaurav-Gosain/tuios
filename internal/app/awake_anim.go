package app

import (
	"image/color"
	"time"

	kcell "tuios.dev/cell"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/awakeart"
	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type awakeAnim struct {
	active bool
	start  time.Time
	at     time.Time
	art    *awakeart.Player
}

const (
	awakeAnimFPS      = 30
	awakeHold         = 700 * time.Millisecond
	awakeFadeLength   = 350 * time.Millisecond
	awakeFadeStart    = awakeart.Motion + awakeHold
	awakeAnimLength   = awakeFadeStart + awakeFadeLength
	awakeCaptionBusy  = "while a pane is busy"
	awakeCaptionAlway = "until you turn it off"
)

func (m *OS) awakeAnimAllowed() bool {
	if m.UserConfig != nil && !m.UserConfig.Awake.AnimationOn() {
		return false
	}
	return m.Settings.MotionAllows(config.MotionBasic)
}

func (m *OS) startAwakeAnim() {
	if !m.awakeAnimAllowed() {
		return
	}
	if m.GetRenderWidth() < awakeart.W+2 || m.GetRenderHeight() < awakeart.H+2 {
		return
	}
	now := time.Now()
	m.keepAwake.anim = awakeAnim{active: true, start: now, at: now, art: awakeart.New(m.awakeArtStyle())}
	m.renderSkipped = false
}

func (m *OS) awakeArtStyle() awakeart.Style {
	pal := m.surfaceUIPtr(surfaceDock)
	ansi := theme.GetANSIPalette()
	st := awakeart.Style{
		Card: pal.Surface, Text: pal.Fg, Dim: pal.FgDim, Glaze: pal.Accent,
		Colors16:  pal.Depth == chromekit.Depth16,
		Colors256: pal.Depth == chromekit.Depth256,
		ASCII:     m.Settings.UseASCIIOnly,
		Sub:       awakeCaptionBusy,
	}
	for i := range st.ANSI {
		st.ANSI[i] = ansi[i]
	}
	if m.keepAwake.known && m.keepAwake.p.Mode == config.KeepAwakeOn {
		st.Sub = awakeCaptionAlway
	}
	return st
}

func (m *OS) stopAwakeAnim() {
	if !m.keepAwake.anim.active {
		return
	}
	m.keepAwake.anim = awakeAnim{}
	m.MarkAllDirty()
	m.renderSkipped = false
}

// DismissAwakeAnim ends the coffee animation at once. Any key or click calls
// it, and the key or click still does what it does.
func (m *OS) DismissAwakeAnim() { m.stopAwakeAnim() }

// AwakeAnimActive reports whether the coffee animation plays.
func (m *OS) AwakeAnimActive() bool { return m.keepAwake.anim.active }

func (m *OS) awakeAnimEvery() time.Duration {
	interval := time.Second / awakeAnimFPS
	if fps := m.Settings.NormalFPS; fps > 0 && fps < awakeAnimFPS {
		interval = time.Second / time.Duration(fps)
	}
	return interval
}

func (m *OS) stepAwakeAnim(now time.Time) (bool, tea.Cmd) {
	a := &m.keepAwake.anim
	a.at = now
	if now.Sub(a.start) >= awakeAnimLength {
		m.stopAwakeAnim()
	}
	return true, nil
}

func (a *awakeAnim) draw(m *OS, canvas *frameCanvas) {
	if !a.active || a.art == nil {
		return
	}
	t := a.at.Sub(a.start)
	if t < 0 {
		return
	}
	pal := m.surfaceUIPtr(surfaceDock)
	cw, ch := awakeart.W, awakeart.H
	W, H := canvas.Width(), canvas.Height()
	x0, y0 := (W-cw)/2, (H-ch)/2
	if x0 < 0 || y0 < 0 {
		return
	}
	fade := 0.0
	if t > awakeFadeStart {
		fade = min(float64(t-awakeFadeStart)/float64(awakeFadeLength), 1)
	}
	truecolor := pal.Depth == chromekit.DepthTrueColor || pal.Depth == chromekit.Depth256
	if !truecolor && fade > 0.7 {
		return
	}
	faintAll := !truecolor && fade > 0
	under := func(x, y int) color.Color {
		if bg := canvas.styleOf(x, y).Bg; !bg.IsDefault() {
			if c := cellconv.ToColor(bg); c != nil {
				return c
			}
		}
		return pal.Canvas
	}
	cells := a.art.Frame(t)
	for y := range ch {
		row := canvas.Row(y0 + y)
		for x := range cw {
			c := cells[y*cw+x]
			fg, bg := c.Fg, c.Bg
			if bg == nil {
				bg = pal.Surface
			}
			if fade > 0 && truecolor {
				base := under(x0+x, y0+y)
				bg = chromekit.MixColors(bg, base, fade)
				if fg != nil {
					fg = chromekit.MixColors(fg, base, fade)
				}
			}
			st := kcell.Style{Bg: cellconv.Color(bg)}
			if fg != nil {
				st.Fg = cellconv.Color(fg)
			}
			if c.Bold {
				st.Attrs |= kcell.Bold
			}
			if faintAll {
				st.Attrs |= kcell.Faint
			}
			row[x0+x] = canvas.Tab.TextCell(c.Glyph, 1, canvas.Tab.Style(st))
		}
	}
}
