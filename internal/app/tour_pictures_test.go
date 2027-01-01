package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/tour"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/shot"
)

func TestTourPictures(t *testing.T) {
	dir := os.Getenv("TOUR_PICS")
	if dir == "" {
		t.Skip("Set TOUR_PICS to save the frames.")
	}
	truecolorForTest(t)
	font, err := os.ReadFile(os.Getenv("TOUR_FONT"))
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{120, 80, 140} {
		height := 34
		if width == 80 {
			height = 24
		}
		save := func(m *OS, id string) {
			t.Helper()
			m.MarkAllDirty()
			m.composeView()
			m.syncTour()
			frame := string(m.composeView())
			g := frameToGrid(frame, width, height, shot.XTermPalette())
			b, err := shot.RenderPNG(g, &shot.Frame{Scale: 1, Font: shot.Font{Data: font}})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, fmt.Sprintf("%dx%d-%s", width, height, id))
			if err := os.WriteFile(path+".png", b, 0600); err != nil {
				t.Fatal(err)
			}
			if m.TourOpen() {
				v := m.tour.view.Steps[m.tour.at]
				if !strings.Contains(ansi.Strip(frame), v.Title) {
					t.Errorf("Missing title in %s", path)
				}
				if m.tour.steps[m.tour.at].Wait == "side" && v.Target.Empty() {
					t.Errorf("Missing destination in %s", path)
				}
				over := v.Target.Intersect(m.tour.view.Rect())
				step := m.tour.steps[m.tour.at]
				if strings.HasPrefix(step.Target, "rail-") && (v.Target.Empty() || v.Target.W > 1 && v.Target.H >= m.helpRailBand().Dy()) {
					t.Errorf("bad sidebar light %s %v", id, v.Target)
				}
				if !over.Empty() && (step.Target != "pane" && step.Target != "title" || over.W*over.H*5 > v.Target.W*v.Target.H*2) {
					t.Errorf("overlap %s %v %v", id, v.Target, m.tour.view.Rect())
				}
			}
		}
		model := func() *OS {
			m := newNarrowOS(t, width, height)
			m.Settings.Motion = config.MotionNone
			m.Settings.WhichKeyEnabled = true
			m.Settings.SidebarEnabled = true
			m.Settings.SidebarPosition = "left"
			m.IsDaemonSession, m.AutoTiling, m.SidebarAgentsSeen = true, true, true
			m.CurrentWorkspace = 1
			m.SessionName = "demo"
			m.FederationHosts = []FederationHost{{Name: "here", Status: "up", Listed: true, Sessions: []FederationSession{{Name: "demo", WindowCount: 2, Attached: true}, {Name: "web", WindowCount: 1}}}, {Name: "build", Status: "up", Sessions: []FederationSession{{Name: "tests", WindowCount: 1}}}}
			left := m.GetSidebarWidth()
			w := (width - left) / 2
			m.Windows = nil
			for i, name := range []string{"editor", "tests"} {
				win := newTestWindow(t, "example-"+name, w, height-2)
				win.Workspace, win.X, win.Y, win.CustomName = 1, left+w*i, 0, name
				win.LockIO()
				_, _ = win.Terminal.Write([]byte("$ go test ./...\r\nok    project\r\n$ "))
				win.UnlockIO()
				m.Windows = append(m.Windows, win)
			}
			m.FocusedWindow = 0
			m.composeView()
			return m
		}
		m := model()
		m.OpenCommandPalette()
		m.paletteList.Query.Set("tour")
		m.paletteRescroll()
		save(m, "palette")
		m.paletteList.Cursor = 19
		m.paletteRescroll()
		save(m, "palette-end")
		if width == 140 {
			continue
		}
		for _, tr := range append(tour.All(), tour.Find("new")) {
			if tr == nil || tr.ID == "floating" || tr.ID == "tiling" || tr.ID == "manage" {
				continue
			}
			m := model()
			if tr.ID == "sidebar" {
				dir := fileViewTree(t)
				m.Windows[0].Cwd = dir
				m.loadFileViewNow(t, dir)
				m.MarkAllDirty()
				m.composeView()
			}
			if tr.ID == "review" {
				fake := &reviewFake{diff: sampleDiff()}
				m.SetInboxVerbCaller(fake.call, func() string { return "nonce-1" })
				openReviewed(t, m)
			}
			if _, err := m.startTour(tr.ID); err != nil {
				t.Fatal(tr.ID, err)
			}
			for i, s := range tr.Steps {
				if !m.tourIf(s.If) {
					continue
				}
				if s.Page == "files" && (!m.explorer.open || len(m.filesCur().rows) == 0) {
					m.CloseFilesView()
					folder := t.TempDir()
					for _, name := range []string{"main.go", "guide.md", "sample.png"} {
						if err := os.WriteFile(filepath.Join(folder, name), []byte("Example"), 0600); err != nil {
							t.Fatal(err)
						}
					}
					feed(m, m.openFilesViewAt("", folder, ""))
				}
				if (s.Wait == "side" || s.Wait == "machine") && !m.filesTabCur().two {
					feed(m, m.FilesTwoSides())
				}
				m.tourTo(t, s.Title)
				if s.Page == "files" {
					for _, en := range m.filesCur().Entries {
						if s.Wait != "" && tourFileKind(en.Name) == s.Wait {
							m.filesPick(en.Name)
							m.explorer.gen++
							break
						}
					}
				}
				if s.Target == "rail-row" {
					for _, h := range m.SidebarHits {
						if h.Kind == sidebarRowWindow {
							m.sidebarSetCursorToHit(h)
							break
						}
					}
				}
				if s.Target == "menu" {
					m.PrefixActive = true
					m.LastPrefixTime = time.Now().Add(-time.Hour)
				}
				save(m, fmt.Sprintf("%s-%02d", tr.ID, i+1))
			}
			m.endTour()
			if tr.ID == "start" {
				m = model()
				m.Windows = []*terminal.Window{}
				m.FocusedWindow = -1
				m.AutoTiling = false
				m.StartTour("start")
				save(m, "start-01")
				m = model()
				m.AutoTiling = false
				m.StartTour("start")
				m.tourTo(t, "Open one more")
				save(m, "start-03")
			}
		}
	}
}
