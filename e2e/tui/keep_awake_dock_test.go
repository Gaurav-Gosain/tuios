package tuie2e

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	shotcapture "github.com/Gaurav-Gosain/tuios/internal/capture"
	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

const (
	awakeCupOn  = "\U000F0176"
	awakeCupOff = "\U000F06CA"
)

func awakeCup(term *tuitest.Terminal) (col, row int, lit, ok bool) {
	return cupIn(term.Screen())
}

func cupIn(s tuitest.Screen) (col, row int, lit, ok bool) {
	cols, rows := s.Size()
	row = rows - 1
	for x := range cols {
		switch s.Cell(x, row).Content {
		case awakeCupOn:
			return x, row, true, true
		case awakeCupOff:
			return x, row, false, true
		}
	}
	return -1, row, false, false
}

func hoverCup(t *testing.T, term *tuitest.Terminal, what, want string) {
	t.Helper()
	deadline := time.Now().Add(uiTimeout)
	for {
		col, row, _, ok := awakeCup(term)
		if ok {
			mouseHover(t, term, max(col-3, 0), row)
			mouseHover(t, term, col, row)
			if term.WaitForText(want, 1500*time.Millisecond) == nil {
				return
			}
		} else {
			mouseHover(t, term, 0, 0)
			_ = term.WaitFor(func(s tuitest.Screen) bool { _, _, _, ok := cupIn(s); return ok }, time.Second)
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: no %q\n%s", what, want, term.Snapshot())
		}
	}
}

func awakePNG(t *testing.T, s tuitest.Screen, dir, name string, r image.Rectangle) {
	t.Helper()
	p := shot.XTermPalette()
	g := shot.NewGrid(r.Dx(), r.Dy(), p.FG, p.BG)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := s.Cell(x, y)
			fg, bg := resolveCell(c.Fg, p, p.FG), resolveCell(c.Bg, p, p.BG)
			bgDefault := c.Bg.Kind == tuitest.ColorDefault
			if c.Reverse {
				fg, bg, bgDefault = bg, fg, false
			}
			cell := shot.Cell{Cluster: c.Content, Width: uint8(max(min(c.Width, 2), 0)), FG: fg, BG: bg,
				BGDefault: bgDefault, Bold: c.Bold, Faint: c.Faint, Italic: c.Italic}
			if cell.Cluster == " " {
				cell.Cluster = ""
			}
			g.Cells[y-r.Min.Y][x-r.Min.X] = cell
		}
	}
	regularPath, boldPath := frameFontPaths()
	if regularPath == "" {
		t.Logf("no JetBrainsMono Nerd Font here, so %s.png is not saved", name)
		return
	}
	regular, err1 := os.ReadFile(regularPath)
	bold, err2 := os.ReadFile(boldPath)
	if err1 != nil || err2 != nil {
		t.Logf("read the frame font: %v %v", err1, err2)
		return
	}
	f := shot.BuildFrame(shot.FrameSpec{Frame: "window", Title: "tuios", Padding: 28, Radius: 10, Shadow: true,
		Controls: "macos", Scale: 2, Font: shot.Font{Data: regular}, BoldFont: shot.Font{Data: bold}}, shot.FrameInputs{Palette: p})
	shotcapture.FillFallbacks(g, f)
	data, err := shot.Render(shot.FormatPNG, g, f)
	if err != nil {
		t.Fatalf("render %s: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".png"), data, 0o644); err != nil {
		t.Fatalf("save %s: %v", name, err)
	}
}

func dockEnd(term *tuitest.Terminal, width, height int) image.Rectangle {
	cols, rows := term.Screen().Size()
	return image.Rect(cols-width, rows-height, cols, rows)
}

func tooltipRect(term *tuitest.Terminal, first string) image.Rectangle {
	s := term.Screen()
	cols, rows := s.Size()
	for y := range rows {
		if x := strings.Index(s.Line(y), first); x >= 0 {
			x = len([]rune(s.Line(y)[:x]))
			return image.Rect(max(x-4, 0), max(y-3, 0), cols, rows)
		}
	}
	return dockEnd(term, 72, 6)
}

func keepAwakeJSON(t *testing.T, base string) map[string]any {
	t.Helper()
	out, err := tuiosCLI(t, base, "keep-awake", "--json")
	if err != nil {
		t.Fatalf("tuios keep-awake --json: %v\n%s", err, out)
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &st); err != nil {
		t.Fatalf("keep-awake --json: %v\n%s", err, out)
	}
	return st
}

func logindHolds() bool {
	if runtime.GOOS != "linux" || os.Getenv("TUIOS_E2E_FAKE_LOGIND") != "" {
		return false
	}
	if exec.Command("systemd-inhibit", "--list", "--no-pager").Run() != nil {
		return false
	}
	return exec.Command("systemd-inhibit", "--what=idle:sleep", "--who=tuios-e2e-probe",
		"--why=probe", "--mode=block", "true").Run() == nil
}

// TestKeepAwakeDockCup drives the keep-awake cup on the dock the way a person
// does. The cup starts muted. A click turns keep awake on (busy), plays the
// coffee animation and saves the mode. A pane that runs a command makes the
// daemon take the hold after the take delay, and the cup lights. A second
// click turns it off and the hold ends at once.
func TestKeepAwakeDockCup(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\nopen_default_window = true\nstart_in_terminal_mode = true\n\n"+
		"[appearance]\ntheme = \"catppuccin_mocha\"\n")
	holds := logindHolds()
	var env []string
	fakeLog := ""
	if !holds && runtime.GOOS == "linux" {
		t.Log("logind gives no inhibitor lock here, so a fake systemd-inhibit takes the hold")
		env, fakeLog = fakeInhibitor(t, true)
	}
	term := startIn(t, base, startOpts{daemonDefault: true, animations: true, env: env})
	dir := artifactDir(t)

	waitMutedCup(t, term)
	col, row, _, _ := awakeCup(term)
	off := term.Screen().Cell(col, row)
	mouseHover(t, term, 2, 2)
	saveArtifact(t, term, dir, "1-off")
	awakePNG(t, term.Screen(), dir, "1-off", dockEnd(term, 40, 1))

	hoverCup(t, term, "the tooltip of the muted cup", "Keep awake is off.")
	saveArtifact(t, term, dir, "2-tooltip-off")
	awakePNG(t, term.Screen(), dir, "2-tooltip-off", tooltipRect(term, "Keep awake is off."))

	col, row, _, _ = awakeCup(term)
	clickAt(t, term, col, row, 1)
	waitText(t, term, "the coffee animation", "Keep awake is on", "while a pane is busy")
	if !strings.Contains(term.Screen().Text(), "▀") {
		t.Fatalf("the coffee animation shows its caption but no shaded mug:\n%s", term.Screen().Text())
	}
	saveArtifact(t, term, dir, "3-animation")
	cols, rows := term.Screen().Size()
	card := image.Rect(cols/2-28, rows/2-11, cols/2+28, rows/2+11)
	for i := 0; i < 20 && strings.Contains(term.Screen().Text(), "while a pane is busy"); i++ {
		awakePNG(t, term.Screen(), dir, fmt.Sprintf("3-animation-%02d", i), card)
		pause(t, "space the animation frames out over its still frame and fade", 90*time.Millisecond)
	}
	waitGone(t, term, "the coffee animation after it ends", "while a pane is busy")
	if st := keepAwakeJSON(t, base); st["mode"] != "busy" {
		t.Fatalf("a click on the cup did not set busy: %v", st)
	}
	if data, err := os.ReadFile(configPathIn(base)); err != nil || !strings.Contains(string(data), `keep_awake = "busy"`) {
		t.Fatalf("config.toml does not hold the mode: %v\n%s", err, data)
	}
	waitTextOf(t, "the cup armed", uiTimeout, func() string { return term.Screen().Text() },
		func(string) bool { _, _, lit, ok := awakeCup(term); return ok && lit })

	pid := 0
	status := func() string { out, _ := tuiosCLI(t, base, "keep-awake"); return out }
	if holds {
		pid = daemonPID(t, base)
		waitInhibitors(t, pid, 0, "keep awake armed, no pane busy", status)
	}
	if fakeLog != "" {
		waitFakeHolds(t, fakeLog, 0, "keep awake armed, no pane busy")
	}
	typeLine(t, term, `printf '\033]133;C\007'; sleep 30`)
	waitTextOf(t, "the cup lit while a pane runs a command", 15*time.Second, func() string { return term.Screen().Text() },
		func(string) bool {
			x, y, lit, ok := awakeCup(term)
			if !ok || !lit {
				return false
			}
			c := term.Screen().Cell(x, y)
			return c.Bg != off.Bg || c.Reverse != off.Reverse
		})
	if st := keepAwakeJSON(t, base); st["held"] != true || st["busy"] != float64(1) {
		t.Fatalf("one pane runs a command, keep-awake shows %v", st)
	}
	if holds {
		waitInhibitors(t, pid, 1, "a pane runs a command", status)
	}
	if fakeLog != "" {
		waitFakeHolds(t, fakeLog, 1, "a pane runs a command")
	}
	mouseHover(t, term, 2, 2)
	waitGone(t, term, "the tooltip after the pointer left the cup", "Click to turn it off.")
	saveArtifact(t, term, dir, "4-held")
	awakePNG(t, term.Screen(), dir, "4-held", dockEnd(term, 40, 1))
	hoverCup(t, term, "the tooltip of the lit cup", "The computer stays awake now: 1 pane is busy")
	saveArtifact(t, term, dir, "5-tooltip-held")
	awakePNG(t, term.Screen(), dir, "5-tooltip-held", tooltipRect(term, "Keep awake is on while"))

	col, row, _, _ = awakeCup(term)
	clickAt(t, term, col, row, 1)
	if holds {
		waitInhibitors(t, pid, 0, "keep awake turned off", status)
	}
	if fakeLog != "" {
		waitFakeHolds(t, fakeLog, 0, "keep awake turned off")
	}
	waitTextOf(t, "the cup muted again", uiTimeout, func() string { return term.Screen().Text() },
		func(string) bool { _, _, lit, ok := awakeCup(term); return ok && !lit })
	if st := keepAwakeJSON(t, base); st["mode"] != "off" || st["held"] == true {
		t.Fatalf("a second click did not turn keep awake off: %v", st)
	}
	saveArtifact(t, term, dir, "6-off-again")
}

func fakeInhibitor(t *testing.T, works bool) ([]string, string) {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "holds.log")
	script := "#!/bin/sh\necho 'Failed to connect to bus: No such file or directory' >&2\nexit 1\n"
	if works {
		script = "#!/bin/sh\nfor a; do last=$a; done\necho \"start $last\" >> '" + logPath + "'\n\"$last\"\necho \"end $last\" >> '" + logPath + "'\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "systemd-inhibit"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return []string{"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")}, logPath
}

func fakeHolds(logPath string) int {
	data, _ := os.ReadFile(logPath)
	n := 0
	for line := range strings.Lines(string(data)) {
		switch {
		case strings.HasPrefix(line, "start ") && strings.HasSuffix(strings.TrimSpace(line), "/cat"):
			n++
		case strings.HasPrefix(line, "end ") && strings.HasSuffix(strings.TrimSpace(line), "/cat"):
			n--
		}
	}
	return n
}

func waitFakeHolds(t *testing.T, logPath string, want int, why string) {
	t.Helper()
	waitTextOf(t, fmt.Sprintf("%d fake systemd-inhibit holds: %s", want, why), uiTimeout,
		func() string { data, _ := os.ReadFile(logPath); return string(data) },
		func(string) bool { return fakeHolds(logPath) == want })
}

func TestKeepAwakeCupSaysItCannotHold(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the fake systemd-inhibit stands in for logind, which only Linux uses")
	}
	base := t.TempDir()
	writeConfig(t, base, "[startup]\ndaemon = true\nopen_default_window = true\nstart_in_terminal_mode = true\n\n"+
		"[appearance]\ntheme = \"catppuccin_mocha\"\n")
	env, _ := fakeInhibitor(t, false)
	term := startIn(t, base, startOpts{daemonDefault: true, animations: true, env: env})
	dir := artifactDir(t)

	waitMutedCup(t, term)
	hoverCup(t, term, "the tooltip of the muted cup", "Keep awake is off.")
	col, row, _, _ := awakeCup(term)
	clickAt(t, term, col, row, 1)
	waitText(t, term, "the error notice", "Keep awake cannot hold the computer awake")
	waitGone(t, term, "the coffee animation, which must not say keep awake is on", "while a pane is busy")
	st := keepAwakeJSON(t, base)
	if st["held"] == true || !strings.Contains(fmt.Sprint(st["error"]), "Failed to connect to bus") {
		t.Fatalf("keep awake without an inhibitor shows %v, want no hold and the systemd-inhibit error", st)
	}
	saveArtifact(t, term, dir, "1-failed")
	if err := term.SendKeys("\x1b"); err != nil {
		t.Fatal(err)
	}
	waitTextOf(t, "the cup back on the dock after esc closes the error notice", uiTimeout, func() string { return term.Screen().Text() },
		func(string) bool { _, _, _, ok := awakeCup(term); return ok })
	hoverCup(t, term, "the tooltip of the failed cup", "The computer is not held awake")
	saveArtifact(t, term, dir, "2-tooltip-failed")
	awakePNG(t, term.Screen(), dir, "2-tooltip-failed", tooltipRect(term, "Keep awake is on while"))
}

func waitMutedCup(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	waitTextOf(t, "the muted keep-awake cup on the dock, once the startup notice is gone", 30*time.Second,
		func() string { return term.Screen().Text() },
		func(string) bool { _, _, lit, ok := awakeCup(term); return ok && !lit })
}
