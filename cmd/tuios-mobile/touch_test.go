package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

type tablet struct {
	t    *testing.T
	tt   *ui.Tester
	b    *backend
	pane phone.Pane
}

func (r *touchRig) open(window, want string) *tablet {
	r.t.Helper()
	b, err := newBackend(r.dir, func() {})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() {
		for _, c := range b.conns {
			c.stop()
		}
	})
	app := phone.New(b, phone.Hooks{}, phone.Settings{})
	if !waitFor(20*time.Second, func() bool { m := b.Snapshot().Machines; return len(m) == 1 && m[0].Up() }) {
		r.t.Fatalf("the app does not connect: %+v", b.Snapshot().Machines)
	}
	tab := &tablet{t: r.t, b: b, tt: ui.NewTesterWith(app.View, 1280, 800, ui.TesterOptions{Dark: true})}
	app.SetTab(phone.TabTerminal)
	app.Open(phone.Route{Machine: "devbox", Session: "qa", Window: window, Title: "pane"}, false)
	tab.enlarge()
	b.mu.Lock()
	for p := range b.panes {
		if p.window == window {
			tab.pane = p
		}
	}
	b.mu.Unlock()
	if tab.pane == nil {
		r.t.Fatal("no pane opened")
	}
	if !tab.until(func() bool { return strings.Contains(tab.text(), want) }) {
		r.t.Fatalf("the app does not show %q:\n%s", want, tab.text())
	}
	return tab
}

func (tab *tablet) until(ok func() bool) bool {
	return waitFor(10*time.Second, func() bool {
		tab.tt.Frame()
		return ok()
	})
}

func (tab *tablet) enlarge() {
	tab.t.Helper()
	tab.tt.Frame()
	if _, ok := tab.tt.AccessNamed("Show all panes"); ok {
		return
	}
	if !tab.until(func() bool { _, ok := tab.tt.AccessNamed("Enlarge pane"); return ok }) {
		tab.t.Fatalf("the pane has no room to grow: %q", tab.tt.Texts())
	}
	if err := tab.tt.Click("Enlarge pane"); err != nil {
		tab.t.Fatal(err)
	}
	tab.tt.Advance(time.Second)
	tab.tt.Frame()
}

func (tab *tablet) text() string {
	var b strings.Builder
	for _, l := range tab.pane.Term().Frame().Lines {
		for _, run := range l.Runs {
			b.WriteString(run.Text)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func press(tt *ui.Tester, phase ui.TouchPhase, x, y float32) {
	at := ui.Point{X: x, Y: y}
	tt.Touch(1, phase, at)
	switch phase {
	case ui.TouchBegan:
		tt.FingerDown(at)
	case ui.TouchMoved:
		tt.FingerMove(at)
	default:
		tt.FingerUp(at)
	}
}

func (tab *tablet) drag(dy float32) {
	const steps = 30
	x, y := float32(500), float32(400)-dy/2
	step := func() {
		tab.tt.Advance(16 * time.Millisecond)
		time.Sleep(16 * time.Millisecond)
	}
	press(tab.tt, ui.TouchBegan, x, y)
	for i := 1; i <= steps; i++ {
		step()
		press(tab.tt, ui.TouchMoved, x, y+dy*float32(i)/steps)
		tab.tt.Frame()
	}
	for range steps {
		step()
		tab.tt.Frame()
	}
	press(tab.tt, ui.TouchEnded, x, y+dy)
	tab.tt.Frame()
}

const rowOnTablet = 20

var lineNumber = regexp.MustCompile(`line (\d{4})`)

func (tab *tablet) top() int {
	if m := lineNumber.FindStringSubmatch(tab.text()); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return -1
}

// TestFingerScrollsPrograms: a finger that drags over a pane scrolls the
// program in it by as many rows as it goes, up and back down, when the app
// opened the pane after the program started. The app draws a pane of 80
// columns on a tablet with rows of about rowOnTablet DIPs.
func TestFingerScrollsPrograms(t *testing.T) {
	r := newTouchRig(t)
	var text strings.Builder
	for i := range 2000 {
		text.WriteString("line " + strconv.Itoa(10000 + i)[1:] + "\n")
	}
	doc := filepath.Join(r.dir, "doc")
	if err := os.WriteFile(doc, []byte(text.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	r.run("new", "-d", "inner")
	log := strings.TrimSpace(r.run("new-window", "-s", "inner", "--print-id", "log", "--", "sh", "-c", "cat "+doc+"; exec sleep 600"))
	r.run("zoom-window", "-s", "inner", "-w", log, "--on")
	for _, c := range []struct {
		name, want string
		argv       []string
	}{
		{"less", "line 0500", []string{"less", "+500", doc}},
		{"lessmouse", "line 0500", []string{"less", "--mouse", "+500", doc}},
		{"vimmouse", "line 0500", []string{"vim", "-u", "NONE", "-N", "+set mouse=a scrolloff=0", "+500", doc}},
		{"history", "line 1999", []string{"sh", "-c", "cat " + doc + "; exec sleep 600"}},
		{"nested", "line 1999", []string{r.tuios, "attach", "inner"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := exec.LookPath(c.argv[0]); err != nil {
				t.Skip(err)
			}
			r.t = t
			tab := r.open(r.pane(c.name, c.want, c.argv...), c.want)
			mode := tab.pane.Term().WheelMode()
			start := tab.top()
			for _, way := range []int{1, -1} {
				from := tab.top()
				tab.drag(float32(way) * 10 * rowOnTablet)
				rows := 0
				if !tab.until(func() bool { rows = way * (from - tab.top()); return tab.top() >= 0 && rows >= 8 && rows <= 12 }) {
					t.Fatalf("a drag of 10 rows moved %d of the program's, from line %d, modes %+v\n%s", rows, start, mode, tab.text())
				}
				t.Logf("modes %+v: 10 rows of the finger moved %d", mode, rows)
			}
		})
	}
}
