package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const quickLookCursorDoc = `# Cursor notes

The first paragraph of the notes.

The second paragraph.
`

// TestQuickLookCursorInMarkdown opens a Markdown file in quick look and goes
// inside it. A cursor shows on the rendered text, and the hidden terminal
// cursor is parked on it. j moves it down a row, l to the right, and v e y
// copies the word under it. The artifact is the frame quick-look-md-cursor.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - with drawQuickLookMDCursor not called, the test fails at "no cursor on
//     the Markdown text".
//   - with the Markdown case of quickLookMDCursorMove cut from
//     QuickLookCursorMove, the test fails at "j did not move the cursor".
func TestQuickLookCursorInMarkdown(t *testing.T) {
	out := &lockedBuffer{}
	term, dir := quickLookListed(t, []string{"TUIOS_KITTY_GRAPHICS=0"}, out)
	if err := os.WriteFile(filepath.Join(dir, "zcursor.md"), []byte(quickLookCursorDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	railLists(t, term, "the rail did not list zcursor.md", []string{"zcursor.md"}, nil)
	quickLookFocusRail(t, term, "zcursor.md")
	sendKeys(t, term, " ")
	railLists(t, term, "space did not show zcursor.md", []string{"The first paragraph"}, nil)
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside", []string{"Inside the file", "select", "copy mode"}, nil)
	hc, hr := mustFind(t, term, "Cursor notes")
	cursorOn := func(why string, col, row int) {
		t.Helper()
		var got string
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			cx, cy, _ := s.Cursor()
			here, next := s.Cell(col, row), s.Cell(col+1, row)
			got = fmt.Sprintf("terminal cursor at %d,%d, want %d,%d; bg %+v beside %+v", cx, cy, col, row, here.Bg, next.Bg)
			return cx == col && cy == row && here.Bg != next.Bg
		}, uiTimeout); err != nil {
			saveCockpitFrames(t, term, "quick-look-md-cursor-missing")
			s := term.Screen()
			for y := row - 1; y <= row+1; y++ {
				var line []string
				for x := col - 4; x < col+8; x++ {
					c := s.Cell(x, y)
					line = append(line, fmt.Sprintf("%q:%d/%d,%d,%d", c.Content, c.Bg.Kind, c.Bg.Index, c.Bg.R, c.Bg.G))
				}
				t.Logf("row %d: %s", y, strings.Join(line, " "))
			}
			t.Fatalf("ASSERTION: %s: %s: %v\n%s", why, got, err, term.Snapshot())
		}
	}
	cursorOn("no cursor on the Markdown text", hc, hr)
	pc, pr := mustFind(t, term, "The first paragraph")
	sendKeys(t, term, "j")
	cursorOn("j did not move the cursor", pc, pr)
	saveCockpitFrames(t, term, "quick-look-md-cursor")
	for range len("The ") {
		sendKeys(t, term, "l")
	}
	cursorOn("l did not move the cursor", pc+len("The "), pr)
	from := len(clipboardWrites(out))
	sendKeys(t, term, "v", "e", "y")
	if got := rawWrite(t, term, out, from, "ASSERTION: v e y in the Markdown"); got != "first" {
		t.Fatalf("ASSERTION: v e y in the Markdown copied %q, want %q", got, "first")
	}
	alive(t, term, "after the Markdown cursor")
}

var quickLookFrameNo = regexp.MustCompile(`Frame (\d+) of 5`)

// TestQuickLookPlaysAGIF opens a GIF of five frames, goes inside and presses
// space. The frames go on without a key, and each new frame is a new picture
// placed on the host. Space again pauses: the frame stays and no picture is
// placed. The playback also stops while the terminal has lost focus, and when
// the preview closes. The artifact is the frame quick-look-gif-play.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - with quickLookPlayKey not called, space closes the preview and the
//     test fails at "space did not play the GIF".
//   - with p.on = false cut from quickLookPlayStop, the test fails at "space
//     did not pause".
//   - with the HostLooking check cut from quickLookPlayVisible, the test
//     fails at "the GIF went on while the terminal had no focus".
func TestQuickLookPlaysAGIF(t *testing.T) {
	out := &lockedBuffer{}
	term, dir := quickLookListed(t, nil, out)
	if err := os.WriteFile(filepath.Join(dir, "zspin.gif"), quickLookSpinGIF(t, 5), 0o600); err != nil {
		t.Fatal(err)
	}
	railLists(t, term, "the rail did not list zspin.gif", []string{"zspin.gif"}, nil)
	quickLookFocusRail(t, term, "zspin.gif")
	sendKeys(t, term, " ")
	railLists(t, term, "the GIF did not show", []string{"Frame 1 of 5"}, nil)
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside", []string{"Inside the file", "space play"}, nil)
	placed := func() int { return len(kittyPlaceRe.FindAllString(out.String(), -1)) }
	frame := func() string {
		if m := quickLookFrameNo.FindStringSubmatch(term.Screen().Text()); m != nil {
			return m[1]
		}
		return ""
	}
	sendKeys(t, term, " ")
	seen := map[string]bool{}
	waitUntil(t, "space did not play the GIF", uiTimeout, func() (bool, string) {
		seen[frame()] = true
		return len(seen) >= 5 && seen["1"], fmt.Sprintf("frames seen %v\n%s", seen, term.Snapshot())
	})
	railLists(t, term, "the hint did not turn to pause", []string{"space pause"}, nil)
	saveCockpitFrames(t, term, "quick-look-gif-play", hostPictures(t, []byte(out.String()))...)

	still := func(why string) {
		t.Helper()
		_ = term.WaitStable(uiTimeout)
		f, n := frame(), placed()
		stayTrue(t, why, time.Second, func() (bool, string) {
			return frame() == f && placed() == n, fmt.Sprintf("frame %s then %s, placements %d then %d", f, frame(), n, placed())
		})
	}
	sendKeys(t, term, " ")
	railLists(t, term, "space did not pause", []string{"space play"}, nil)
	still("the GIF went on while paused")

	sendKeys(t, term, " ")
	n := placed()
	waitUntil(t, "space did not play again", uiTimeout, func() (bool, string) {
		return placed() > n+2, fmt.Sprintf("placements %d then %d", n, placed())
	})
	if err := term.Type("\x1b[O"); err != nil {
		t.Fatal(err)
	}
	still("the GIF went on while the terminal had no focus")
	if err := term.Type("\x1b[I"); err != nil {
		t.Fatal(err)
	}
	n = placed()
	waitUntil(t, "the GIF did not go on with the focus back", uiTimeout, func() (bool, string) {
		return placed() > n+2, fmt.Sprintf("placements %d then %d", n, placed())
	})

	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not leave the file", nil, []string{"Inside the file"})
	sendKeys(t, term, tuitest.Esc)
	railLists(t, term, "esc did not close the preview", nil, []string{"Frame "})
	n = placed()
	stayTrue(t, "the GIF went on after the preview closed", time.Second, func() (bool, string) {
		return placed() == n, fmt.Sprintf("placements %d then %d", n, placed())
	})
	if strings.Contains(term.Screen().Text(), "Frame ") {
		t.Fatalf("the preview is still open\n%s", term.Snapshot())
	}
	alive(t, term, "after the GIF")
}

var quickLookFilmClock = regexp.MustCompile(`(\d+:\d\d)  `)

// TestQuickLookPlaysAFilm opens a film, goes inside and presses space. The
// clock on the bar goes on and new frames are placed on the host, read by
// ffmpeg in runs. Space again pauses, and nothing more is placed.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - with previewPlay not called from previewOpened, the reply has no frames
//     and the test fails at "space did not play the film".
func TestQuickLookPlaysAFilm(t *testing.T) {
	out := &lockedBuffer{}
	term := quickLookFilmStart(t, nil, out)
	sendKeys(t, term, " ")
	railLists(t, term, "the film did not show", []string{"0:01  "}, nil)
	sendKeys(t, term, tuitest.Tab)
	railLists(t, term, "tab did not go inside", []string{"Inside the file", "space play"}, nil)
	placed := func() int { return len(kittyPlaceRe.FindAllString(out.String(), -1)) }
	clock := func() string {
		if m := quickLookFilmClock.FindStringSubmatch(term.Screen().Text()); m != nil {
			return m[1]
		}
		return ""
	}
	n := placed()
	sendKeys(t, term, " ")
	seen := map[string]bool{}
	waitUntil(t, "space did not play the film", uiTimeout, func() (bool, string) {
		seen[clock()] = true
		return len(seen) >= 3 && placed() > n+5, fmt.Sprintf("clocks seen %v, placements %d then %d\n%s", seen, n, placed(), term.Snapshot())
	})
	if !strings.Contains(out.String(), "t=t,") {
		t.Errorf("ASSERTION: the film frames did not go to the terminal as files")
	}
	saveCockpitFrames(t, term, "quick-look-film-play", hostPictures(t, []byte(out.String()))...)
	stills := func() int { return strings.Count(out.String(), "a=t,f=100") }
	s0 := stills()
	sendKeys(t, term, " ")
	railLists(t, term, "space did not pause the film", []string{"space play"}, nil)
	waitUntil(t, "the paused film kept no still of its own", uiTimeout, func() (bool, string) {
		return stills() > s0, fmt.Sprintf("still pictures %d then %d", s0, stills())
	})
	_ = term.WaitStable(uiTimeout)
	c, n := clock(), placed()
	stayTrue(t, "the film went on while paused", time.Second, func() (bool, string) {
		return clock() == c && placed() == n, fmt.Sprintf("clock %s then %s, placements %d then %d", c, clock(), n, placed())
	})
	sendKeys(t, term, tuitest.Esc, tuitest.Esc)
	if err := term.WaitFor(func(tuitest.Screen) bool {
		return len(hostPictures(t, []byte(out.String()))) == 0 && strings.Contains(out.String(), "\x1b_Ga=d,d=i,i=")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: closing the film did not take its picture down: %v", err)
	}
	alive(t, term, "after the film")
}
