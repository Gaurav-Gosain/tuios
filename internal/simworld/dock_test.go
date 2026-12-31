//go:build sim

package simworld

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// TestDockCenterStaysPut is the world's version of the end to end test
// TestDockCenterStaysPutDuringNotifications.
func TestDockCenterStaysPut(t *testing.T) {
	for _, position := range []string{"top", "bottom"} {
		for _, cols := range []int{80, 120, 180} {
			t.Run(fmt.Sprintf("%s/%dcols", position, cols), func(t *testing.T) {
				Run(t, func(w *World) { dockCenter(w, position, cols) })
			})
		}
	}
}

func dockCenter(w *World, position string, cols int) {
	const clock, rows, limit = "CLOCK", 28, 30 * time.Second
	failed, info := string(rune(0xf057)), string(rune(0xf05a))
	t := w.T
	w.Config(fmt.Sprintf(`
[startup]
open_default_window = true
tiled = true

[appearance]
dockbar_position = %q
show_clock = true

[notifications]
duration = 2

[dock]
left = ["mode", "workspaces"]
center = ["clock", "windows"]
right = ["notifications", "session-controls"]

[dock.clock]
format = "CLOCK"
`, position))
	m := w.Machine()
	c := m.Attach("dock-center", cols, rows)
	c.Shows(clock, limit)
	c.Shows("$ ", limit)
	row := 0
	if position == "bottom" {
		row = rows - 1
	}
	dismiss := func() {
		t.Helper()
		c.Esc()
		w.Until("the popup goes away", limit, func() (bool, string) {
			line := c.Line(row)
			for _, word := range []string{"CENTER", "Window created", "Tiling", failed, info} {
				if strings.Contains(line, word) {
					return false, line
				}
			}
			return strings.Contains(line, clock), line
		})
	}
	column := func() int {
		t.Helper()
		before, _, ok := strings.Cut(c.Line(row), clock)
		if !ok {
			t.Fatalf("the clock is not in the dock:\n%s", c.Screen())
		}
		return ansi.StringWidth(before)
	}
	same := func(want int, when string) {
		t.Helper()
		if got := column(); got != want {
			t.Errorf("%s moved the clock from column %d to %d:\n%s", when, want, got, c.Line(row))
		}
	}
	dismiss()
	initial := column()
	if want := (cols - len(clock)) / 2; initial != want {
		t.Errorf("the clock is at column %d, want the centre, %d", initial, want)
	}
	for _, message := range []string{"Tiling off", "Tiling on"} {
		c.Keys("t")
		c.Shows(message, limit)
		same(initial, "the popup "+message)
		dismiss()
		same(initial, "the end of the popup")
	}
	for i, name := range []string{"EDITOR-WITH-A-LONG-NAME", "SERVER-WITH-A-LONG-NAME"} {
		if i > 0 {
			c.Keys("n")
			c.Shows("$ ", limit)
		}
		c.Keys("r")
		w.Sleep(time.Second)
		c.Keys(name + "\r")
		w.Sleep(time.Second)
		c.Shows(name[:6], limit)
		c.Keys("m")
		c.Shows(fmt.Sprintf("%d:", i+1), limit)
		dismiss()
		initial = column()
		m.Call("", "run-command", params{"session": "dock-center", "command": "ShowNotification", "args": []string{"CENTER " + strings.Repeat("long notification ", 8) + "END-CENTER", "error"}})
		c.Shows(failed, limit)
		same(initial, "a long popup")
		before, _, _ := strings.Cut(c.Line(row), failed)
		if !strings.HasSuffix(before, " ▊ ") {
			t.Errorf("the popup has no gap before its cap: %q", c.Line(row))
		}
		c.Click(ansi.StringWidth(before), row)
		c.Shows("END-CENTER", limit)
		dismiss()
		same(initial, "the end of the long popup")
	}
	before, after, ok := strings.Cut(c.Line(row), "1:")
	if !ok {
		t.Fatalf("no minimized pane in the dock:\n%s", c.Screen())
	}
	name, other := "EDITOR", "SERVER"
	if strings.HasPrefix(after, "SERVE") {
		name, other = other, name
	}
	c.Click(ansi.StringWidth(before), row)
	w.Until("a click on the first pill restores "+name, limit, func() (bool, string) {
		line := c.Line(row)
		return !strings.Contains(line, name) && strings.Contains(line, other) && strings.Contains(c.Screen(), name+"-WITH-A-LONG-NAME"), c.Screen()
	})
}
