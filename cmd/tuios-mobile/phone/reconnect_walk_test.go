package phone_test

import (
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func (r *rig) restoreLink(status dc.TransportStatus) {
	r.b.Change(func() {
		m := &r.b.Machines[0]
		m.Status = status
		m.State.Opened++
		m.State.Read++
	})
	r.a.Redraw()
}

// TestPhotoDraftRecovers checks a failed picture check and the draft after the phone changes networks.
func TestPhotoDraftRecovers(t *testing.T) {
	var checks atomic.Int32
	pic := pngOf(t, 320, 240)
	p := plusAt(t, anIPhone, phone.Hooks{Pick: func(int) ([][]byte, error) { return [][]byte{pic}, nil }}, func(b *phonetest.Backend) {
		b.On["queue-prompt"] = func(_ string, _ map[string]any) (any, error) {
			if checks.Add(1) == 1 {
				return nil, dc.BeforeRequest(io.ErrClosedPipe)
			}
			return map[string]any{"Images": true}, nil
		}
	})
	p.talk()
	const text = "Use this spacing on small screens."
	p.write(talkField, text)
	p.tap("Add photos")
	p.until("a failed check", func() bool { return p.named("Try again") && p.named("Remove the picture") })
	thumb, found := p.AccessNamed("Picture. Open")
	field, ready := p.AccessNamed(talkField)
	if !found || !ready {
		t.Fatal("missing photo or field")
	}
	if gap := field.Bounds.Y - thumb.Bounds.Y - thumb.Bounds.H; gap > 9 {
		t.Errorf("photo to field gap is %g points", gap)
	}
	status := p.b.Machines[0].Status
	p.loseLink()
	p.a.SetAway(true)
	p.settle()
	p.a.Now = func() time.Time { return phonetest.Now.Add(time.Hour) }
	p.b.Change(func() { p.b.Machines[0].Status = status })
	p.a.SetAway(false)
	p.a.Redraw()

	p.until("ready", func() bool { s, ok := p.AccessNamed("Send"); return checks.Load() >= 2 && ok && !s.Disabled })
	if checks.Load() != 2 || len(p.queued()) != 0 || !p.named("Remove the picture") {
		t.Fatalf("checks %d, queue %v", checks.Load(), p.queued())
	}
	if f, ok := p.AccessNamed(talkField); !ok || f.Value != text {
		t.Fatal("lost the draft")
	}
}

// TestTerminalAfterSleep checks that scrollback and the current pane survive a data handoff and an hour away.
func TestTerminalAfterSleep(t *testing.T) {
	r := serverPhone(t)
	p := r.b.Pane("w1")
	term := p.Term()
	_, _ = term.Write([]byte(strings.Repeat("server ready\r\n", 200)))
	r.b.LosePanes("")
	r.settle()
	r.Scroll(ui.Point{X: 140, Y: 330}, 0, -740)
	r.settle()
	offset := term.Offset()
	if offset == 0 {
		t.Fatal("no scrollback")
	}
	check := func(stage string) {
		t.Helper()
		r.settle()
		if term.Offset() != offset || r.b.Pane("w1") != p || !r.onScreen("Terminal build") {
			t.Errorf("%s: pane changed or moved from %d to %d", stage, offset, term.Offset())
		}
	}
	status := r.b.Machines[0].Status
	r.loseLink()
	r.b.LosePanes(phone.Offline)
	check("tunnel")
	r.restoreLink(status)
	r.b.LosePanes("")
	check("mobile")
	r.a.SetAway(true)
	r.settle()
	r.loseLink()
	r.b.LosePanes(phone.Offline)
	r.a.Now = func() time.Time { return phonetest.Now.Add(time.Hour) }
	r.a.SetAway(false)
	r.a.Redraw()
	check("machine asleep")
	r.restoreLink(status)
	r.b.LosePanes("")
	check("awake")
}

// TestInputNoticesKeepPlace keeps the top of the terminal fixed when a key has to wait.
func TestInputNoticesKeepPlace(t *testing.T) {
	r := serverPhone(t)
	origin := func() float32 {
		r.settle()
		b, ok := r.AccessNamed("Terminal build")
		if !ok {
			t.Fatal("missing terminal")
		}
		return b.Bounds.Y
	}
	top := origin()
	r.b.PaneWaiting = 3
	r.b.LosePanes(phone.Offline)
	if y := origin(); y != top {
		t.Errorf("waiting moved the terminal from %g to %g", top, y)
	}
	r.b.PaneWaiting, r.b.PaneLate = 0, 3
	r.b.LosePanes("")
	r.waits("Send now")
	if y := origin(); y != top {
		t.Errorf("return moved the terminal from %g to %g", top, y)
	}
	r.tap("Send now")
	if y := origin(); y != top {
		t.Errorf("sending moved the terminal from %g to %g", top, y)
	}
}

// TestFolderOnReturn finds a row well below the first screen after a preview and a change of network.
func TestFolderOnReturn(t *testing.T) {
	r := open(t, anIPhone)
	const root = "/home/me/src/web"
	for i := range 500 {
		path := root + "/build-" + strconv.Itoa(1000+i) + ".log"
		r.f.Tree[root] = append(r.f.Tree[root], phonetest.Entry(path, 2048, time.Hour))
	}
	phone.Pages()["files"](r.a)
	r.waits("docs")
	r.settle()
	r.Scroll(ui.Point{X: 146, Y: 460}, 0, 6400)
	r.settle()
	var name string
	var top float32
	for _, v := range r.AccessAll() {
		if strings.HasPrefix(v.Name, "More for build-") && v.Bounds.Y > 320 && v.Bounds.Y < 600 {
			name, top = strings.TrimPrefix(v.Name, "More for "), v.Bounds.Y
			break
		}
	}
	if name == "" {
		t.Fatal("no row after scrolling")
	}
	check := func(what string) {
		t.Helper()
		r.settle()
		row, ok := r.AccessNamed("More for " + name)
		if !ok || row.Offscreen || row.Bounds.Y != top {
			t.Errorf("%s moved %s from %g to %g", what, name, top, row.Bounds.Y)
		}
	}
	r.walk(name)
	r.asked("view devbox " + root + "/" + name)
	r.back()
	r.waits(name)
	check("Back")
	state := r.b.Machines[0].Status
	r.loseLink()
	check("No link")
	r.restoreLink(state)
	check("Reconnect")
}

// TestThreadAfterSleep keeps a reader on the same line across an hour offline.
func TestThreadAfterSleep(t *testing.T) {
	r := openBilling(t, anIPhone, 1, func(b *phonetest.Backend) {
		b.Talks["w4"] = appui.Page{Entries: phonetest.CountedTalk(96), Cursor: "end"}
	})
	r.until("messages", func() bool { return r.a.ChatHeight() > 0 })
	r.write(talkField, "Check the title.")
	r.Scroll(ui.Point{X: 165, Y: 385}, 0, -1100)
	r.settle()
	var text string
	var top float32
	for _, s := range r.Texts() {
		if y, ok := r.Find(s); ok && strings.Contains(s, phonetest.Counted) && y.Y > 150 && y.Y < 555 {
			text, top = s, y.Y
			break
		}
	}
	if text == "" {
		t.Fatal("no line in view")
	}
	check := func(stage string) {
		t.Helper()
		r.settle()
		r.sees("Check the title.")
		if y, ok := r.Find(text); !ok || y.Y != top {
			t.Errorf("%s moved line from %g to %g", stage, top, y.Y)
		}
	}
	state := r.b.Machines[0].Status
	r.loseLink()
	check("Tunnel")
	r.a.SetAway(true)
	r.settle()
	r.a.Now = func() time.Time { return phonetest.Now.Add(time.Hour) }
	r.a.SetAway(false)
	r.a.Redraw()
	check("Wake")
	r.restoreLink(state)
	check("Reconnect")
}

// TestOfflineWorkStaysExpanded keeps the open work visible until the machine reports a change.
func TestOfflineWorkStaysExpanded(t *testing.T) {
	r := openBilling(t, anIPhone, 1)
	const line = "Read checkout.go"
	r.until(line, func() bool { return r.named(line) })
	r.write(talkField, "Use the first approach.")
	r.settle()
	previous, _ := r.AccessNamed(line)
	before, _ := r.AccessNamed(talkField)
	status := r.b.Machines[0].Status
	r.loseLink()
	if row, ok := r.AccessNamed(line); !ok || row.Bounds.Y != previous.Bounds.Y {
		t.Fatalf("tool row %q moved from %g to %g", line, previous.Bounds.Y, row.Bounds.Y)
	}
	r.sees("Use the first approach.")
	if field, ok := r.AccessNamed(talkField); !ok || field.Bounds != before.Bounds {
		t.Errorf("draft changed from %v to %v", before.Bounds, field.Bounds)
	}
	if stop, ok := r.AccessNamed("Stop"); !ok || !stop.Disabled {
		t.Error("Stop must stay in place and be unavailable")
	}
	r.restoreLink(status)
	r.settle()
	if row, ok := r.AccessNamed(line); !ok || row.Bounds.Y != previous.Bounds.Y {
		t.Fatalf("tool row %q moved from %g to %g", line, previous.Bounds.Y, row.Bounds.Y)
	}
}
