package tuie2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const tmlProbeRows = 40

func tmlProbeDoc() string {
	var rows []string
	for i := range tmlProbeRows {
		rows = append(rows, fmt.Sprintf(`{"k": "row-%d", "v": "%d"}`, i, i))
	}
	return `<tml version="1" title="Probe">
  <state>{"n": 0, "rows": [` + strings.Join(rows, ", ") + `]}</state>
  <col pad="1" gap="1">
    <row gap="2">
      <button key="a" on-press="set('state.n', state.n + 1)">Add one</button>
      <text>Count: <b>{state.n}</b></text>
    </row>
    <table id="rows" rows="state.rows" key="k">
      <column field="k" title="Key" w="fill"/>
      <column field="v" title="Value" w="8"/>
    </table>
  </col>
</tml>
`
}

func tmlProbeSession(t *testing.T, sess string, cols, rows int, env ...string) (*tuitest.Terminal, string, string) {
	t.Helper()
	term, base := start(t, startOpts{cols: cols, rows: rows, args: []string{"new", sess}, env: env})
	waitBoot(t, term)
	if out, err := tuiosCLI(t, base, "run-command", "--session", sess, "NewWindow"); err != nil {
		t.Fatalf("run-command NewWindow: %v\n%s", err, out)
	}
	waitWindowCount(t, term, 1, "the shell")
	return term, base, writeTMLDoc(t, base, "probe.tml", tmlProbeDoc())
}

func waitProbe(t *testing.T, term *tuitest.Terminal, what string) {
	t.Helper()
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return screenHas(s, "Add one", "Count: 0", "row-1")
	}, uiTimeout); err != nil {
		t.Fatalf("%s: the surface never drew: %v\n%s", what, err, term.Snapshot())
	}
}

func pressUntilCount(t *testing.T, term *tuitest.Terminal, want int) {
	t.Helper()
	text := fmt.Sprintf("Count: %d", want)
	waitUntil(t, "a press of a reaches the surface and shows "+text, uiTimeout, func() (bool, string) {
		if screenHas(term.Screen(), text) {
			return true, ""
		}
		if err := term.SendKeys("a"); err != nil {
			t.Fatalf("send a: %v", err)
		}
		if term.WaitForText(text, 600*time.Millisecond) == nil {
			return true, ""
		}
		return false, term.Snapshot()
	})
}

// TestTMLSurfaceFromAPaneTakesTheKeys opens a popup from a program in the
// shell, the way an agent shows a page. The popup takes the focus, so its
// key reaches it and not the shell behind it.
func TestTMLSurfaceFromAPaneTakesTheKeys(t *testing.T) {
	const sess = "e2e-tmlpanekeys"
	term, base, doc := tmlProbeSession(t, sess, 120, 36)
	enterTerminalMode(t, term)
	if out, err := tuiosCLI(t, base, "send-keys", "-s", sess, "-l", "clear; "+tuiosBin+" tml show "+doc+"\r"); err != nil {
		t.Fatalf("run tml show in the pane: %v\n%s", err, out)
	}
	waitProbe(t, term, "popup from the shell")
	pressUntilCount(t, term, 1)
	saveTMLFrame(t, term, "popup-from-pane")
	if strings.Contains(term.Screen().Text(), "$ a") {
		t.Fatalf("ASSERTION: the key went to the shell behind the popup\n%s", term.Snapshot())
	}
}

// TestTMLClickPressesInWindowMode clicks a button of a docked surface while the
// client is in window mode. The first click presses it.
func TestTMLClickPressesInWindowMode(t *testing.T) {
	const sess = "e2e-tmlwmclick"
	term, base, doc := tmlProbeSession(t, sess, 120, 36)
	if out, err := tuiosCLI(t, base, "tml", "show", doc, "--pane", "-s", sess); err != nil {
		t.Fatalf("tml show --pane: %v\n%s", err, out)
	}
	waitProbe(t, term, "docked surface")
	if !strings.Contains(term.Screen().Text(), "Window mode") {
		leaveTerminalMode(t, term)
	}
	col, row := tmlLocate(t, term, "Add one")
	mouseClick(t, term, col+1, row, tuitest.MouseLeft, 0)
	if err := term.WaitForText("Count: 1", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: one click in window mode did not press the button: %v\n%s", err, term.Snapshot())
	}
	saveTMLFrame(t, term, "wm-click")
}

// TestTMLWheelScrollsAnUnfocusedSurface turns the wheel over a docked surface
// while the shell has the focus. The surface under the pointer scrolls.
func TestTMLWheelScrollsAnUnfocusedSurface(t *testing.T) {
	const sess = "e2e-tmlwheel"
	term, base, doc := tmlProbeSession(t, sess, 120, 36)
	if out, err := tuiosCLI(t, base, "tml", "show", doc, "--pane", "-s", sess); err != nil {
		t.Fatalf("tml show --pane: %v\n%s", err, out)
	}
	waitProbe(t, term, "docked surface")
	if !strings.Contains(term.Screen().Text(), "Window mode") {
		leaveTerminalMode(t, term)
	}
	mouseClick(t, term, 5, 10, tuitest.MouseLeft, 0)
	col, row := tmlLocate(t, term, "row-4")
	wheelAt(t, term, col, row, tuitest.MouseWheelDown, 2)
	waitUntil(t, "the wheel over the unfocused surface scrolls its table", uiTimeout, func() (bool, string) {
		s := term.Screen()
		return !screenHas(s, "row-0") && screenHas(s, "row-6"), term.Snapshot()
	})
	if screenHas(term.Screen(), "Count: 1") {
		t.Fatalf("the wheel pressed a button\n%s", term.Snapshot())
	}
	saveTMLFrame(t, term, "wheel-unfocused")
}

// TestTMLHoverMarksTheButton moves the pointer over a button and off it while
// the shell has the focus. The button changes its look under the pointer and
// goes back after.
func TestTMLHoverMarksTheButton(t *testing.T) {
	const sess = "e2e-tmlhover"
	term, base, doc := tmlProbeSession(t, sess, 120, 36, "TERM=xterm-256color", "COLORTERM=truecolor")
	if out, err := tuiosCLI(t, base, "tml", "show", doc, "--pane", "-s", sess); err != nil {
		t.Fatalf("tml show --pane: %v\n%s", err, out)
	}
	waitProbe(t, term, "docked surface")
	if !strings.Contains(term.Screen().Text(), "Window mode") {
		leaveTerminalMode(t, term)
	}
	mouseClick(t, term, 5, 10, tuitest.MouseLeft, 0)
	col, row := tmlLocate(t, term, "Add one")
	bg := func() string { return fmt.Sprint(term.Screen().Cell(col+1, row).Bg) }
	rest := bg()
	mouseHover(t, term, col+1, row)
	waitUntil(t, "the button under the pointer changes its look", uiTimeout, func() (bool, string) {
		return bg() != rest, "background " + bg()
	})
	saveTMLFrame(t, term, "hover")
	mouseHover(t, term, col+1, row+6)
	waitUntil(t, "the button goes back when the pointer leaves", uiTimeout, func() (bool, string) {
		return bg() == rest, "background " + bg()
	})
}

// TestTMLSurfaceWaitsWhileThePersonTypes opens a surface from a background
// job while the person types in the shell. No typed key goes to the surface.
func TestTMLSurfaceWaitsWhileThePersonTypes(t *testing.T) {
	const sess = "e2e-tmltyping"
	term, _, doc := tmlProbeSession(t, sess, 120, 36)
	enterTerminalMode(t, term)
	runInShell(t, term, "(sleep 1; "+tuiosBin+" tml show "+doc+" --pane >/dev/null) & echo JOB-START''ED", "JOB-STARTED", uiTimeout)
	typed := 0
	for !screenHas(term.Screen(), "Add one") && typed < 60 {
		if err := term.SendKeys("x"); err != nil {
			t.Fatalf("send x: %v", err)
		}
		typed++
		pause(t, "a person types about ten keys a second", 100*time.Millisecond)
	}
	for range 5 {
		if err := term.SendKeys("x"); err != nil {
			t.Fatalf("send x: %v", err)
		}
		typed++
		pause(t, "a person types about ten keys a second", 100*time.Millisecond)
	}
	want := strings.Repeat("x", typed)
	waitUntil(t, "every typed key reached the shell", uiTimeout, func() (bool, string) {
		return strings.Contains(term.Screen().Text(), want), term.Snapshot()
	})
	if screenHas(term.Screen(), "Count: 1") {
		t.Fatalf("ASSERTION: a typed key pressed the surface\n%s", term.Snapshot())
	}
	saveTMLFrame(t, term, "typing-guard")
}

// TestTMLPopupFitsAfterAResize shrinks the terminal under an open popup. The
// popup fits the new screen, so its title row keeps the dock button.
func TestTMLPopupFitsAfterAResize(t *testing.T) {
	const sess = "e2e-tmlresize"
	term, base, doc := tmlProbeSession(t, sess, 120, 36)
	if out, err := tuiosCLI(t, base, "tml", "show", doc, "-s", sess); err != nil {
		t.Fatalf("tml show: %v\n%s", err, out)
	}
	waitProbe(t, term, "popup")
	if err := term.Resize(90, 28); err != nil {
		t.Fatalf("resize: %v", err)
	}
	waitUntil(t, "the popup title row keeps its dock button after the resize", uiTimeout, func() (bool, string) {
		s := term.Screen()
		_, rows := s.Size()
		for y := range rows {
			if l := s.Line(y); strings.Contains(l, "tuios tml show") {
				return strings.Contains(l, "dock"), term.Snapshot()
			}
		}
		return false, term.Snapshot()
	})
	saveTMLFrame(t, term, "resized")
}
