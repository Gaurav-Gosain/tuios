package app

import (
	"encoding/json"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	kcell "tuios.dev/cell"

	tea "charm.land/bubbletea/v2"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func spotlightTestCanvas(t testing.TB, w, h int) *frameCanvas {
	t.Helper()
	canvas := newTestCanvas(w, h)
	fg := color.RGBA{R: 200, G: 200, B: 200, A: 0xFF}
	bg := color.RGBA{R: 40, G: 40, B: 60, A: 0xFF}
	const word = "hello world "
	for y := range h {
		for x := range w {
			cell := uv.Cell{
				Content: string(word[x%len(word)]),
				Width:   1,
				Style:   uv.Style{Fg: fg, Bg: bg},
			}
			setTestCell(canvas, x, y, &cell)
		}
	}
	return canvas
}

func newSpotlightTestState() *spotlightState { return &spotlightState{} }

func spotlightRestore(canvas *frameCanvas, fg, bg color.Color) {
	id := canvas.Tab.Style(kcell.Style{Fg: cellconv.Color(fg), Bg: cellconv.Color(bg)})
	for i := range canvas.Cells {
		canvas.Cells[i].Style = id
	}
}

// TestSpotlightAllocatesNothing is the regression this feature would otherwise
// grow back. The naive spelling allocates about 16,000 times per frame, once
// per cell, and no test that only reads colours would ever notice.
//
// The canvas is restored between runs rather than dimmed again over its own
// output: the pass edits in place, so applying it twice carries each colour a
// step further and mints colours the cache has not seen. A real frame is
// composed fresh each time and carries the palette it carried last frame, which
// is what restoring reproduces.
//
// Three screens take different paths through the pass: a themed one, a
// themeless one mixing colours the pass can scale with ones it cannot (the
// blend cache must still serve the first kind), and one where nothing
// resolves and every cell goes to SGR 2.
func TestSpotlightAllocatesNothing(t *testing.T) {
	skipAllocCountsUnderRace(t)
	var fg color.Color = color.RGBA{R: 200, G: 200, B: 200, A: 0xFF}
	var bg color.Color = color.RGBA{R: 40, G: 40, B: 60, A: 0xFF}
	var cube color.Color = ansi.IndexedColor(214)
	var basic color.Color = ansi.BasicColor(2)
	inks := []color.Color{fg, cube, basic, nil}

	for _, tc := range []struct {
		name    string
		theme   string
		canvas  func(t testing.TB, w, h int) *frameCanvas
		restore func(canvas *frameCanvas)
	}{
		{"themed", "catppuccin_mocha", spotlightTestCanvas,
			func(c *frameCanvas) { spotlightRestore(c, fg, bg) }},
		{"mixed", "", spotlightMixedCanvas,
			func(c *frameCanvas) { spotlightRestoreMixed(c, inks) }},
		{"faint", "", spotlightTestCanvas,
			func(c *frameCanvas) { spotlightRestore(c, basic, nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withTheme(t, tc.theme)
			canvas := tc.canvas(t, realCols, realRows)
			tc.restore(canvas)
			s := newSpotlightTestState()

			if base := leastAllocsPerRun(func() { tc.restore(canvas) }); base != 0 {
				t.Fatalf("restoring the canvas allocates %.0f times; the measurement below would not be the pass's", base)
			}

			frame := func() {
				s.apply(canvas, realCols/2, realRows/2, 10, 60, true, [2]spotlightSpan{})
				tc.restore(canvas)
			}
			if allocs := leastAllocsPerRun(frame); allocs != 0 {
				t.Errorf("the pass allocated %.0f times per frame; it must allocate none", allocs)
			}
		})
	}
}

func leastAllocsPerRun(f func()) float64 {
	allocs := testing.AllocsPerRun(20, f)
	for range 2 {
		allocs = min(allocs, testing.AllocsPerRun(20, f))
	}
	return allocs
}

func spotlightMixedCanvas(t testing.TB, w, h int) *frameCanvas {
	t.Helper()
	canvas := newTestCanvas(w, h)
	var rgba color.Color = color.RGBA{R: 200, G: 200, B: 200, A: 0xFF}
	var cube color.Color = ansi.IndexedColor(214)
	var basic color.Color = ansi.BasicColor(2)
	inks := []color.Color{rgba, cube, basic, nil}
	const word = "hello world "
	for y := range h {
		for x := range w {
			cell := uv.Cell{
				Content: string(word[x%len(word)]),
				Width:   1,
				Style:   uv.Style{Fg: inks[(x/8+y)%len(inks)]},
			}
			setTestCell(canvas, x, y, &cell)
		}
	}
	return canvas
}

func spotlightRestoreMixed(canvas *frameCanvas, inks []color.Color) {
	var ids [8]uint16
	for i := range min(len(inks), len(ids)) {
		ids[i] = canvas.Tab.Style(kcell.Style{Fg: cellconv.Color(inks[i])})
	}
	for y := range canvas.H {
		row := canvas.Row(y)
		for x := range row {
			row[x].Style = ids[(x/8+y)%len(inks)]
		}
	}
}

func mouseBeamOS(t *testing.T) *OS {
	t.Helper()
	win := newTestWindow(t, "spotlight-motion", 40, 10)
	m := newTestOS(win)
	m.Width, m.Height = 90, 30
	m.UserConfig = config.DefaultConfig()
	m.UserConfig.Spotlight.Follow = config.SpotlightFollowMouse
	m.Settings.NormalFPS = config.DefaultSettings().NormalFPS
	m.spotlight.on = true
	withSpyInputHandler(t)
	return m
}

// TestSpotlightMouseMotionIsThrottled. A pointer emits one motion event per
// cell it crosses, and with the beam anchored to it every one of those events
// makes the frame differ from the last, so every one of them turns into a
// compose and a flush. The drag throttle is what caps that at the frame rate.
func TestSpotlightMouseMotionIsThrottled(t *testing.T) {
	m := mouseBeamOS(t)

	next, _ := m.Update(tea.MouseMotionMsg{X: 10, Y: 5})
	m = next.(*OS)
	if !m.renderSkipped || !m.motionSettle.inflight {
		t.Fatal("the first move composed at once; it must wait for the reports queued behind it")
	}
	first := motionSettleMsg{gen: m.motionSettle.gen}
	next, _ = m.Update(tea.MouseMotionMsg{X: 10, Y: 6})
	m = next.(*OS)
	next, _ = m.Update(first)
	m = next.(*OS)
	if !m.renderSkipped || !m.motionSettle.inflight {
		t.Fatal("a move queued behind the first was drawn twice; the settle must wait for the newest move")
	}
	next, _ = m.Update(motionSettleMsg{gen: m.motionSettle.gen})
	m = next.(*OS)
	if m.renderSkipped {
		t.Fatal("the settle of the newest move did not draw it")
	}
	m.View()
	next, _ = m.Update(tea.MouseMotionMsg{X: 11, Y: 5})
	m = next.(*OS)
	if !m.renderSkipped {
		t.Error("a second move inside one frame budget was drawn; the throttle is not on")
	}
	if !m.pointerMotionPending {
		t.Error("the skipped move was not recorded, so nothing will flush it")
	}
}

// TestSpotlightOffLeavesTheIdleTickAlone states the same property as the
// benchmark does, in a form that names the number.
func TestSpotlightOffLeavesTheIdleTickAlone(t *testing.T) {
	m := idleOS(t, 3)
	for range 5 {
		m.Update(TickerMsg(time.Now()))
	}
	_, work0, render0 := m.TickStats()

	m.spotlight.on = true
	for range 50 {
		m.Update(TickerMsg(time.Now()))
	}

	_, work, render := m.TickStats()
	if work != work0 || render != render0 {
		t.Errorf("turning the beam on cost %d work and %d renders over 50 idle ticks; both must be 0",
			work-work0, render-render0)
	}
}

// BenchmarkSpotlightApply measures the pass on its own, over the canvas a
// nine-pane 207x55 frame composes to.
func BenchmarkSpotlightApply(b *testing.B) {
	prev := theme.CurrentThemeID()
	_ = theme.Initialize("catppuccin_mocha")
	b.Cleanup(func() { _ = theme.Initialize(prev) })

	canvas := spotlightTestCanvas(b, realCols, realRows)
	s := newSpotlightTestState()
	cx, cy := realCols/2, realRows/2
	for range 64 {
		s.apply(canvas, cx, cy, 10, 60, true, [2]spotlightSpan{})
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		s.apply(canvas, cx, cy, 10, 60, true, [2]spotlightSpan{})
	}
}

// BenchmarkSpotlightCanvas is the pair to read the pass's cost off: the
// existing one-dirty compositor benchmark, run with and without the pass in the
// same invocation so the difference is taken under one load. It mirrors
// BenchmarkCompositorGetCanvas/windows-9/one-dirty exactly, plus the pass.
func BenchmarkSpotlightCanvas(b *testing.B) {
	prev := theme.CurrentThemeID()
	_ = theme.Initialize("catppuccin_mocha")
	b.Cleanup(func() { _ = theme.Initialize(prev) })

	for _, on := range []bool{false, true} {
		name := "one-dirty/beam-off"
		if on {
			name = "one-dirty/beam-on"
		}
		b.Run(name, func(b *testing.B) {
			m := benchOS(b, 9)
			m.UserConfig = config.DefaultConfig()
			m.spotlight.on = on
			for _, w := range m.Windows {
				w.MarkContentDirty()
			}
			canvas := m.GetCanvas(false)
			if on {
				m.applySpotlight(canvas)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				m.Windows[0].MarkContentDirty()
				canvas := m.GetCanvas(false)
				if on {
					m.applySpotlight(canvas)
				}
			}
		})
	}
}

// BenchmarkSpotlightFrame measures a whole nine-pane frame with and without the
// pass, which is the number a user pays.
func BenchmarkSpotlightFrame(b *testing.B) {
	prev := theme.CurrentThemeID()
	_ = theme.Initialize("catppuccin_mocha")
	b.Cleanup(func() { _ = theme.Initialize(prev) })

	for _, on := range []bool{false, true} {
		name := "off"
		if on {
			name = "on"
		}
		b.Run(name, func(b *testing.B) {
			m := benchOS(b, 9)
			m.UserConfig = config.DefaultConfig()
			m.spotlight.on = on
			m.composeView()
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				m.Windows[0].MarkContentDirty()
				_ = string(m.composeView())
			}
		})
	}
}

func cellStyleAt(canvas *frameCanvas, x, y int) uv.Style {
	return canvas.CellAt(x, y).Style
}

// TestSpotlightDoesNotSplitStyleRuns states the same property in the unit that
// matters, which is bytes on the wire. A pass that dimmed only the glyphs would
// double the escape sequences in the rendered frame.
func TestSpotlightDoesNotSplitStyleRuns(t *testing.T) {
	for _, themeID := range []string{"catppuccin_mocha", ""} {
		name := themeID
		if name == "" {
			name = "no theme"
		}
		t.Run(name, func(t *testing.T) {
			withTheme(t, themeID)
			canvas := spotlightMixedCanvas(t, 80, 24)
			plainSGR := strings.Count(canvas.Render(), "\x1b[")

			newSpotlightTestState().apply(canvas, 40, 12, 8, 60, true, [2]spotlightSpan{})
			dimmedSGR := strings.Count(canvas.Render(), "\x1b[")

			if limit := plainSGR + 8*canvas.Height(); dimmedSGR > limit {
				t.Errorf("the pass produced %d escape sequences against %d before it (limit %d); "+
					"the style runs were split", dimmedSGR, plainSGR, limit)
			}
		})
	}
}

// TestSpotlightLeavesWideGlyphPlaceholdersAlone. A cell of width two is stored
// with a zero cell after it, which the renderer skips. Writing a style to that
// placeholder makes it render as a cell of its own, which puts a phantom column
// after every wide character on the screen.
func TestSpotlightLeavesWideGlyphPlaceholdersAlone(t *testing.T) {
	for _, themeID := range []string{"catppuccin_mocha", ""} {
		name := "themed"
		if themeID == "" {
			name = "faint"
		}
		t.Run(name, func(t *testing.T) {
			withTheme(t, themeID)
			canvas := newTestCanvas(20, 3)
			wide := uv.Cell{
				Content: "世",
				Width:   2,
				Style:   uv.Style{Fg: color.RGBA{R: 200, G: 200, B: 200, A: 0xFF}},
			}
			setTestCell(canvas, 10, 1, &wide)

			newSpotlightTestState().apply(canvas, 0, 0, 2, 60, true, [2]spotlightSpan{})

			if placeholder := canvas.Row(1)[11]; placeholder.Width != 0 || placeholder.Rune != 0 {
				t.Errorf("the placeholder after a wide glyph was written to: %+v", placeholder)
			}
		})
	}
}

func spotlightBrightness(t *testing.T, c color.Color) float64 {
	t.Helper()
	if isNilColor(c) {
		t.Fatal("no colour to measure")
	}
	r, g, b, _ := c.RGBA()
	return float64(r>>8+g>>8+b>>8) / (3 * 255)
}

// TestSpotlightDimsALightThemeDownwards is the half a dark theme cannot show.
//
// Carrying a colour toward the theme's ground does not merely fail on a light
// theme, it runs backwards: the ground is bright there, so at dim 95 the text
// went from (76,79,105) to (230,232,238) and the screen washed out rather than
// going quiet. Both inks have to end up carrying less light than they started
// with, on every theme.
func TestSpotlightDimsALightThemeDownwards(t *testing.T) {
	withTheme(t, "catppuccin_latte")
	canvas := newTestCanvas(80, 24)
	setTestCell(canvas, 2, 2, &uv.Cell{Content: "x", Width: 1})

	newSpotlightTestState().apply(canvas, 40, 12, 8, config.SpotlightDefaultDim, false, [2]spotlightSpan{})

	style := cellStyleAt(canvas, 2, 2)
	if got, want := spotlightBrightness(t, style.Fg), spotlightBrightness(t, theme.TerminalFg()); got >= want {
		t.Errorf("the foreground outside the beam went from %.2f to %.2f; the beam brightened it", want, got)
	}
	if got, want := spotlightBrightness(t, style.Bg), spotlightBrightness(t, theme.TerminalBg()); got >= want {
		t.Errorf("the background outside the beam went from %.2f to %.2f; the beam brightened it", want, got)
	}
}

// TestSpotlightDisqualifiesTheFullscreenFastPath. A lone fullscreen pane skips
// the compositor, and there is then no canvas for the pass to run over. The
// keycast overlay disqualifies the fast path for the same reason.
func TestSpotlightDisqualifiesTheFullscreenFastPath(t *testing.T) {
	win := newTestWindow(t, "spotlight-fast", 80, 24)
	m := newTestOS(win)
	m.Width, m.Height = 80, 26
	win.X, win.Y = 0, m.GetTopMargin()
	win.Width, win.Height = m.GetRenderWidth(), m.GetUsableHeight()

	if _, ok := m.fullscreenFastWindow(); !ok {
		t.Fatal("the geometry is not on the fast path, so this proves nothing")
	}
	m.spotlight.on = true
	if _, ok := m.fullscreenFastWindow(); ok {
		t.Error("the fast path stayed eligible with the spotlight on, so the beam would not be drawn")
	}
}

// TestSpotlightYieldsToTheScreensaver. The saver owns the whole screen while it
// runs, so the two must never draw in one frame.
func TestSpotlightYieldsToTheScreensaver(t *testing.T) {
	withTheme(t, "catppuccin_mocha")
	win := newTestWindow(t, "spotlight-saver", 60, 12)
	win.WriteOutput([]byte("\x1b[38;2;200;200;200;48;2;40;40;60mhello world\x1b[0m\r\n"))
	win.MarkContentDirty()
	m := newTestOS(win)
	m.Width, m.Height = 90, 30
	m.spotlight.on = true

	m.screensaver.active = true
	quiet := string(m.composeView())
	m.MarkAllDirty()
	m.screensaver.active = false
	m.spotlight = spotlightState{on: true}
	lit := string(m.composeView())

	if quiet == lit {
		t.Error("the frame was the same with the saver running and with it off; the pass did not yield")
	}
}

// TestSpotlightStandsAMouseBeamOnTheCursor. The beam follows the mouse by
// default, and a pointer that has not moved since the client started has never
// reported a position. The cursor stands in until it does.
//
// The stand-in has to be recomputed every frame, not latched. The first frame
// is composed before the client knows its size, so a latched one would put the
// beam in the top left corner and leave it there for the whole session on any
// client nobody touches with a mouse. A real frame is what found that.
//
// It is a stand-in and not a mix: the first pointer move latches the anchor and
// nothing reads the cursor after that.
func TestSpotlightStandsAMouseBeamOnTheCursor(t *testing.T) {
	win := newTestWindow(t, "spotlight-seed", 60, 12)
	m := newTestOS(win)
	m.Width, m.Height = 90, 30
	m.Mode = TerminalMode
	win.Tiled = true
	m.UserConfig = config.DefaultConfig()
	m.UserConfig.Spotlight.Follow = config.SpotlightFollowMouse

	cursor := m.getRealCursor()
	if cursor == nil {
		t.Fatal("the fixture has no cursor, so it cannot show what the seed is")
	}
	x, y := m.spotlightAnchor()
	if x != cursor.X || y != cursor.Y {
		t.Errorf("a mouse beam with no pointer position started at (%d,%d), want the cursor (%d,%d)",
			x, y, cursor.X, cursor.Y)
	}

	const staleX, staleY = 71, 23
	if staleX == cursor.X && staleY == cursor.Y {
		t.Fatal("the stale position is the cursor, so this cannot tell the two apart")
	}
	m.spotlight.x, m.spotlight.y = staleX, staleY
	if x, y = m.spotlightAnchor(); x != cursor.X || y != cursor.Y {
		t.Errorf("the beam held (%d,%d) rather than standing on the cursor (%d,%d); "+
			"the stand-in was latched on the first frame", x, y, cursor.X, cursor.Y)
	}

	m.LastMouseX, m.LastMouseY = 11, 4
	if x, y = m.spotlightAnchor(); x != 11 || y != 4 {
		t.Errorf("the beam sat at (%d,%d) after the pointer moved to (11,4)", x, y)
	}
	m.spotlight.x, m.spotlight.y = 11, 4
	if x, y = m.spotlightAnchor(); x != 11 || y != 4 {
		t.Errorf("the beam moved to (%d,%d) with the pointer still at (11,4)", x, y)
	}
}

// TestSpotlightIsNotSessionState. The beam is what this client's screen looks
// like, not what the workspace holds, so nothing about it may reach the state a
// peer reads.
func TestSpotlightIsNotSessionState(t *testing.T) {
	win := newTestWindow(t, "spotlight-local", 40, 8)
	m := newTestOS(win)
	m.Width, m.Height = 60, 20

	off, err := json.Marshal(m.BuildSessionState())
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	m.spotlight.on = true
	on, err := json.Marshal(m.BuildSessionState())
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	if string(off) != string(on) {
		t.Error("turning the spotlight on changed the session state a peer reads")
	}
}

// TestSpotlightPendingMotionWakesTheTick is the other half of the throttle. The
// beam has no tick of its own, so the skipped position is flushed by the one
// term the maintenance tick carries for it, and that term must be false the
// rest of the time, or every idle client pays a wake-up for a setting it is not
// using. BenchmarkIdleTick is what that costs.
func TestSpotlightPendingMotionWakesTheTick(t *testing.T) {
	m := mouseBeamOS(t)
	if m.tickNeedsWork() {
		t.Fatal("an idle client with the beam on already wants work; the idle diet is broken")
	}
	m.pointerMotionPending = true
	if !m.tickNeedsWork() {
		t.Error("a skipped beam move does not wake the tick, so it would never be drawn")
	}
}
