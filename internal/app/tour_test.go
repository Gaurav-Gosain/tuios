package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
)

func tourOS(t *testing.T) *OS {
	t.Helper()
	m := newTestOS(newTestWindow(t, "tour-pane-0001", 60, 20))
	m.Width, m.Height = 120, 34
	m.AutoTiling = true
	m.KeybindRegistry = config.DefaultKeybindRegistry()
	m.Settings.WhichKeyEnabled = true
	return m
}

func (m *OS) tourTo(t *testing.T, title string) {
	t.Helper()
	for i, s := range m.tour.steps {
		if s.Title == title {
			m.tour.view.Go(i)
			m.tourEnter()
			m.syncTour()
			return
		}
	}
	t.Fatalf("the tour has no step %q", title)
}

// TestTourMovesOffTheMenuAtOnce holds the step to the update that opens the
// menu. The menu got its place only when it was drawn, after the tour looked
// for it, so the card lay on top of the menu until the next message came.
func TestTourMovesOffTheMenuAtOnce(t *testing.T) {
	m := tourOS(t)
	m.StartTour("start")
	m.tourTo(t, "The menu")
	if !m.tour.view.Waits() {
		t.Fatal("the menu step does not wait for the menu")
	}
	m.PrefixActive, m.LastPrefixTime = true, time.Now()
	m.syncTour()
	if !m.tour.view.Waits() {
		t.Fatal("the step went on before the menu showed")
	}
	m.LastPrefixTime = time.Now().Add(-time.Minute)
	m.syncTour()
	if m.tour.view.Waits() || !m.tourMoves() {
		t.Fatal("the menu shows, and the tour does not know it")
	}
	if m.tour.view.Steps[m.tour.at].Target.Empty() {
		t.Fatal("the light is not on the menu")
	}
}

// TestTourStaysOffTheRail holds the light to the part of a pane that shows. In
// the scrolling layout a pane goes on below the sidebar, and the light went
// over the sidebar with it.
func TestTourStaysOffTheRail(t *testing.T) {
	m := tourOS(t)
	m.StartTour("start")
	left := m.GetLeftMargin()
	right := left + m.GetContentWidth()
	w := m.GetFocusedWindow()
	w.X, w.Width = right-20, 60
	r, _ := m.tourTarget("pane")
	if r.X != right-20 || r.X+r.W != right {
		t.Fatalf("the light is on columns %d to %d, the pane shows on %d to %d", r.X, r.X+r.W, right-20, right)
	}
	w.X = left - 30
	r, _ = m.tourTarget("pane")
	if r.X != left || r.X+r.W != left+30 {
		t.Fatalf("the light is on columns %d to %d, the pane shows on %d to %d", r.X, r.X+r.W, left, left+30)
	}
}

// TestTourRests holds a step that stands still to no work at all.
func TestTourRests(t *testing.T) {
	m := tourOS(t)
	m.StartTour("start")
	c := newFrameCanvas(kcell.NewTable(), nil, 120, 34)
	m.drawTour(c, time.Now().Add(time.Hour))
	if m.tourMoves() {
		t.Fatal("the tour asks for ticks while the step stands still")
	}
}

// TestTourPutsPagesBack opens a page for a step, and closes it at the end. A
// page the person had open is open again.
func TestTourPutsPagesBack(t *testing.T) {
	m := tourOS(t)
	m.ShowHelp = true
	m.StartTour("start")
	if m.ShowHelp {
		t.Fatal("the help is still over the first step")
	}
	m.tourPage("palette")
	if !m.ShowCommandPalette {
		t.Fatal("the page of the step did not open")
	}
	m.endTour()
	if m.ShowCommandPalette || !m.ShowHelp {
		t.Fatalf("after the tour: palette %v, help %v", m.ShowCommandPalette, m.ShowHelp)
	}
}

// TestTourOfferIsMadeOnce offers the first tour on a first start, and the
// tour of a new version once for that version. The setting turns both off.
func TestTourOfferIsMadeOnce(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	news := &tour.Tour{ID: "new", Version: "v9.9.9"}
	off := false
	m := tourOS(t)
	offer := func(cfg *config.UserConfig, isNew bool) string {
		m.tourOffer = ""
		if isNew {
			m.queueTourOffer(cfg, true, news)
		} else {
			m.queueTourOffer(cfg, true, nil)
		}
		return m.tourOffer
	}
	first, later, never := &config.UserConfig{FirstRun: true}, &config.UserConfig{}, &config.UserConfig{}
	never.Startup.Tours = &off
	if got := offer(later, false); got != "" {
		t.Errorf("an ordinary start offers %q", got)
	}
	if got := offer(first, false); got != "start" {
		t.Errorf("a first start offers %q", got)
	}
	if got := offer(later, true); got != "new" {
		t.Errorf("the first start of a new version offers %q", got)
	}
	if got := offer(later, true); got != "" {
		t.Errorf("the second start of a new version offers %q", got)
	}
	m.noticesSeen = nil
	never.FirstRun = true
	if got := offer(never, true); got != "" {
		t.Errorf("with startup.tours = false, the start offers %q", got)
	}
	never.FirstRun = false
	if got := offer(later, true); got != "" {
		t.Errorf("a version that came while the offers were off offers %q", got)
	}
}

// TestTourPaletteOrder lists the tours in the order of a beginner, with the
// first five minutes on top, for words that fit every tour. A word of one tour
// still puts that tour first.
func TestTourPaletteOrder(t *testing.T) {
	m := tourOS(t)
	m.IsDaemonSession = true
	for query, want := range map[string]string{
		"":               "start workspaces copy files sessions review sidebar",
		"tour":           "start workspaces copy files sessions review sidebar",
		"show me around": "start workspaces copy files sessions review sidebar",
		"learn":          "start workspaces copy files sessions review sidebar",
		"sessions":       "sessions",
	} {
		var got []string
		for _, it := range FilterCommandPalette(m.tourPaletteItems(), query) {
			for _, tr := range tour.All() {
				if !tr.Advanced() && strings.EqualFold(it.Name, tourPalettePrefix+tr.Title) {
					got = append(got, tr.ID)
				}
			}
		}
		if query == "sessions" && len(got) > 0 {
			got = got[:1]
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q lists %q, want %q", query, s, want)
		}
	}
}

func TestTourLevels(t *testing.T) {
	m := tourOS(t)
	m.IsDaemonSession = true
	m.SidebarAgentsSeen = true
	for _, query := range []string{"tour", "learn", ""} {
		advanced := false
		for _, it := range FilterCommandPalette(m.tourPaletteItems(), query) {
			if strings.HasPrefix(it.Name, "Advanced tour: ") {
				advanced = true
			} else if advanced {
				t.Fatalf("%q lists %q after advanced tours", query, it.Name)
			}
		}
	}
}

func TestTourPaneVisible(t *testing.T) {
	for _, screen := range []kcell.Rect{{W: 120, H: 34}, {W: 80, H: 24}} {
		m := tourOS(t)
		m.Width, m.Height = screen.W, screen.H
		m.Settings.SidebarEnabled = false
		m.Settings.Motion = config.MotionNone
		m.StartTour("start")
		for _, tr := range tour.All() {
			for _, step := range tr.Steps {
				if step.Target != "pane" && step.Target != "title" {
					continue
				}
				v := &m.tour.view.Steps[0]
				v.Title, v.Text = step.Title, step.Text
				v.Text, _ = m.tourText(v.Text)
				m.tour.steps[0] = step
				for _, width := range []int{screen.W / 2, screen.W} {
					w := m.GetFocusedWindow()
					w.X, w.Y, w.Width, w.Height = 0, 0, width, screen.H-2
					m.MarkAllDirty()
					m.composeView()
					want := kcell.Rect{W: width, H: w.Height}
					card := m.tour.view.Rect()
					lit := v.Target.Intersect(want)
					over := card.Intersect(lit)
					visible := lit.W*lit.H - max(over.W, 0)*max(over.H, 0)
					if card.Empty() || visible*5 < 3*want.W*want.H || width == screen.W/2 && !over.Empty() {
						t.Errorf("%s at %v: pane %v light %v card %v", step.Title, screen, want, lit, card)
					}
				}
			}
		}
	}
}

func TestTourPracticeListPrivate(t *testing.T) {
	for _, size := range [][2]int{{120, 34}, {80, 24}, {50, 20}} {
		m := tourOS(t)
		m.Width, m.Height = size[0], size[1]
		m.IsDaemonSession = true
		m.SessionName = "private-example"
		m.Settings.Motion = config.MotionNone
		if _, err := m.startTour("manage"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.tour.practice.Close)
		c := newFrameCanvas(kcell.NewTable(), nil, m.Width, m.Height)
		render := func() kcell.Rect {
			t.Helper()
			c.SetString(0, 0, m.SessionName, 0)
			m.drawTour(c, time.Now())
			r := m.tour.view.Steps[m.tour.at].Target
			if r.Empty() || !r.Intersect(m.tour.view.Rect()).Empty() || strings.Contains(c.Buffer.String(), m.SessionName) {
				t.Fatalf("%v: list %v, card %v, frame\n%s", size, r, m.tour.view.Rect(), c.Buffer.String())
			}
			return r
		}
		for i := range 6 {
			r := render()
			normal := c.At(r.X+4, r.Y+3).Style
			m.TourInput(tea.KeyPressMsg{Code: tea.KeyEnter})
			r = render()
			y := r.Y + []int{5, 5, 4, 4, 4, 3}[i]
			if c.At(r.X+4, y).Style == normal {
				t.Errorf("no highlight after action %d at %v", i+1, size)
			}
			m.stepTour(time.Now().Add(2 * time.Second))
			if i < 5 {
				render()
				if c.At(r.X+4, y).Style != normal {
					t.Errorf("highlight remains after action %d at %v", i+1, size)
				}
			}
		}
		if m.TourOpen() {
			t.Fatal("Practice stayed open after Close")
		}
	}
}

// TestToursComeAfterCommandsUnlessAskedFor checks that a word from a command
// finds the command first, and that "tour" still finds the tours first.
func TestToursComeAfterCommandsUnlessAskedFor(t *testing.T) {
	m := tourOS(t)
	m.PaletteSettingItems = getSettingPaletteItems(m)
	m.rebuildPaletteItems()
	for query, first := range map[string]bool{"sections": false, "sidebar": false, "files": false, "session": false, "tour": true, "advanced": true, "tutorial": true} {
		rows := FilterCommandPalette(m.allPaletteItems(), query)
		if len(rows) == 0 {
			t.Fatalf("%q finds nothing", query)
		}
		if got := rows[0].tour > 0; got != first {
			t.Errorf("%q: the first row is %q", query, rows[0].Name)
		}
	}
}
