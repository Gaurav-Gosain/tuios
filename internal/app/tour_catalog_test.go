package app

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
)

func TestTourCatalog(t *testing.T) {
	m := tourOS(t)
	m.CurrentWorkspace = 1
	m.Settings.NoWindowMode = false
	targets := "pane title desk menu dock rail-header rail-files rail-sessions rail-machine rail-terminals rail-row rail-edge workspaces panel files-side files-look files-machine agents-list agents-talk review-files review-diff"
	waits := "create rename detach restore close picked pane focus menu trip scratch layout search select look two resize move zoom float tile pin toggle row width context side hidden machine line block clear board picture markdown code master-stack scrolling bsp"
	conditions := "panes no-panes menu tiled floating agents daemon rail tile machines wide unpinned right down"
	check := func(id, kind, name, choices string) {
		t.Helper()
		if name != "" && !slices.Contains(strings.Fields(choices), name) {
			t.Errorf("%s has an unknown %s %q", id, kind, name)
		}
	}
	list := tour.All()
	if news := tour.Find("new"); news != nil {
		list = append(list, news)
	}
	for _, tr := range list {
		if tr.Needs != "" && tourNeeds[tr.Needs] == "" {
			t.Errorf("%s needs %q", tr.ID, tr.Needs)
		}
		for _, s := range tr.Steps {
			id := tr.ID + "/" + s.Title
			check(id, "target", s.Target, targets)
			check(id, "condition", s.If, conditions)
			check(id, "page", s.Page, strings.Join(tourPages[:], " "))
			check(id, "wait", s.Wait, waits+" "+strings.Join(tourPages[:], " "))
			for _, text := range []string{s.Text, s.Mouse} {
				for _, part := range strings.Split(text, "{")[1:] {
					key, _, closed := strings.Cut(part, "}")
					if !closed || (len(m.tourKeys(key)) == 0 && !slices.Contains([]string{"button:New", "button:Split", "button:Help", "button:Menu"}, key)) {
						t.Errorf("%s has no key for %q", id, key)
					}
				}
			}
		}
	}
}

func TestTourEscape(t *testing.T) {
	for _, page := range []string{"menu", "rail", "palette", "settings", "keys", "copy", "sessions"} {
		t.Run(page, func(t *testing.T) {
			m := tourOS(t)
			m.StartTour("start")
			if page == "menu" {
				m.PrefixActive = true
			} else {
				m.tourPage(page)
			}
			if !m.tourShown(page) {
				t.Fatal("page did not open")
			}
			if !tourPress(m, tea.KeyPressMsg{Code: tea.KeyEsc}) || m.TourOpen() || m.tourShown(page) {
				t.Fatal("Esc left the tour or its page open")
			}
		})
	}
}

func TestTourFilters(t *testing.T) {
	m := tourOS(t)
	m.IsDaemonSession = true
	m.Width = 80
	if m.tourIf("machines") || m.tourIf("wide") {
		t.Fatal("Missing prerequisites passed")
	}
	m.NoRail = true
	if m.tourIf("rail") {
		t.Fatal("The sidebar is disabled")
	}
	if _, err := m.startTour("sidebar"); err == nil || m.TourOpen() {
		t.Fatal("The sidebar tour needs the sidebar")
	}
	m.StartTour("previews")
	m.OpenFilesView()
	sd := m.filesCur()
	sd.Entries = []fileEntry{{Name: "src.go", Dir: true}, {Name: "Guide.MD"}}
	sd.rows = []int{0, 1}
	m.tourTo(t, "Pictures")
	if got := m.tour.steps[m.tour.at].Title; got != "Read Markdown" {
		t.Fatalf("With only a Markdown file, got %q", got)
	}
	m.tourTo(t, "Read code")
	if got := m.tour.steps[m.tour.at].Wait; got != "two" {
		t.Fatalf("The source folder counted as a file. Next wait is %q", got)
	}
}

func TestTourKeepsExistingPin(t *testing.T) {
	m := tourOS(t)
	id := m.GetFocusedWindowID()
	if err := m.PinPiP(id); err != nil {
		t.Fatal(err)
	}
	m.StartTour("floating")
	if !m.TourOpen() {
		t.Fatal("The tour did not start")
	}
	for _, s := range m.tour.steps {
		if s.Wait == "pin" {
			t.Fatal("Offered to replace an existing pin")
		}
	}
	m.endTour()
	if m.PiPWindowID() != id {
		t.Fatal("The tour removed an existing pin")
	}
}

func TestTourWaitsForTheRightPane(t *testing.T) {
	m := tourOS(t)
	m.StartTour("tiling")
	m.tourTo(t, "Change the width")
	other := newTestWindow(t, "other", 45, 17)
	m.Windows = append(m.Windows, other)
	m.FocusedWindow = 1
	if m.tourDid("resize") {
		t.Fatal("A change of focus counted as a resize")
	}
	m.Windows[0].Width--
	if !m.tourDid("resize") {
		t.Fatal("Missed the resize when the divider took focus")
	}
}

func TestTourClearsPracticePinBeforeScratch(t *testing.T) {
	m := tourOS(t)
	m.StartTour("floating")
	m.tourTo(t, "Pin a view")
	if err := m.PinPiP(m.GetFocusedWindowID()); err != nil {
		t.Fatal(err)
	}
	m.syncTour()
	m.tourTo(t, "Tile this pane")
	m.tourTo(t, "Open the scratch pane")
	if m.PiPWindowID() != "" {
		t.Fatal("The practice pin covers the scratch pane")
	}
}

func TestTourPracticeEscape(t *testing.T) {
	m := tourOS(t)
	m.IsDaemonSession = true
	pane := m.Windows[0]
	m.StartTour("manage")
	p := m.tour.practice
	if p == nil {
		t.Fatal("The practice tour did not start")
	}
	defer p.Close()
	m.TourInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !p.Done("create") {
		t.Fatal("Enter did not create the practice session")
	}
	m.TourInput(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.TourOpen() || p.Done("create") || len(m.Windows) != 1 || m.Windows[0] != pane {
		t.Fatal("Esc must remove the practice session and keep the original pane")
	}
}
