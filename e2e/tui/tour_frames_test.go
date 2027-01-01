package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

func saveTourFrame(t *testing.T, term *tuitest.Terminal, id string, index int) {
	t.Helper()
	dir := os.Getenv("TOUR_PICS")
	if dir == "" {
		return
	}
	f := frameFont()
	if f == nil {
		t.Fatal("Set TUIOS_E2E_FONT to the path of JetBrains Mono Nerd Font Mono.")
	}
	f.Scale = 1
	s := term.Screen()
	w, h := s.Size()
	data, err := shot.RenderPNG(screenGrid(s, shot.XTermPalette()), f)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%dx%d-%s-%02d.png", w, h, id, index)), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestTourPaneFrames(t *testing.T) {
	b := tuitest.Ctrl('b')
	for _, size := range [][2]int{{120, 34}, {80, 24}} {
		for _, id := range []string{"floating", "tiling"} {
			t.Run(fmt.Sprintf("%s-%d", id, size[0]), func(t *testing.T) {
				base := t.TempDir()
				writeConfig(t, base, "[startup]\ndaemon = true\ntiled = true\nlayout = \"bsp\"\n[appearance]\nmotion = \"none\"\n[appearance.sidebar]\nenabled = false\n[pip]\nwidth = 30\nheight = 5\n")
				term := startIn(t, base, startOpts{cols: size[0], rows: size[1], daemonDefault: true, dir: t.TempDir()})
				waitBoot(t, term)
				newWindow(t, term)
				if id == "floating" {
					waitText(t, term, "prompt", "$")
					sendKeys(t, term, "i", "echo Build complete", tuitest.Enter)
					waitText(t, term, "pane output", "Build complete")
					sendKeys(t, term, b, tuitest.Esc)
					waitWindowMode(t, term)
					sendKeys(t, term, b, "|")
					waitText(t, term, "split", "1:2")
					sendKeys(t, term, b, tuitest.Left)
				}
				mustCLI(t, base, "tour", id)
				step := func(i int, title string, keys ...any) {
					t.Helper()
					waitText(t, term, title, title)
					if err := term.WaitStable(uiTimeout); err != nil {
						t.Fatal(err)
					}
					saveTourFrame(t, term, id, i)
					if id == "floating" && i == 5 {
						mouseClick(t, term, size[0]-5, 3, tuitest.MouseLeft, 0)
						if err := term.WaitStable(uiTimeout); err != nil {
							t.Fatal(err)
						}
						saveTourFrame(t, term, "floating-pinned", i)
						mouseClick(t, term, 15, 0, tuitest.MouseLeft, 0)
						if err := term.WaitStable(uiTimeout); err != nil {
							t.Fatal(err)
						}
					}
					sendKeys(t, term, keys...)
				}
				if id == "floating" {
					step(1, "Float this pane", b, "t", "f")
					step(2, "Make room to move", b, "t", "<")
					step(3, "Move the pane", "\x1b[1;6C")
					step(4, "Pin a view", tuitest.Ctrl('p'), "Picture in picture", tuitest.Enter)
					step(5, "Tile this pane", b, "t", "f")
					step(6, "Open the scratch pane", b, "g")
					waitText(t, term, "scratch", "─ scratch ─")
					sendKeys(t, term, b, "g")
				} else {
					step(1, "Split right", b, "|")
					step(2, "Change the width", b, "t", "<")
					step(3, "Swap places", b, "t", "H")
					step(4, "Split down", b, "-")
					step(5, "Zoom a pane", b, "z")
					step(6, "See all panes", b, "z")
				}
				waitGone(t, term, "tour closes", map[string]string{"floating": "Open the scratch pane", "tiling": "See all panes"}[id])
			})
		}
	}
}
