package app

import (
	"image/color"
	"math"
	"time"

	kcell "tuios.dev/cell"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type awakeAnim struct {
	active bool
	start  time.Time
	at     time.Time
}

const (
	awakeAnimFPS      = 30
	awakeOutlineIn    = 120 * time.Millisecond
	awakeFillStart    = 120 * time.Millisecond
	awakeFillEnd      = 820 * time.Millisecond
	awakeSteamStart   = 560 * time.Millisecond
	awakeFadeStart    = 1250 * time.Millisecond
	awakeAnimLength   = 1550 * time.Millisecond
	awakeSteamRise    = 700 * time.Millisecond
	awakeSteamEvery   = 55 * time.Millisecond
	awakeCupInner     = 9
	awakeCupRows      = 4
	awakeFillTop      = 3.0
	awakeSteamRows    = 3
	awakeCardPadX     = 4
	awakeCardPadY     = 1
	awakeCaption      = "Keep awake is on"
	awakeCaptionBusy  = "while a pane is busy"
	awakeCaptionAlway = "until you turn it off"
)

type awakeShape struct {
	wall, handleTop, handleSide, handleBottom string
	bottomLeft, bottom, bottomRight           string
	saucer                                    string
	fill                                      []string
	surface                                   string
	braille                                   bool
}

var awakeShapeUnicode = awakeShape{
	wall: "│", handleTop: "├──╮", handleSide: "│  │", handleBottom: "├──╯",
	bottomLeft: "╰", bottom: "─", bottomRight: "╯",
	saucer:  "━",
	fill:    []string{" ", "▁", "▂", "▃", "▄", "▅", "▆", "▇"},
	surface: "▔",
	braille: true,
}

var awakeShapeASCII = awakeShape{
	wall: "|", handleTop: "|--.", handleSide: "|  |", handleBottom: "|--'",
	bottomLeft: "'", bottom: "-", bottomRight: "'",
	saucer:  "=",
	fill:    []string{" ", " ", " ", " ", "_", "_", "_", "_"},
	surface: "~",
}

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
	w, h := awakeCardSize()
	if m.GetRenderWidth() < w+2 || m.GetRenderHeight() < h+2 {
		return
	}
	now := time.Now()
	m.keepAwake.anim = awakeAnim{active: true, start: now, at: now}
	m.renderSkipped = false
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

func awakeCardSize() (int, int) {
	art := awakeCupInner + 2 + 3
	w := max(art+2, len(awakeCaptionAlway)) + 2*awakeCardPadX
	h := awakeSteamRows + awakeCupRows + 1 + 1 + 1 + 2 + 2*awakeCardPadY
	return w, h
}

func easeOutCubic(t float64) float64 {
	t = min(max(t, 0), 1)
	u := 1 - t
	return 1 - u*u*u
}

type awakeInk struct {
	card, cup, coffee, crema, steam, text, dim color.Color
}

func (m *OS) awakeInks(pal chromekit.Palette) awakeInk {
	ansi := theme.GetANSIPalette()
	ink := awakeInk{
		card: pal.Surface, cup: pal.Fg, coffee: ansi[3], crema: ansi[11],
		steam: pal.FgDim, text: pal.Fg, dim: pal.FgDim,
	}
	switch pal.Depth {
	case chromekit.Depth16:
	case chromekit.Depth256:
		ink.coffee = color.RGBA{0x87, 0x5f, 0x00, 0xff} //tuios:allow-color a theme mix of yellow and red lands on a grey of the 256 palette
		ink.crema = color.RGBA{0xd7, 0xaf, 0x87, 0xff}  //tuios:allow-color the 256 palette brown that matches the coffee
	default:
		ink.coffee = chromekit.MixColors(chromekit.MixColors(ansi[3], ansi[1], 0.5), pal.Canvas, 0.45)
		ink.crema = chromekit.MixColors(chromekit.MixColors(ansi[11], ansi[1], 0.25), pal.Fg, 0.35)
	}
	return ink
}

func (a *awakeAnim) draw(m *OS, canvas *frameCanvas) {
	if !a.active {
		return
	}
	t := a.at.Sub(a.start)
	if t < 0 {
		return
	}
	pal := m.groundUI()
	ink := m.awakeInks(pal)
	shape := awakeShapeUnicode
	if m.Settings.UseASCIIOnly {
		shape = awakeShapeASCII
	}
	cw, ch := awakeCardSize()
	W, H := canvas.Width(), canvas.Height()
	x0, y0 := (W-cw)/2, (H-ch)/2
	if x0 < 0 || y0 < 0 {
		return
	}

	fade := 0.0
	if t > awakeFadeStart {
		fade = min(float64(t-awakeFadeStart)/float64(awakeAnimLength-awakeFadeStart), 1)
	}
	truecolor := pal.Depth == chromekit.DepthTrueColor || pal.Depth == chromekit.Depth256
	if !truecolor && fade > 0.7 {
		return
	}
	faintAll := !truecolor && fade > 0
	ground := make([]color.Color, cw*ch)
	for y := range ch {
		for x := range cw {
			ground[y*cw+x] = pal.Canvas
			if bg := canvas.styleOf(x0+x, y0+y).Bg; !bg.IsDefault() {
				if c := cellconv.ToColor(bg); c != nil {
					ground[y*cw+x] = c
				}
			}
		}
	}
	under := func(x, y int) color.Color {
		if x < x0 || y < y0 || x >= x0+cw || y >= y0+ch {
			return pal.Canvas
		}
		return ground[(y-y0)*cw+(x-x0)]
	}
	fadeTo := func(c color.Color, x, y int) color.Color {
		if !truecolor || fade == 0 || c == nil {
			return c
		}
		return chromekit.MixColors(c, under(x, y), fade)
	}
	put := func(x, y int, glyph string, fg, bg color.Color, attrs kcell.Attr) {
		if x < 0 || y < 0 || x >= W || y >= H {
			return
		}
		if bg == nil {
			bg = ink.card
		}
		st := kcell.Style{Fg: cellconv.Color(fadeTo(fg, x, y)), Bg: cellconv.Color(fadeTo(bg, x, y))}
		st.Attrs = attrs
		if faintAll {
			st.Attrs |= kcell.Faint
		}
		canvas.Row(y)[x] = canvas.Tab.TextCell(glyph, 1, canvas.Tab.Style(st))
	}
	text := func(x, y int, s string, fg color.Color, attrs kcell.Attr) {
		for i, r := range []rune(s) {
			put(x+i, y, string(r), fg, nil, attrs)
		}
	}

	for y := range ch {
		for x := range cw {
			put(x0+x, y0+y, " ", nil, ink.card, 0)
		}
	}

	artW := awakeCupInner + 2 + 3
	saucerW := artW + 2
	sx := x0 + (cw-saucerW)/2
	cx := sx + 1
	steamY := y0 + awakeCardPadY
	cupY := steamY + awakeSteamRows
	var outline kcell.Attr
	if t < awakeOutlineIn {
		outline = kcell.Faint
	}

	for r := range awakeCupRows {
		y := cupY + r
		put(cx, y, shape.wall, ink.cup, nil, outline)
		switch r {
		case 1:
			text(cx+awakeCupInner+1, y, shape.handleTop, ink.cup, outline)
		case 2:
			text(cx+awakeCupInner+1, y, shape.handleSide, ink.cup, outline)
		case 3:
			text(cx+awakeCupInner+1, y, shape.handleBottom, ink.cup, outline)
		default:
			put(cx+awakeCupInner+1, y, shape.wall, ink.cup, nil, outline)
		}
	}
	by := cupY + awakeCupRows
	put(cx, by, shape.bottomLeft, ink.cup, nil, outline)
	for i := 1; i <= awakeCupInner; i++ {
		put(cx+i, by, shape.bottom, ink.cup, nil, outline)
	}
	put(cx+awakeCupInner+1, by, shape.bottomRight, ink.cup, nil, outline)
	for i := range saucerW {
		put(sx+i, by+1, shape.saucer, ink.cup, nil, outline)
	}

	level := 0.0
	if t > awakeFillStart {
		level = awakeFillTop * easeOutCubic(float64(t-awakeFillStart)/float64(awakeFillEnd-awakeFillStart))
	}
	full := int(level)
	frac := level - float64(full)
	settled := level >= awakeFillTop-0.02
	for r := range full {
		y := cupY + awakeCupRows - 1 - r
		top := r == full-1 && settled
		for i := 1; i <= awakeCupInner; i++ {
			if top {
				put(cx+i, y, shape.surface, ink.crema, ink.coffee, 0)
				continue
			}
			put(cx+i, y, " ", nil, ink.coffee, 0)
		}
	}
	if full < awakeCupRows && frac > 0.02 && !settled {
		y := cupY + awakeCupRows - 1 - full
		g := shape.fill[min(int(frac*8), 7)]
		for i := 1; i <= awakeCupInner; i++ {
			if g == " " {
				continue
			}
			put(cx+i, y, g, ink.coffee, nil, 0)
		}
	}

	if t > awakeSteamStart {
		m.drawAwakeSteam(t-awakeSteamStart, shape.braille, cx, cupY, put, ink)
	}

	capY := by + 3
	sub := awakeCaptionBusy
	if m.keepAwake.known && m.keepAwake.p.Mode == config.KeepAwakeOn {
		sub = awakeCaptionAlway
	}
	text(x0+(cw-len(awakeCaption))/2, capY, awakeCaption, ink.text, kcell.Bold)
	text(x0+(cw-len(sub))/2, capY+1, sub, ink.dim, 0)
}

var awakeWisps = [...]struct {
	col   int
	phase float64
	delay time.Duration
}{{3, 0, 0}, {6, 2.4, 140 * time.Millisecond}}

var brailleBits = [2][4]rune{{0x01, 0x02, 0x04, 0x40}, {0x08, 0x10, 0x20, 0x80}}

func (m *OS) drawAwakeSteam(since time.Duration, braille bool, cx, cupY int,
	put func(x, y int, glyph string, fg, bg color.Color, attrs kcell.Attr), ink awakeInk) {
	type cellKey struct{ x, y int }
	dots := map[cellKey]rune{}
	high := map[cellKey]float64{}
	subRows := awakeSteamRows * 4
	for _, w := range awakeWisps {
		local := since - w.delay
		for emit := time.Duration(0); emit <= local; emit += awakeSteamEvery {
			age := local - emit
			if age >= awakeSteamRise {
				continue
			}
			h := float64(age) / float64(awakeSteamRise)
			sy := int(h * float64(subRows))
			if sy >= subRows {
				continue
			}
			sway := math.Sin(h*4.2+w.phase) * (0.6 + 1.4*h)
			sx := (cx+w.col)*2 + int(math.Round(sway))
			k := cellKey{sx >> 1, cupY - 1 - sy/4}
			if braille {
				dots[k] |= brailleBits[sx&1][3-sy%4]
			} else if _, seen := dots[k]; !seen {
				dots[k] = ')'
				if sway < 0 {
					dots[k] = '('
				}
			}
			high[k] = max(high[k], h)
		}
	}
	for k, bits := range dots {
		glyph := string(bits)
		if braille {
			glyph = string(0x2800 + bits)
		}
		var attrs kcell.Attr
		fg := ink.steam
		if high[k] > 0.66 {
			attrs = kcell.Faint
		}
		put(k.x, k.y, glyph, fg, nil, attrs)
	}
}
