package main

import (
	"fmt"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

type fitRig struct {
	*touchRig
	file, window string
	app          *phone.App
	tab          *tablet
}

func newFitRig(t *testing.T) *fitRig {
	r := &fitRig{touchRig: newTouchRig(t)}
	r.file = filepath.Join(r.dir, "sizes")
	r.window = r.pane("sizes", "ready", "sh", "-c", "trap 'stty size >>"+r.file+"' WINCH; stty size >>"+r.file+"; echo ready; while :; do sleep 0.05; done")
	return r
}

func (r *fitRig) sizes() []string {
	data, _ := os.ReadFile(r.file)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func (r *fitRig) size() string { s := r.sizes(); return s[len(s)-1] }

func (r *fitRig) frames(d time.Duration) {
	if r.tab == nil {
		time.Sleep(d)
		return
	}
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(16 * time.Millisecond) {
		r.tab.tt.Advance(16 * time.Millisecond)
		r.tab.tt.Frame()
	}
}

func (r *fitRig) want(what string, ok func(string) bool) string {
	r.t.Helper()
	if !waitFor(8*time.Second, func() bool {
		if r.tab != nil {
			r.tab.tt.Frame()
		}
		return ok(r.size())
	}) {
		r.t.Fatalf("%s: the sizes are %q", what, r.sizes())
	}
	r.frames(600 * time.Millisecond)
	if !ok(r.size()) {
		r.t.Fatalf("%s does not last: %q", what, r.sizes())
	}
	return r.size()
}

func (r *fitRig) is(what, size string) {
	r.t.Helper()
	r.want(what+", want "+size, func(s string) bool { return s == size })
}

func (r *fitRig) show(w, h float32) {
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
	r.app = phone.New(b, phone.Hooks{}, loadSettings(r.dir))
	if !waitFor(20*time.Second, func() bool { m := b.Snapshot().Machines; return len(m) == 1 && m[0].Up() }) {
		r.t.Fatalf("the app does not connect: %+v", b.Snapshot().Machines)
	}
	r.tab = &tablet{t: r.t, b: b, tt: ui.NewTesterWith(r.app.View, w, h, ui.TesterOptions{Dark: true})}
	r.tab.tt.SetInsets(24, 0, 16, 0)
	r.frames(100 * time.Millisecond)
}

func (r *fitRig) enter() {
	r.app.SetTab(phone.TabTerminal)
	r.frames(100 * time.Millisecond)
	r.app.Open(phone.Route{Machine: "devbox", Session: "qa", Window: r.window, Title: "sizes"}, false)
	r.frames(100 * time.Millisecond)
}

func (r *fitRig) touch() {
	press(r.tab.tt, ui.TouchBegan, 500, 200)
	r.tab.tt.Frame()
	press(r.tab.tt, ui.TouchEnded, 500, 200)
	r.tab.tt.Frame()
}

func (r *fitRig) desktop() io.Writer {
	r.t.Helper()
	cmd := exec.Command("script", "-qfc", "stty cols 200 rows 60; exec "+r.tuios+" attach qa", "/dev/null")
	cmd.Env, cmd.Dir = append(r.env, "TERM=xterm-256color"), r.dir
	in, err := cmd.StdinPipe()
	if err != nil {
		r.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return in
}

func rowsOf(size string) (rows, cols int) {
	_, _ = fmt.Sscan(size, &rows, &cols)
	return rows, cols
}

// TestTabletFitsThePane: a pane that the app shows has the size of its room
// there, also with the keyboard open and after a turn of the tablet. It takes
// one step for each of them, and has its earlier size when the person leaves.
func TestTabletFitsThePane(t *testing.T) {
	r := newFitRig(t)
	home := r.size()
	r.show(1280, 800)
	r.enter()
	halves := r.want("the pane opens", func(s string) bool { return s != home })
	before := len(r.sizes())
	r.tab.enlarge("sizes")
	full := r.want("the pane grows", func(s string) bool { return s != halves })
	if n := len(r.sizes()) - before; n != 1 {
		t.Fatalf("the pane grew in %d sizes: %q", n, r.sizes())
	}
	rows, cols := rowsOf(full)
	if dir := os.Getenv("LIVE_FRAMES"); dir != "" {
		out, _ := os.Create(filepath.Join(dir, "fit.png"))
		_ = png.Encode(out, r.tab.tt.Image())
		_ = out.Close()
	}
	if cols < 80 || rows < 30 {
		t.Fatalf("the room of the tablet is %d by %d", cols, rows)
	}
	steps := len(r.sizes())
	for low := float32(16); low <= 316; low += 20 {
		r.tab.tt.SetInsets(24, 0, low, 0)
		r.frames(16 * time.Millisecond)
	}
	typing := r.want("the keyboard opens", func(s string) bool { return s != full })
	if left, wide := rowsOf(typing); wide != cols || rows-left < 12 || rows-left > 18 {
		t.Fatalf("the keyboard took the pane from %s to %s", full, typing)
	}
	r.tab.tt.SetInsets(24, 0, 16, 0)
	r.is("the keyboard closes", full)
	if n := len(r.sizes()) - steps; n != 2 {
		t.Fatalf("the keyboard opened and closed in %d sizes: %q", n, r.sizes())
	}
	r.tab.tt.Resize(800, 1280)
	turned := r.want("the tablet turns", func(s string) bool { return s != full })
	if high, wide := rowsOf(turned); high <= rows || wide >= cols {
		t.Fatalf("the turn took the pane from %s to %s", full, turned)
	}
	r.tab.tt.Resize(1280, 800)
	r.is("the tablet turns back", full)
	r.tab.tt.Back()
	r.is("Back shows all panes again", halves)
	r.app.SetTab(phone.TabMore)
	r.is("the person leaves", home)
}

// TestTheDeviceInUseSizesThePane: with a desktop on the same session, the
// size goes to the one that the person used last. A tablet that only shows
// the pane takes nothing, and one that loses its link lets go.
func TestTheDeviceInUseSizesThePane(t *testing.T) {
	r := newFitRig(t)
	keys := r.desktop()
	home := r.size()
	desk := r.want("the desktop attaches", func(s string) bool { return s != home })
	time.Sleep(1200 * time.Millisecond)
	r.show(1280, 800)
	r.enter()
	full := r.want("the pane opens on the tablet", func(s string) bool { return s != desk })
	time.Sleep(1200 * time.Millisecond)
	if _, err := io.WriteString(keys, "x"); err != nil {
		t.Fatal(err)
	}
	r.is("the person types at the desktop", desk)
	steps := len(r.sizes())
	r.frames(3 * time.Second)
	if len(r.sizes()) != steps {
		t.Fatalf("nobody did anything, and the pane went %q", r.sizes()[steps:])
	}
	r.touch()
	r.is("a touch on the tablet", full)
	r.tab.b.SetAway(true)
	r.tab.b.pause()
	r.is("the app goes to the background", desk)
	r.tab.b.SetAway(false)
	r.is("the app comes back", full)
	for _, c := range r.tab.b.conns {
		c.stop()
	}
	if !waitFor(40*time.Second, func() bool { return r.size() == desk }) {
		t.Fatalf("the link is lost, and the pane stays at %s", r.size())
	}
}
