package app

import (
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/fuzz"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/ui"
)

// TestGuestCellsEscapeNeverFiresUnderTiling is the guard on the escape. Tiled
// panes partition their region, so no pane is ever in front of another one's
// cells and the rule is exactly as strong as it was before the escape existed.
func TestGuestCellsEscapeNeverFiresUnderTiling(t *testing.T) {
	for _, mode := range []string{LayoutModeBSP, LayoutModeMasterStack} {
		for _, n := range []int{2, 3, 5, 7} {
			t.Run(mode, func(t *testing.T) {
				m := gapTestOS(t, n)
				m.UseBSPLayout = true
				m.TileAllWindows()
				m.ApplyLayoutModeName(mode)
				m.TileAllWindows()

				panes := visibleFuzzPanes(m)
				for i, w := range panes {
					x, y := w.X+w.BorderOffset(), w.Y+w.BorderOffset()
					if coveredByAPaneAbove(m, panes, i, x, y, len(paneMarker(i))) {
						t.Errorf("%s at (%d,%d) is reported as covered by another pane while tiled", w.ID, x, y)
					}
				}
			})
		}
	}
}

// TestGuestCellsExcusesOnlyAPaneInFront is the guard in the other direction.
// The escape reads the pane rectangles and nothing else, so a divider, a toast,
// a tooltip or a scrollbar reaching into a pane is still a violation: none of
// them is a pane, and none of them can put a rectangle in this list.
func TestGuestCellsExcusesOnlyAPaneInFront(t *testing.T) {
	m := gapTestOS(t, 2)
	m.AutoTiling = false
	front, back := m.Windows[0], m.Windows[1]
	back.X, back.Y, back.Width, back.Height = 10, 0, 20, 10
	front.X, front.Y, front.Width, front.Height = 10, 0, 20, 10

	panes := visibleFuzzPanes(m)
	if !coveredByAPaneAbove(m, panes, 0, back.X, back.Y, 9) {
		t.Error("a pane stacked under another one is not reported as covered")
	}
	if coveredByAPaneAbove(m, panes, 1, front.X, front.Y, 9) {
		t.Error("the pane in front is reported as covered by the one behind it")
	}

	if coveredByAPaneAbove(m, panes, 0, back.X+30, back.Y, 9) {
		t.Error("a cell outside every other pane is reported as covered")
	}
}

// TestPaneDrawOrderMatchesTheCompositor pins the ordering the escape depends on:
// a floating pane sits above the separators, and two panes at the same depth are
// settled by the order the compositor appends their layers.
func TestPaneDrawOrderMatchesTheCompositor(t *testing.T) {
	plain := &terminal.Window{}
	later := &terminal.Window{}
	floating := &terminal.Window{IsFloating: true}
	raised := &terminal.Window{Z: 3}

	if !fuzzPaneDrawsAbove(later, 1, plain, 0) {
		t.Error("the pane appended later does not draw above the one before it")
	}
	if fuzzPaneDrawsAbove(plain, 0, later, 1) {
		t.Error("the pane appended first draws above the one after it")
	}
	if !fuzzPaneDrawsAbove(floating, 0, raised, 1) {
		t.Error("a floating pane does not draw above a raised tiled one")
	}
	if got, want := fuzzPaneZ(floating), config.ZIndexFloating; got != want {
		t.Errorf("a floating pane sits at z %d, the compositor puts it at %d", got, want)
	}
}

// TestGuestCellsStillReadsAPaneThatIsOnScreen guards the off-screen escape. A
// pane the host shrank out from under has no frame cell to read, but a pane
// whose cells are on the screen must still be read even when the frame trimmed
// the blanks off its row, which is what a pane painting nothing looks like.
func TestGuestCellsStillReadsAPaneThatIsOnScreen(t *testing.T) {
	tgt, err := newFuzzTarget(fuzzScratch(t))
	if err != nil {
		t.Fatal(err)
	}
	f := tgt.(*fuzzOS)
	t.Cleanup(f.Close)
	if err := f.Reset(); err != nil {
		t.Fatal(err)
	}
	m := f.m
	w, h, n := m.GetRenderWidth(), m.GetRenderHeight(), len(paneMarker(0))
	for _, tc := range []struct {
		name     string
		x, y     int
		onScreen bool
	}{
		{"the top left cell", 0, 0, true},
		{"the last cell the marker fits in", w - n, h - 1, true},
		{"one column past the edge", w - n + 1, 0, false},
		{"one row past the bottom", 0, h, false},
		{"a rectangle the host shrank out from under", w + 15, 1, false},
		{"a negative origin", -1, 0, false},
	} {
		if got := paneCellsAreOnScreen(m, tc.x, tc.y, n); got != tc.onScreen {
			t.Errorf("%s (%d,%d): on screen=%v, want %v", tc.name, tc.x, tc.y, got, tc.onScreen)
		}
	}
}

// TestSpuriousWinchStillCatchesAnAnnouncementForNothing guards the excursion
// escape. A pane whose drawable never moved at all and was told anyway is the
// bug the rule is for, and recording excursions must not have excused it.
func TestSpuriousWinchStillCatchesAnAnnouncementForNothing(t *testing.T) {
	tgt, err := newFuzzTarget(fuzzScratch(t))
	if err != nil {
		t.Fatal(err)
	}
	f := tgt.(*fuzzOS)
	t.Cleanup(f.Close)
	if err := f.Reset(); err != nil {
		t.Fatal(err)
	}
	if vs := checkNoSpuriousResize(f); len(vs) > 0 {
		t.Fatalf("the settled fixture already reports %s", vs[0].Detail)
	}

	for _, rec := range f.told {
		rec.calls++
		break
	}
	vs := checkNoSpuriousResize(f)
	if len(vs) == 0 {
		t.Fatal("a pane told its size with no size change at all is not reported")
	}
	if vs[0].Rule != "spurious-winch" {
		t.Errorf("reported %s, want spurious-winch", vs[0].Rule)
	}
}

// TestSpuriousWinchWaitsForASlideToLand guards the slide escape in both
// directions. A pane in a slide has a drawable the model clock has not moved
// yet, so the resize it owes is not charged, whether it lands while the slide
// runs or when a later action cuts the slide short. Once the slide is over and
// the pane has settled, an announcement for nothing is reported again.
func TestSpuriousWinchWaitsForASlideToLand(t *testing.T) {
	tgt, err := newFuzzTarget(fuzzScratch(t))
	if err != nil {
		t.Fatal(err)
	}
	f := tgt.(*fuzzOS)
	t.Cleanup(f.Close)
	if err := f.Reset(); err != nil {
		t.Fatal(err)
	}
	if vs := checkNoSpuriousResize(f); len(vs) > 0 {
		t.Fatalf("the settled fixture already reports %s", vs[0].Detail)
	}
	w := f.m.Windows[0]
	rec := f.told[w.ID]

	f.m.Animations = append(f.m.Animations, &ui.Animation{Type: ui.AnimationSnap, Window: w})
	rec.calls++
	if vs := checkNoSpuriousResize(f); len(vs) > 0 {
		t.Fatalf("a pane told its size as its slide starts is reported: %s", vs[0].Detail)
	}

	f.m.Animations = nil
	rec.calls++
	if vs := checkNoSpuriousResize(f); len(vs) > 0 {
		t.Fatalf("a pane told its size as a later action cuts its slide short is reported: %s", vs[0].Detail)
	}

	rec.calls++
	vs := checkNoSpuriousResize(f)
	if len(vs) == 0 {
		t.Fatal("a pane told its size with no size change after its slide is over is not reported")
	}
	if vs[0].Rule != "spurious-winch" {
		t.Errorf("reported %s, want spurious-winch", vs[0].Rule)
	}
}

// TestOverlapEscapeTracksTheFloorTheTilersUse guards the other end of the
// layout-overlap escape: it excuses panes the tiler clamped to its floor, and
// nothing roomier than that.
func TestOverlapEscapeTracksTheFloorTheTilersUse(t *testing.T) {
	if config.DefaultWindowWidth <= config.MinWindowWidth {
		t.Fatalf("the floor the tilers clamp to (%d) is not above MinWindowWidth (%d); the escape would be pointless",
			config.DefaultWindowWidth, config.MinWindowWidth)
	}
	for _, tc := range []struct {
		name        string
		w, h        int
		wantExcused bool
	}{
		{"at the floor width", config.DefaultWindowWidth, config.DefaultWindowHeight + 10, true},
		{"at the floor height", config.DefaultWindowWidth + 10, config.DefaultWindowHeight, true},
		{"room to spare", config.DefaultWindowWidth + 10, config.DefaultWindowHeight + 10, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := gapTestOS(t, 2)
			m.AutoTiling = true
			a, b := m.Windows[0], m.Windows[1]
			a.X, a.Y, a.Width, a.Height = 0, 0, tc.w, tc.h
			b.X, b.Y, b.Width, b.Height = tc.w/2, 0, tc.w, tc.h
			a.Tiled, b.Tiled = true, true

			f := &fuzzOS{m: m}
			if got := len(checkLayoutIsDisjoint(f)) == 0; got != tc.wantExcused {
				t.Errorf("two overlapping %dx%d panes: excused=%v, want %v", tc.w, tc.h, got, tc.wantExcused)
			}
		})
	}
}

// TestGuestCellsStillHoldsForATiledSession replays the rule itself over the
// arrangement it protects, so the escape cannot have turned it off wholesale.
func TestGuestCellsStillHoldsForATiledSession(t *testing.T) {
	tgt, err := newFuzzTarget(fuzzScratch(t))
	if err != nil {
		t.Fatal(err)
	}
	f := tgt.(*fuzzOS)
	t.Cleanup(f.Close)
	if err := f.Reset(); err != nil {
		t.Fatal(err)
	}
	for _, a := range []fuzz.Action{
		{Kind: fuzz.NewPane},
		{Kind: fuzz.NewPane},
		{Kind: fuzz.Resize, A: 120, B: 40},
	} {
		if err := f.Apply(a); err != nil {
			t.Fatal(err)
		}
	}
	if !f.m.AutoTiling {
		t.Fatal("the fixture stopped being a tiled session")
	}
	if vs := checkGuestCellsAreNotPaintedOver(f); len(vs) > 0 {
		t.Errorf("a tiled session reports %s: %s", vs[0].Rule, vs[0].Detail)
	}
	panes := visibleFuzzPanes(f.m)
	if len(panes) < 4 {
		t.Fatalf("expected the fixture to leave 4 panes tiled, got %d", len(panes))
	}
	for i, w := range panes {
		if coveredByAPaneAbove(f.m, panes, i, w.X+w.BorderOffset(), w.Y+w.BorderOffset(), len(paneMarker(i))) {
			t.Errorf("%s is reported as covered while the session is tiled", w.ID)
		}
	}
}

// TestFuzzFrameDoesNotFollowTheWallClock pins the model's replays to its
// actions. A leader chord that leaves a prefix waiting, such as the layout one,
// opened the which-key panel once WhichKeyDelay had passed on the wall clock,
// so a run slow enough under -race drew the panel over the panes and broke
// divider-glyph on a script that replays clean on a fast machine.
func TestFuzzFrameDoesNotFollowTheWallClock(t *testing.T) {
	tgt, err := newFuzzTarget(fuzzScratch(t))
	if err != nil {
		t.Fatal(err)
	}
	f := tgt.(*fuzzOS)
	t.Cleanup(f.Close)
	if err := f.Reset(); err != nil {
		t.Fatal(err)
	}
	for _, a := range []fuzz.Action{
		{Kind: fuzz.ToggleShared},
		{Kind: fuzz.Chord, S: "L"},
	} {
		if err := f.Apply(a); err != nil {
			t.Fatal(err)
		}
	}
	if !f.m.PrefixActive {
		t.Fatal("setup: the layout chord did not leave its prefix waiting")
	}
	before := f.frameRows()
	f.m.LastPrefixTime = f.m.LastPrefixTime.Add(-time.Hour)
	if after := f.frameRows(); !slices.Equal(before, after) {
		t.Error("the frame changed with only the wall clock moving; a replay of the same actions can draw something else")
	}
	if vs := checkDividersUseTheirOwnGlyphs(f); len(vs) > 0 {
		t.Errorf("a held prefix breaks %s: %s", vs[0].Rule, vs[0].Detail)
	}
}

// TestFrameRulesWaitForAnimationsToLand guards the escape in both directions.
// The renderer draws a pane with an animation in flight by rules the frame
// rules do not model: an untiled one is raised above the rest, a minimizing one
// is still drawn, and sliding tiles draw their own edges in place of the
// settled splits. The model does not run an animation to its end, and a
// settings step can turn motion on, so the frame rules judge a frame at rest.
// Here a settings step turns motion on and an unzoom slides the panes off the
// zoom canvas. The frame mid-slide is not judged, and once the slide lands the
// rules judge it again and it holds.
func TestFrameRulesWaitForAnimationsToLand(t *testing.T) {
	tgt, err := newFuzzTarget(fuzzScratch(t))
	if err != nil {
		t.Fatal(err)
	}
	f := tgt.(*fuzzOS)
	t.Cleanup(f.Close)
	if err := f.Reset(); err != nil {
		t.Fatal(err)
	}
	actions, err := fuzz.ParseScript("shared-borders\nzoom\nchord \",\"\nshared-borders\nkey \"right\"\nshared-borders\nzoom\npress 0 0 2\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range actions {
		if err := f.Apply(a); err != nil {
			t.Fatal(err)
		}
		f.frameRows()
	}
	if f.m.AnyOverlayOpen() || !f.m.transitioning() {
		t.Fatalf("setup: want the overlay closed and a slide in flight, got overlay=%v transitioning=%v",
			f.m.AnyOverlayOpen(), f.m.transitioning())
	}
	if f.framePaintsPanes() {
		t.Error("a frame in the middle of a slide is judged by the frame rules")
	}
	f.m.CompleteAllAnimations()
	f.m.retireExits(time.Now().Add(f.m.fadeLength()))
	if animationInFlight(f.m) {
		t.Fatal("the slide did not land")
	}
	if !f.framePaintsPanes() {
		t.Fatal("the frame rules do not judge the frame once the slide has landed")
	}
	if len(dividerCells(f.m)) == 0 {
		t.Fatal("the landed layout has no divider cells to judge")
	}
	if vs := checkDividersUseTheirOwnGlyphs(f); len(vs) > 0 {
		t.Errorf("the landed frame breaks %s: %s", vs[0].Rule, vs[0].Detail)
	}
	if vs := checkGuestCellsAreNotPaintedOver(f); len(vs) > 0 {
		t.Errorf("the landed frame breaks %s: %s", vs[0].Rule, vs[0].Detail)
	}
}

// TestADividerIsExcusedOnlyBetweenOneRowTiles is the guard on the one-row
// escape. Two tiles that touch without room for a divider are excused when both
// are one row high. A divider painted over a taller pane is still a violation.
func TestADividerIsExcusedOnlyBetweenOneRowTiles(t *testing.T) {
	tile := func(y, h int) *terminal.Window {
		w := &terminal.Window{Tiled: true}
		w.X, w.Y, w.Width, w.Height = 10, y, 20, h
		return w
	}
	for _, tc := range []struct {
		name         string
		above, below *terminal.Window
		want         bool
	}{
		{"touching one-row tiles", tile(5, 1), tile(6, 1), true},
		{"one-row tiles with a divider row", tile(5, 1), tile(7, 1), false},
		{"a taller tile below", tile(5, 1), tile(6, 2), false},
		{"a taller tile above", tile(4, 2), tile(6, 1), false},
	} {
		if got := noRowForTheDivider([]*terminal.Window{tc.above, tc.below}, tc.below); got != tc.want {
			t.Errorf("%s: excused = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestTheSecondRailIsHeldToItsOwnBand checks that the split of the rail hits
// drops none of them: a hit of the second rail outside that rail's band is a
// violation, and one inside it is not.
func TestTheSecondRailIsHeldToItsOwnBand(t *testing.T) {
	m := gapTestOS(t, 1)
	first := sidebarRowHit{X0: 0, X1: 3, Y0: 2, Y1: 3}
	second := sidebarRowHit{X0: 150, X1: 160, Y0: 2, Y1: 3}
	m.SidebarHits = []sidebarRowHit{first, second}
	m.secondarySidebarHits = []sidebarRowHit{second}

	own, other := railHits(m)
	if len(own) != 1 || own[0] != first || len(other) != 1 || other[0] != second {
		t.Fatalf("the hits split into %v and %v", own, other)
	}
	if bad := checkRailBand(m, other, 155, 5); len(bad) == 0 || bad[0].Rule != "rail-hit-band" {
		t.Errorf("a hit outside the band is reported as %v, want rail-hit-band", bad)
	}
	if bad := checkRailBand(m, other, 150, 10); len(bad) > 0 && bad[0].Rule == "rail-hit-band" {
		t.Errorf("a hit inside the band is reported as %v", bad)
	}
}
