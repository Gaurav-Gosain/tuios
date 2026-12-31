package app

import (
	"testing"
	"time"

	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/config"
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
