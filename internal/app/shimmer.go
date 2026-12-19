package app

import (
	"math"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const (
	shimmerSweep   = 2 * time.Second
	shimmerPadding = 10
	shimmerBand    = 5.0
	shimmerPeak    = 70
)

var shimmerEpoch = time.Now()

type shimmerSpan struct {
	y, x0, x1 int
}

func (m *OS) shimmerActive() bool {
	return len(m.motion.rail) > 0 && !m.screensaver.active &&
		m.Settings.MotionOn(config.AspectSidebar) && m.HostLooking()
}

func shimmerIntensity(i, n int, since time.Duration) float64 {
	period := float64(n + 2*shimmerPadding)
	pos := float64(since%shimmerSweep) / float64(shimmerSweep) * period
	d := math.Abs(float64(i+shimmerPadding) - pos)
	if d > shimmerBand {
		return 0
	}
	return 0.5 * (1 + math.Cos(math.Pi*d/shimmerBand))
}

func (m *OS) applyShimmer(canvas *frameCanvas, now time.Time) {
	if !m.shimmerActive() {
		return
	}
	since := now.Sub(shimmerEpoch)
	truecolor := theme.Depth() == chromekit.DepthTrueColor
	s := &m.motion.shimmer
	if truecolor {
		s.setToward(theme.ShimmerInk())
		s.syncLevels(shimmerPeak)
	}
	const maxLevel = config.SpotlightLevels - 1
	area := canvas.Bounds()
	m.motion.shimmerFaint.at(canvas.Tab, 0)
	m.motion.shimmerBold.at(canvas.Tab, 0)
	for _, sp := range m.motion.rail {
		if sp.y < area.Min.Y || sp.y >= area.Max.Y {
			continue
		}
		line := canvas.Row(sp.y)
		x0, x1 := max(sp.x0, area.Min.X), min(sp.x1, area.Max.X)
		n := sp.x1 - sp.x0
		for x := x0; x < x1; x++ {
			c := &line[x]
			if c.Width == 0 {
				continue
			}
			t := shimmerIntensity(x-sp.x0, n, since)
			if !truecolor {
				switch {
				case t < 0.2:
					c.Style = m.motion.shimmerFaint.id(c.Style, func(st *kcell.Style) { st.Attrs |= kcell.Faint })
				case t >= 0.6:
					c.Style = m.motion.shimmerBold.id(c.Style, func(st *kcell.Style) { st.Attrs |= kcell.Bold })
				}
				continue
			}
			level := uint8(math.Round(t * maxLevel))
			if level == 0 {
				continue
			}
			lm := &s.maps[level]
			lm.at(canvas.Tab, s.key())
			c.Style = lm.id(c.Style, func(st *kcell.Style) {
				fg := cellconv.ToColor(st.Fg)
				if isNilColor(fg) || !s.dimmable(fg) {
					return
				}
				st.Fg = cellconv.Color(s.blendCached(fg, level, s.levels[level]))
			})
		}
	}
}
