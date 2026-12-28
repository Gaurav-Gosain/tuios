package app

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	"github.com/charmbracelet/colorprofile"
	"tuios.dev/vt"
)

func skipWithoutRowNumbers(t *testing.T) {
	t.Helper()
	if vt.Backend == "ghostty" {
		t.Skip("the ghostty backend does not number its history or report a reflow")
	}
}

func skipWithoutLineShifts(t *testing.T) {
	t.Helper()
	if vt.Backend == "ghostty" {
		t.Skip("the ghostty backend reports no line shifts")
	}
}

const scrollTestImage = "\x1b_Ga=T,f=32,s=20,v=40,t=d,i=%d,c=2,r=2,C=1,q=2;AAAA\x1b\\"

func newScrollKittyOS(t *testing.T, historyCap int) (*OS, *terminal.Window) {
	t.Helper()
	withClientCaps(t, &HostCapabilities{
		TerminalName: "kitty", KittyGraphics: true, KittyFileTransfer: true,
		TrueColor: true, CellWidth: 10, CellHeight: 20,
	})
	m := NewOS(OSOptions{
		UserConfig:      config.DefaultConfig(),
		Width:           120,
		Height:          40,
		IsDaemonSession: true,
		GraphicsOutput:  io.Discard,
	})
	win := newTestWindow(t, "scroll-win-0001", 82, 26)
	win.Workspace = m.CurrentWorkspace
	m.Windows = append(m.Windows, win)
	m.FocusedWindow = 0
	m.installPassthroughs(win)
	if historyCap > 0 {
		win.SetScrollbackMaxLines(historyCap)
	}
	return m, win
}

func writePane(t *testing.T, win *terminal.Window, s string) {
	t.Helper()
	win.LockIO()
	defer win.UnlockIO()
	if _, err := win.Terminal.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
}

func placeScrollTestImage(t *testing.T, win *terminal.Window, id, row, col int) {
	t.Helper()
	writePane(t, win, fmt.Sprintf("\x1b[%d;%dH"+scrollTestImage, row+1, col+1, id))
}

func placementRows(t *testing.T, m *OS, win *terminal.Window) map[uint32]int {
	t.Helper()
	m.GetKittyGraphicsCmd()
	kp := m.KittyPassthrough
	kp.mu.Lock()
	defer kp.mu.Unlock()
	rows := map[uint32]int{}
	for _, p := range kp.placements[win.ID] {
		if p.Hidden {
			rows[p.GuestImageID] = -1000
			continue
		}
		rows[p.GuestImageID] = p.HostY
	}
	return rows
}

func TestKittyPlacementFollowsMainScreenScroll(t *testing.T) {
	for _, tc := range []struct {
		name       string
		historyCap int
		fill       int
	}{
		{"history below its cap", 0, 30},
		{"history at its cap", 50, 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.historyCap > 0 {
				skipWithoutRowNumbers(t)
			}
			m, win := newScrollKittyOS(t, tc.historyCap)
			writePane(t, win, "\x1b[24;1H"+strings.Repeat("fill\n", tc.fill))
			placeScrollTestImage(t, win, 7, 10, 4)
			before := placementRows(t, m, win)[7]
			writePane(t, win, "\x1b[24;1H"+strings.Repeat("\n", 6))
			after := placementRows(t, m, win)[7]
			if after != before-6 {
				t.Fatalf("image row %d after a 6-line scroll, want %d (it was at %d)", after, before-6, before)
			}
		})
	}
}

func TestKittyPlacementFollowsAltScreenScroll(t *testing.T) {
	skipWithoutLineShifts(t)
	m, win := newScrollKittyOS(t, 0)
	writePane(t, win, "\x1b[?1049h\x1b[2J")
	placeScrollTestImage(t, win, 7, 10, 4)
	before := placementRows(t, m, win)[7]
	writePane(t, win, "\x1b[24;1H"+strings.Repeat("\n", 6))
	after := placementRows(t, m, win)[7]
	if after != before-6 {
		t.Fatalf("image row %d after a 6-line scroll, want %d (it was at %d)", after, before-6, before)
	}
}

func TestKittyPlacementFollowsItsTextThroughAReflowAtTheHistoryCap(t *testing.T) {
	skipWithoutRowNumbers(t)
	m, win := newScrollKittyOS(t, 50)
	writePane(t, win, "\x1b[24;1H"+strings.Repeat("fill\r\n", 80))
	writePane(t, win, "IMGROW\r")
	placeScrollTestImage(t, win, 7, 23, 0)
	writePane(t, win, "\r\n"+strings.Repeat(strings.Repeat("x", 70)+"\r\n", 3)+"$ ")
	origin := placementRows(t, m, win)[7] - 19

	win.Resize(42, 26)

	want := -1
	win.RLockIO()
	for y := range win.Terminal.Height() {
		if c := win.Terminal.CellAt(0, y); c != nil && c.Content == "I" {
			if c2 := win.Terminal.CellAt(1, y); c2 != nil && c2.Content == "M" {
				want = y
			}
		}
	}
	win.RUnlockIO()
	if want < 0 {
		t.Fatal("the image's row of text left the screen")
	}
	if after := placementRows(t, m, win)[7]; after != origin+want {
		t.Fatalf("image on screen row %d after the reflow, its text is on row %d", after-origin, want)
	}
}

func TestKittyPlacementFollowsAnInsertedLineOnTheMainScreen(t *testing.T) {
	skipWithoutLineShifts(t)
	m, win := newScrollKittyOS(t, 0)
	placeScrollTestImage(t, win, 7, 10, 4)
	before := placementRows(t, m, win)[7]
	writePane(t, win, "\x1b[6;1H\x1b[3L")
	if after := placementRows(t, m, win)[7]; after != before+3 {
		t.Fatalf("image row %d after 3 lines were inserted above it, want %d", after, before+3)
	}
}

func TestKittyPlacementOnTheAltScreenKeepsToItsScrollRegion(t *testing.T) {
	skipWithoutLineShifts(t)
	m, win := newScrollKittyOS(t, 0)
	writePane(t, win, "\x1b[?1049h\x1b[2J")
	placeScrollTestImage(t, win, 1, 1, 4)
	placeScrollTestImage(t, win, 2, 10, 4)
	placeScrollTestImage(t, win, 3, 20, 4)
	before := placementRows(t, m, win)
	writePane(t, win, "\x1b[6;16r\x1b[16;1H"+strings.Repeat("\n", 3))
	after := placementRows(t, m, win)
	if after[1] != before[1] || after[3] != before[3] {
		t.Fatalf("images outside the region moved: row %d to %d and row %d to %d", before[1], after[1], before[3], after[3])
	}
	if after[2] != before[2]-3 {
		t.Fatalf("image inside the region at row %d after a 3-line scroll, want %d", after[2], before[2]-3)
	}
	writePane(t, win, strings.Repeat("\n", 4))
	if _, ok := placementRows(t, m, win)[2]; ok {
		t.Fatal("an image scrolled out of the top of its region is still placed")
	}
}

func TestKittyPlacementScrolledOffTheAltScreenIsDropped(t *testing.T) {
	skipWithoutLineShifts(t)
	m, win := newScrollKittyOS(t, 0)
	writePane(t, win, "\x1b[?1049h\x1b[2J")
	placeScrollTestImage(t, win, 7, 10, 4)
	writePane(t, win, "\x1b[24;1H"+strings.Repeat("\n", 11))
	if rows := placementRows(t, m, win); rows[7] == -1000 {
		t.Fatal("an image with a row left on screen is hidden")
	}
	writePane(t, win, "\n")
	if _, ok := placementRows(t, m, win)[7]; ok {
		t.Fatal("an image scrolled off the top of the alternate screen is still placed")
	}
}

func TestHostScrollWithKittyPlacement(t *testing.T) {
	for _, kind := range []string{"image", "remote video"} {
		t.Run(kind, func(t *testing.T) {
			m, win := newScrollKittyOS(t, 0)
			other := newTestWindow(t, "other-0001", 82, 26)
			other.Workspace = win.Workspace + 1
			m.Windows = append(m.Windows, other)
			m.installPassthroughs(other)

			var host, graphics bytes.Buffer
			m.UseScreen(&host, []string{"TERM=xterm-kitty"}, colorprofile.TrueColor, termio.Output{Raw: true})
			t.Cleanup(m.CloseScreen)
			kp := m.KittyPassthrough
			kp.hostOut = &graphics
			scroll := regexp.MustCompile("\x1b\\[[0-9]*[ST]")
			offset := 0
			draw := func(wantScroll bool) {
				t.Helper()
				pane := m.Windows[m.FocusedWindow]
				m.CurrentWorkspace = pane.Workspace
				host.Reset()
				graphics.Reset()
				var lines strings.Builder
				for y := 1; y <= 22; y++ {
					fmt.Fprintf(&lines, "\x1b[%d;1HDocument line %02d", y, y+offset)
				}
				writePane(t, pane, lines.String())
				pane.MarkContentDirty()
				m.renderSkipped = false
				_ = m.View()
				m.screen.Commit()
				m.screen.Sync()
				if got := scroll.Match(host.Bytes()); got != wantScroll {
					t.Errorf("offset %d: host scroll = %t, want %t, output %q", offset, got, wantScroll, host.Bytes())
				}
				offset += 3
			}

			draw(false)
			draw(true)
			if kind == "image" {
				placeScrollTestImage(t, other, 19, 10, 20)
			} else {
				kp.remoteVideo[other.ID] = map[uint32]*remoteVideoState{
					kp.getOrAllocateHostID(other.ID, 19): {guestX: 20, guestY: 10, cols: 2, rows: 2},
				}
			}
			draw(true)
			placeScrollTestImage(t, win, 7, 10, 20)
			draw(false)
			writePane(t, win, "\x1b_Ga=d,d=I,i=7,q=2\x1b\\")
			draw(true)

			m.FocusedWindow = 1
			draw(false)
			if !bytes.Contains(graphics.Bytes(), []byte("a=p")) {
				t.Fatal("the host did not place the image on the new workspace")
			}
			draw(false)
			m.Resizing = true
			draw(true)
			m.Resizing = false
			draw(false)
			m.FocusedWindow = 0
			draw(true)
			m.FocusedWindow = 1
			draw(false)
			writePane(t, other, "\x1b_Ga=d,d=I,i=19,q=2\x1b\\")
			draw(true)
			if kp.HasPlacements() {
				t.Error("the host still tracks an image after the last deletion")
			}
		})
	}
}

func TestDeleteRemoteVideoPlacement(t *testing.T) {
	for _, target := range []string{"i,i=19", "I,i=19", "a", "A"} {
		t.Run(target, func(t *testing.T) {
			m, win := newScrollKittyOS(t, 0)
			kp := m.KittyPassthrough
			id := kp.getOrAllocateHostID(win.ID, 19)
			kp.remoteVideo[win.ID] = map[uint32]*remoteVideoState{id: {cols: 2, rows: 2}}
			writePane(t, win, "\x1b_Ga=d,d="+target+",q=2\x1b\\")
			if kp.HasPlacements() {
				t.Error("the video placement survived deletion")
			}
		})
	}
}
