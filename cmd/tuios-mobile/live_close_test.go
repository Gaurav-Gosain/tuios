package main

import (
	"image/color"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/xpty"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (l *live) on(name string) bool {
	_, ok := l.tt.AccessNamed(name)
	return ok
}

func (l *live) listed(id string) bool {
	ws, err := l.b.Windows(l.machine, liveSession)
	if err != nil {
		l.t.Fatal(err)
	}
	for _, w := range ws {
		if w.ID == id {
			return true
		}
	}
	return false
}

// TestLiveClose closes panes on the device and on the machine, and measures how
// long the other side shows them. The link of the rig delays each packet.
func TestLiveClose(t *testing.T) {
	for name, size := range map[string][2]float32{"phone": {393, 852}, "tablet": {1280, 800}} {
		t.Run(name, func(t *testing.T) {
			l := startLive(t, size[0], size[1])
			ids := map[string]string{}
			for _, n := range []string{"one", "two", "three", "four", "busy"} {
				ids[n] = l.newPane(n, 0)
			}
			l.app.SetTab(phone.TabTerminal)
			tab := func(n string) string {
				if name == "phone" {
					return n
				}
				return "Menu of " + n
			}
			click := func(n string) {
				t.Helper()
				l.until(n+" is on the screen", func() bool { return l.on(n) })
				if err := l.tt.Click(n); err != nil {
					t.Fatal(err)
				}
			}
			choose := func(n string) {
				t.Helper()
				if name == "phone" || !l.on("Close "+n) {
					click(n)
				}
			}
			l.until("the session shows", func() bool { return (l.on("Project menu") || l.on("Pane menu")) && l.tt.HasText("busy") })
			l.rest()
			trip := l.trip()

			for _, n := range []string{"one", "two"} {
				choose(n)
				l.until("no way to close "+n, func() bool { return l.on("Close " + n) })
				start := time.Now()
				click("Close " + n)
				gone := make(chan time.Duration, 1)
				go func() {
					for l.listed(ids[n]) && time.Since(start) < liveWait {
						time.Sleep(time.Millisecond)
					}
					gone <- time.Since(start)
				}()
				here, ok := l.seen(func() bool { return !l.on(tab(n)) })
				there := liveWait
				l.seen(func() bool {
					select {
					case there = <-gone:
						return true
					default:
						return false
					}
				})
				t.Logf("closed on the device: %s left the screen after %v and list-windows after %v, a round trip takes %v", n, here, there, trip)
				if !ok || there >= liveWait {
					t.Fatalf("%s stays: screen %v, machine %v", n, ok, there)
				}
				if limit := liveLimit * 2; there > limit && !crowded() {
					t.Errorf("the machine closes %s after %v, the limit is %v", n, there, limit)
				}
				l.rest()
			}

			for _, n := range []string{"three", "four"} {
				l.do("closed on the machine: "+n, "close-window", map[string]any{"window": ids[n]}, func(map[string]any) bool { return !l.on(tab(n)) && !l.tt.HasText(n) })
				l.rest()
			}

			if _, err := l.b.Do(l.machine, "send-text", map[string]any{"session": liveSession, "window": ids["busy"], "text": "sleep 300\r"}); err != nil {
				t.Fatal(err)
			}
			l.until("the program runs", func() bool {
				ws, _ := l.b.Windows(l.machine, liveSession)
				return slices.ContainsFunc(ws, func(w dc.WindowRow) bool { return w.ID == ids["busy"] && strings.Contains(w.Foreground, "sleep") })
			})
			choose("busy")
			click("Close busy")
			l.until("the app asks first", func() bool { return l.tt.HasText("sleep still runs here. Close it?") })
			l.shot("asks")
			if !l.listed(ids["busy"]) {
				t.Fatal("the pane went before the answer")
			}
			click("Close pane")
			l.until("the busy pane leaves the machine", func() bool { return !l.listed(ids["busy"]) })
			click("Open again")
			l.until("a new pane opens", func() bool { ws, _ := l.b.Windows(l.machine, liveSession); return len(ws) == 2 })
			l.rest()
			l.shot("again")
		})
	}
}

type desktop struct {
	pty    xpty.Pty
	screen *termview.Term
}

func (l *live) desktop(cols, rows int) *desktop {
	l.t.Helper()
	p, err := xpty.NewPty(cols, rows)
	if err != nil {
		l.t.Fatal(err)
	}
	cmd := exec.Command(l.bin, "attach", liveSession)
	cmd.Env, cmd.Dir = append(slices.Clone(l.env), "TERM=xterm-256color", "COLORTERM=truecolor"), l.base
	if err := p.Start(cmd); err != nil {
		l.t.Fatal(err)
	}
	d := &desktop{p, termview.New(cols, rows, termview.Palette{Fg: color.White, Bg: color.Black}, func() {})}
	go func() { _, _ = io.Copy(d.screen, p) }()
	l.t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = p.Close()
	})
	return d
}

func (d *desktop) shows(words string) bool { return strings.Contains(d.text(), words) }

func (d *desktop) text() string {
	var b strings.Builder
	for _, line := range d.screen.Frame().Lines {
		col := 0
		for _, r := range line.Runs {
			b.WriteString(strings.Repeat(" ", max(0, r.Col-col)))
			b.WriteString(r.Text)
			col = r.Col + r.Cells
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// TestLiveCloseDesktop has the desktop client open on the same session. A pane
// that closes on the device leaves the desktop, and a pane that the person
// closes with the keys of the desktop leaves the device.
func TestLiveCloseDesktop(t *testing.T) {
	l := startLive(t, 1280, 800)
	names := []string{"red", "green", "blue"}
	ids := map[string]string{}
	for _, n := range names {
		ids[n] = l.newPane(n, 0)
	}
	l.app.SetTab(phone.TabTerminal)
	d := l.desktop(150, 45)
	l.until("the device shows the panes", func() bool { return l.on("Menu of red") && l.on("Menu of blue") })
	for _, n := range names {
		if _, ok := l.seen(func() bool { return d.shows(n) }); !ok {
			t.Fatalf("the desktop does not show %s:\n%s", n, d.text())
		}
	}
	l.rest()
	trip := l.trip()

	start := time.Now()
	if err := l.tt.Click("Close red"); err != nil {
		t.Fatal(err)
	}
	here, ok := l.seen(func() bool { return !l.on("Menu of red") })
	_, ok2 := l.seen(func() bool { return !d.shows("red") })
	there := time.Since(start)
	t.Logf("closed on the device: the screen after %v, the desktop after %v, a round trip takes %v", here, there, trip)
	if !ok || !ok2 {
		t.Fatalf("the pane stays: device %v, desktop %v\n%s", !ok, !ok2, d.text())
	}
	l.rest()

	if _, err := l.b.Do(l.machine, "focus-window", map[string]any{"session": liveSession, "window": ids["green"]}); err != nil {
		t.Fatal(err)
	}
	l.rest()
	if _, err := d.pty.Write([]byte{2}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	start = time.Now()
	if _, err := d.pty.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	var device, table time.Duration
	_, ok = l.seen(func() bool {
		if table == 0 && !d.shows("green") {
			table = time.Since(start)
		}
		if device == 0 && !l.on("Menu of green") {
			device = time.Since(start)
		}
		return device > 0 && table > 0
	})
	t.Logf("closed on the desktop: the desktop after %v, the device after %v", table, device)
	if !ok {
		t.Fatalf("green stays. The desktop:\n%s", d.text())
	}
	if l.listed(ids["green"]) {
		t.Error("green is still on the machine")
	}
}
