package tuie2e

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestRailFileDragToTheDesktop plays the terminal's side of the desktop
// bridge while a row of the rail's files section is dragged. The drag is
// tuios's own until the terminal reports its drag gesture. Then tuios hands it
// to the terminal, the way a drag from yazi in a pane goes out: it offers the
// file as text/uri-list and text/plain, with the data sent ahead, and starts
// the drag. The terminal then carries it: a drop on a pane pastes the path by
// the usual rules, and a drop on another window is served from the data tuios
// sent.
//
// How this could pass wrongly, written down first:
//   - the paste could be tuios's own in-window drop, with the terminal out of
//     the loop. The test releases no mouse button in that round: only the
//     terminal's drop message can deliver the paste.
//   - the offer could go out before the terminal saw a gesture, which the
//     terminal refuses. The test holds the row past tuios's own threshold
//     and checks no offer was written before it types the gesture.
//   - the data request could be answered from a pane. No pane offers drags
//     here: the answer can only come from the rail's own data.
//   - a button released before the terminal starts the drag could drop
//     nothing, or drop twice. The reader must get exactly one paste.
//   - a client over ssh could still offer. That round types the same gesture
//     and checks no offer and that the in-window drop still lands.
//
// Negative controls: with the fileDragToDesktop call cut from onHostGesture,
// the first two rounds fail: no offer. With the railDragTakeBack call cut
// from FileDragRelease, the release round fails: the drag is never taken back. See
// NEGATIVE_CONTROLS.md.
func TestRailFileDragToTheDesktop(t *testing.T) {
	requireReal(t, "the emulated terminal side of the bridge")
	dir, err := os.MkdirTemp("/tmp", "raildnd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	const name = "rail-file.txt"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("payload from the rail\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := "file://" + path + "\r\n"
	b64 := base64.RawStdEncoding.EncodeToString
	want := "\x1b[200~" + path + " \x1b[201~"
	offer := osc72("t=o:o=1:x=0:y=0:X=0:Y=0:m=0;text/uri-list text/plain")
	cdHere := "cd " + dir + " && printf '\\033]7;file://%s\\033\\\\' \"$PWD\"; "

	board := func(t *testing.T, env []string) (*tuitest.Terminal, string, string) {
		t.Helper()
		term, base, session, left, right := dndBoardEnv(t, deskConfig, env)
		out := filepath.Join(base, "pasted")
		runInPane(t, base, session, left, cdHere+"echo LEFT''READY", "LEFTREADY")
		runInPane(t, base, session, right, cdHere+readerPane(out), "SINKREADY")
		if out, err := tuiosCLI(t, base, "run-command", "-s", session, "Action", "prefix_toggle_sidebar"); err != nil {
			t.Fatalf("open the rail: %v\n%s", err, out)
		}
		if err := term.WaitForText(name, uiTimeout); err != nil {
			t.Fatalf("the files section never listed %s: %v\n%s", name, err, term.Snapshot())
		}
		return term, base, session
	}
	register := func(t *testing.T, term *tuitest.Terminal) {
		t.Helper()
		waitHostWrote(t, term, osc72("t=q"), "the probe")
		if err := term.Type(osc72("t=q")); err != nil {
			t.Fatal(err)
		}
		waitHostWrote(t, term, "\x1b]72;t=o:x=1", "the registration")
	}
	typeHost := func(t *testing.T, term *tuitest.Terminal, bodies ...string) {
		t.Helper()
		for _, body := range bodies {
			if err := term.Type(osc72(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	readerAt := func(t *testing.T, base, session string) (int, int) {
		t.Helper()
		rects := waitForSettledGeometryIn(t, base, session, 2)
		r := rects[0]
		if rects[1].X > r.X {
			r = rects[1]
		}
		return r.X + r.Width/2, r.Y + r.Height/2
	}
	holdInRail := func(t *testing.T, term *tuitest.Terminal) (int, int) {
		t.Helper()
		col, row, ok := findOnGrid(term.Screen(), name)
		if !ok {
			t.Fatalf("no row for %s:\n%s", name, term.Snapshot())
		}
		mousePress(t, term, col, row, tuitest.MouseLeft, 0)
		for _, dx := range []int{2, 5, 8} {
			mouseMotion(t, term, col+dx, row, tuitest.MouseLeft, 0)
		}
		return col + 8, row
	}
	gesture := func(t *testing.T, term *tuitest.Terminal, col, row int) {
		t.Helper()
		typeHost(t, term, fmt.Sprintf("t=o:x=%d:y=%d:X=%d:Y=%d", col, row, col*8, row*16))
	}
	art := artifactDir(t)
	frame := func(t *testing.T, term *tuitest.Terminal, name string) {
		t.Helper()
		saveArtifact(t, term, art, name)
		savePNG(t, term.Screen(), shot.XTermPalette(), art, name)
	}
	pasted := func(t *testing.T, base string) string {
		t.Helper()
		return waitFile(t, filepath.Join(base, "pasted"), func(s string) bool { return strings.Contains(s, "\x1b[201~") }, "the reader never got the paste")
	}

	t.Run("a row becomes the desktop's drag at the terminal's gesture", func(t *testing.T) {
		term, base, session := board(t, nil)
		register(t, term)
		px, py := readerAt(t, base, session)

		hx, hy := holdInRail(t, term)
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			return strings.Contains(s.Text(), name+"  Move it to a pane. Esc cancels.") || strings.Contains(hostWrote(term), offer)
		}, uiTimeout); err != nil {
			t.Fatalf("the row never showed tuios's own drag label: %v\n%s", err, term.Snapshot())
		}
		if strings.Contains(hostWrote(term), offer) {
			t.Fatalf("the client offered the drag before the terminal saw the gesture:\n%q", hostWrote(term))
		}
		frame(t, term, "held-in-the-rail")
		gesture(t, term, hx, hy)
		waitHostWrote(t, term, offer, "the offer")
		for _, part := range []string{osc72("t=p:m=0;" + b64([]byte(uri))), osc72("t=p:x=1:m=0;" + b64([]byte(path))), osc72("t=P:x=-1")} {
			waitHostWrote(t, term, part, "the drag start")
		}
		typeHost(t, term, "t=E;OK",
			fmt.Sprintf("t=m:x=%d:y=%d:X=%d:Y=%d:o=1;text/uri-list text/plain", px-2, py, (px-2)*8, py*16),
			fmt.Sprintf("t=m:x=%d:y=%d:X=%d:Y=%d:o=1;text/uri-list text/plain", px, py, px*8, py*16))
		if err := term.WaitForText(name+" from the files section", uiTimeout); err != nil {
			t.Fatalf("the drag label never named the row over the pane: %v\n%s", err, term.Snapshot())
		}
		frame(t, term, "carried-by-the-terminal")
		typeHost(t, term, fmt.Sprintf("t=M:x=%d:y=%d:X=%d:Y=%d:o=1;text/uri-list text/plain", px, py, px*8, py*16))
		if got := pasted(t, base); got != want {
			t.Errorf("the reader got %q, want %q", got, want)
		}
		waitHostWrote(t, term, osc72("t=r:o=1:x=0:y=0"), "the end of the drop")
		typeHost(t, term, "t=e:x=4:y=0")
		frame(t, term, "after-the-drop")

		hx, hy = holdInRail(t, term)
		gesture(t, term, hx, hy)
		waitUntil(t, "the second drag is offered", uiTimeout, func() (bool, string) {
			return strings.Count(hostWrote(term), offer) >= 2, hostWrote(term)
		})
		typeHost(t, term, "t=E;OK", "t=m:x=-1:y=-1", "t=e:x=1:y=0", "t=e:x=3", "t=e:x=5:y=0")
		waitHostWrote(t, term, osc72("t=e:x=0:y=0:m=0;"+b64([]byte(uri))), "the data for the other window")
		typeHost(t, term, "t=e:x=4:y=0")
		stayTrue(t, "a drop on another window leaves the reader as it was", 300*time.Millisecond, func() (bool, string) {
			got, _ := os.ReadFile(filepath.Join(base, "pasted"))
			return string(got) == want, string(got)
		})
	})

	t.Run("a button released before the terminal starts the drag drops in the window", func(t *testing.T) {
		term, base, session := board(t, nil)
		register(t, term)
		px, py := readerAt(t, base, session)
		hx, hy := holdInRail(t, term)
		gesture(t, term, hx, hy)
		waitHostWrote(t, term, offer, "the offer")
		mouseMotion(t, term, px, py, tuitest.MouseLeft, 0)
		mouseRelease(t, term, px, py, tuitest.MouseLeft, 0)
		waitHostWrote(t, term, osc72("t=E:y=-1"), "the drag taken back")
		if got := pasted(t, base); got != want {
			t.Errorf("the reader got %q, want %q", got, want)
		}
		typeHost(t, term, "t=E;EINVAL")
		stayTrue(t, "the reader gets one drop only", 300*time.Millisecond, func() (bool, string) {
			got, _ := os.ReadFile(filepath.Join(base, "pasted"))
			return string(got) == want, string(got)
		})
	})

	t.Run("over ssh the row stays in the window", func(t *testing.T) {
		term, base, session := board(t, []string{"SSH_CONNECTION=10.0.0.2 51000 10.0.0.1 22"})
		px, py := readerAt(t, base, session)
		hx, hy := holdInRail(t, term)
		gesture(t, term, hx, hy)
		mouseMotion(t, term, px, py, tuitest.MouseLeft, 0)
		mouseRelease(t, term, px, py, tuitest.MouseLeft, 0)
		if got := pasted(t, base); got != want {
			t.Errorf("the reader got %q, want %q", got, want)
		}
		if strings.Contains(hostWrote(term), "\x1b]72;") {
			t.Errorf("a client inside ssh spoke the protocol:\n%q", hostWrote(term))
		}
	})
}
