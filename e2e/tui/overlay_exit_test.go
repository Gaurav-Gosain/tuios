package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

func sameCells(a, b tuitest.Screen) bool {
	cols, rows := a.Size()
	if c2, r2 := b.Size(); c2 != cols || r2 != rows {
		return false
	}
	for y := range rows {
		for x := range cols {
			p, q := a.Cell(x, y), b.Cell(x, y)
			if p.Content != q.Content || p.Fg != q.Fg || p.Bg != q.Bg {
				return false
			}
		}
	}
	return true
}

type exitRun struct {
	open   *slideScreen
	frames []*slideScreen
	mid    []int
	final  *slideScreen
}

func closePaletteFrames(t *testing.T, term *tuitest.Terminal, tape *hostTape, during func()) exitRun {
	t.Helper()
	if err := term.SendKeys(legacyCtrlP); err != nil {
		t.Fatalf("open the palette: %v", err)
	}
	waitPaletteOpen(t, term, "before the exit")
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("the palette never settled: %v", err)
	}
	mark := tape.mark(t, term)
	styled := term.SnapshotStyled()
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("send esc: %v", err)
	}
	if during != nil {
		deadline := time.Now().Add(2 * time.Second)
		for term.SnapshotStyled() == styled {
			if time.Now().After(deadline) {
				t.Fatalf("the screen never changed after esc\n%s", term.Snapshot())
			}
			time.Sleep(time.Millisecond)
		}
		during()
	}
	waitPaletteClosed(t, term, "after esc")
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("the screen never settled after the close: %v", err)
	}
	raw, full := tape.bytes()
	if full {
		t.Fatalf("the host tape filled up")
	}
	all := presentedScreens(raw, slideCols, slideRows, 0)
	after := presentedScreens(raw, slideCols, slideRows, mark)
	if len(after) == 0 || len(all) <= len(after) {
		t.Fatalf("no frame was presented around the close (%d before, %d after)", len(all)-len(after), len(after))
	}
	r := exitRun{open: all[len(all)-len(after)-1], frames: after, final: after[len(after)-1]}
	if !strings.Contains(r.open.Text(), paletteTitle) {
		t.Fatalf("the frame before the close does not show the palette\n%s", r.open.Text())
	}
	for i, f := range after {
		if !sameCells(f, r.open) && !sameCells(f, r.final) {
			r.mid = append(r.mid, i)
		}
	}
	return r
}

// TestOverlayFadesOut closes the command palette and reads every frame the
// client presented on the way out, decoded from the bytes it wrote.
//
//   - At motion full the palette fades out over the pane: at least three
//     presented frames fall between the open palette and the settled screen,
//     the first of them still shows the palette title, and once the title is
//     gone it does not come back. The last frame is the settled screen.
//   - At motion none the close is one frame: no frame falls between.
//   - Keys typed while the palette fades out go to the pane, every one of
//     them, and none to the closing palette.
//
// How this could pass wrongly, written down first:
//   - The frames in between could come from something else that moves, such
//     as the shell prompt. The none run is the negative control: the same
//     pane, the same close, and it must show no frame in between.
//   - The keys could be typed after the fade ended, which proves nothing. At
//     motion full they are typed only while the screen still shows the palette
//     title, after the close has begun to draw.
//   - A lost first key could still leave the command readable. The command is
//     echo with arithmetic, and only the whole command prints exit-42.
func TestOverlayFadesOut(t *testing.T) {
	runs := []struct{ name, level, extra string }{
		{name: "full", level: "full"},
		{name: "full-dim", level: "full", extra: "modal_dim = 40"},
		{name: "none", level: "none", extra: "modal_dim = 40"},
	}
	for _, run := range runs {
		t.Run(run.name, func(t *testing.T) {
			level := run.level
			var extra []string
			if run.extra != "" {
				extra = append(extra, run.extra)
			}
			term, tape, base := startSlideClient(t, level, extra...)
			dir := artifactDir(t)
			host := hostPalette(t, "")
			fades := level == "full"

			r := closePaletteFrames(t, term, tape, nil)
			savePNG(t, r.open, host, dir, "exit-open")
			savePNG(t, r.final, host, dir, "exit-final")
			t.Logf("%s: %d presented frames after esc, %d in between", run.name, len(r.frames), len(r.mid))
			if strings.Contains(r.final.Text(), paletteTitle) {
				t.Fatalf("the settled frame still shows the palette\n%s", r.final.Text())
			}
			if !fades {
				if len(r.mid) > 0 {
					savePNG(t, r.frames[r.mid[0]], host, dir, "exit-unexpected")
					t.Fatalf("with motion none %d frames fell between the open palette and the settled screen", len(r.mid))
				}
			} else {
				if len(r.mid) < 3 {
					t.Fatalf("only %d presented frames fell between the open palette and the settled screen; the close was a cut", len(r.mid))
				}
				for k, i := range r.mid {
					name := fmt.Sprintf("exit-%02d", k)
					savePNG(t, r.frames[i], host, dir, name)
					_ = os.WriteFile(filepath.Join(dir, name+".txt"), []byte(r.frames[i].Text()), 0o644)
				}
				if run.extra != "" {
					open, final := r.open.Cell(2, 3), r.final.Cell(2, 3)
					if open.Content != string(slideOldMark) || open.Fg == final.Fg {
						t.Fatalf("the pane behind the palette is not dimmed (%+v open, %+v settled); the scrim check sees nothing", open, final)
					}
					between := 0
					for _, i := range r.mid {
						if fg := r.frames[i].Cell(2, 3).Fg; fg != open.Fg && fg != final.Fg {
							between++
						}
					}
					t.Logf("frames with the scrim part way out: %d", between)
					if between == 0 {
						t.Fatalf("the scrim behind the palette went in one frame while the palette faded out")
					}
				}
				if !strings.Contains(r.frames[r.mid[0]].Text(), paletteTitle) {
					t.Fatalf("the first frame of the exit no longer shows the palette title; the exit did not start from the palette\n%s", r.frames[r.mid[0]].Text())
				}
				gone := false
				for _, i := range r.mid {
					has := strings.Contains(r.frames[i].Text(), paletteTitle)
					if gone && has {
						t.Fatalf("the palette title came back at frame %d after it was gone", i)
					}
					gone = gone || !has
				}
			}

			const typed = "echo exit-$((6*7))"
			var titleShown bool
			for range 3 {
				titleShown = false
				_ = closePaletteFrames(t, term, tape, func() {
					titleShown = strings.Contains(term.Screen().Text(), paletteTitle)
					if err := term.SendKeys(typed, tuitest.Enter); err != nil {
						t.Fatalf("type during the exit: %v", err)
					}
				})
				if err := term.WaitForText("exit-42", uiTimeout); err != nil {
					t.Fatalf("the keys typed while the palette closed never reached the pane: %v\n%s", err, term.Snapshot())
				}
				if titleShown || !fades {
					break
				}
				if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-slide", "-w", "0", "clear\n"); err != nil {
					t.Fatalf("clear the pane: %v\n%s", err, out)
				}
				if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), "exit-42") }, uiTimeout); err != nil {
					t.Fatalf("the pane never cleared: %v", err)
				}
			}
			saveArtifact(t, term, dir, "typed")
			t.Logf("%s: the palette title was on screen when the keys were typed: %v", run.name, titleShown)
			if fades && !titleShown {
				t.Fatalf("on three tries the fade had passed its middle before the keys went out, so this run proves nothing about keys during the exit")
			}
			if strings.Contains(term.Screen().Text(), paletteTitle) {
				t.Fatalf("the palette is on screen after the keys\n%s", term.Snapshot())
			}
			out, err := tuiosCLI(t, base, "capture-pane", "-s", "e2e-slide", "-w", "0")
			if err != nil {
				t.Fatalf("capture the pane: %v\n%s", err, out)
			}
			if !strings.Contains(out, "exit-42") || !strings.Contains(out, typed) {
				t.Fatalf("the pane does not hold the whole command and its answer:\n%s", out)
			}
		})
	}
}
