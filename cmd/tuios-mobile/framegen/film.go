package main

import (
	"image"
	"image/color"
	draw2 "image/draw"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// film is a move of the app: ready brings the screen to its start, and play
// makes the move and takes a picture at each moment that matters.
type film struct {
	name  string
	prep  func(*phone.App, *phonetest.Backend)
	ready func(*ui.Tester)
	play  func(*ui.Tester, *phonetest.Backend, *phone.App, func())
}

// after takes a picture at fixed times after a move starts, in milliseconds.
func after(start func(*ui.Tester), at ...int) func(*ui.Tester, *phonetest.Backend, *phone.App, func()) {
	return func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
		shoot()
		start(tt)
		run(tt, shoot, at...)
	}
}

func run(tt *ui.Tester, shoot func(), at ...int) {
	now := 0
	for _, ms := range at {
		for ; now < ms; now += 16 {
			tt.Advance(0)
		}
		shoot()
	}
}

func named(tt *ui.Tester, name string) ui.Point {
	for _, i := range tt.AccessAll() {
		if strings.HasPrefix(i.Name, name) && !i.Offscreen && i.Bounds.W > 0 {
			return ui.Point{X: i.Bounds.X + i.Bounds.W/2, Y: i.Bounds.Y + i.Bounds.H/2}
		}
	}
	log.Printf("%q does not show", name)
	return ui.Point{}
}

func finger(name string) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		p := named(tt, name)
		tt.FingerDown(p)
		tt.FingerUp(p)
	}
}

// follow moves a finger from one point to another and takes a picture every few
// steps.
func follow(tt *ui.Tester, from, to ui.Point, steps, every int, shoot func()) {
	for i := 1; i <= steps; i++ {
		k := float32(i) / float32(steps)
		tt.FingerMove(ui.Point{X: from.X + (to.X-from.X)*k, Y: from.Y + (to.Y-from.Y)*k})
		if i%every == 0 {
			shoot()
		}
	}
}

func quiet(_ *phone.App, b *phonetest.Backend) {
	for i := range b.Machines {
		m := &b.Machines[i].State
		m.Items, m.Inbox = nil, appui.Inbox{Working: m.Inbox.Working}
	}
}

func at(t phone.Tab) func(*phone.App, *phonetest.Backend) {
	return func(a *phone.App, _ *phonetest.Backend) { a.SetTab(t) }
}

func holding(name string) func(*ui.Tester, *phonetest.Backend, *phone.App, func()) {
	return func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
		p := named(tt, name)
		shoot()
		tt.FingerDown(p)
		run(tt, shoot, 336, 400, 640)
		tt.FingerUp(p)
	}
}

func lastStarts(name string) []byte {
	if name != "new" {
		return nil
	}
	return []byte(`{"Machine":"devbox","By":{},"Last":[
		{"Machine":"devbox","Harness":"claude","Folder":"/home/me/src/web","Copy":true},
		{"Machine":"devbox","Harness":"codex","Folder":"/home/me/src/api"},
		{"Machine":"laptop","Harness":"claude","Folder":"/home/me/dev/tuios"}]}`)
}

var readFrom, readTo = ui.Point{X: 240, Y: 380}, ui.Point{X: 240, Y: 540}

const filmEvery = 5

func counted(a *phone.App, b *phonetest.Backend) {
	b.Talks["w4"] = appui.Page{Entries: phonetest.CountedTalk(60), Cursor: "c1"}
	b.Waiting = []phone.Queued{{ID: "q1", Preview: "Commit it when the tests pass.", State: "waiting"}}
	talkOf(2)(a, b)
}

func films() []film {
	times := []int{16, 48, 96, 160, 240, 400}
	return []film{
		{name: "press", prep: quiet, play: func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
			p := named(tt, "New")
			shoot()
			tt.FingerDown(p)
			run(tt, shoot, 32, 80)
			tt.FingerMove(ui.Point{X: 200, Y: 300})
			tt.FingerUp(ui.Point{X: 200, Y: 300})
			run(tt, shoot, 32, 96, 240)
		}},
		{name: "sheet", play: after(finger("New"), times...)},
		{name: "sheet-throw", ready: click("New"), play: func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
			from, to := ui.Point{X: 200, Y: 215}, ui.Point{X: 200, Y: 460}
			shoot()
			tt.FingerDown(from)
			follow(tt, from, to, 12, 6, shoot)
			tt.FingerUp(to)
			run(tt, shoot, 16, 64, 128, 256)
		}},
		{name: "sheet-catch", play: func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
			finger("New")(tt)
			run(tt, shoot, 64, 112)
			from, to := ui.Point{X: 200, Y: 700}, ui.Point{X: 200, Y: 560}
			tt.FingerDown(from)
			shoot()
			follow(tt, from, to, 6, 3, shoot)
			tt.FingerUp(to)
			run(tt, shoot, 48, 400)
		}},
		{name: "hold", prep: quiet, play: func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
			p := named(tt, "billing-split")
			shoot()
			tt.FingerDown(p)
			run(tt, shoot, 200, 336, 400, 480, 640)
			tt.FingerUp(p)
			tt.Key(0, ui.KeyEscape)
			run(tt, shoot, 48, 240)
		}},
		{name: "done", prep: quiet, play: func(tt *ui.Tester, b *phonetest.Backend, a *phone.App, shoot func()) {
			shoot()
			m := &b.Machines[0].State
			m.Agents = slices.Clone(m.Agents)
			for i := range m.Agents {
				if m.Agents[i].State == "working" {
					m.Agents[i].State = "idle"
				}
			}
			a.Redraw()
			run(tt, shoot, 96, 192, 288, 400, 640, 960, 1040, 1200)
		}},
		{name: "waits", prep: func(a *phone.App, b *phonetest.Backend) { quiet(a, b); b.Hold = make(chan struct{}) }, play: after(finger("billing-split"), 96, 240, 400, 900)},
		{name: "hold-new", play: holding("New")},
		{name: "hold-project", prep: at(phone.TabProjects), play: holding("Menu of web")},
		{name: "hold-pane", prep: at(phone.TabTerminal), play: holding("shell")},
		{name: "show-all", prep: func(a *phone.App, b *phonetest.Backend) { long(b); a.SetTab(phone.TabProjects) }, ready: func(tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 300)
		}, play: after(finger("Show all"), times...)},
		{name: "pull", ready: click("New"), play: func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
			p, _ := tt.Find("Work on a copy")
			from := ui.Point{X: p.X + 40, Y: p.Y + 10}
			to := ui.Point{X: from.X, Y: from.Y + 300}
			shoot()
			tt.FingerDown(from)
			follow(tt, from, to, 12, 6, shoot)
			tt.FingerUp(to)
			run(tt, shoot, 16, 48, 96, 160)
		}},
		{name: "swipe", prep: quiet, play: func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
			p := named(tt, "billing-split")
			from, to := ui.Point{X: 350, Y: p.Y}, ui.Point{X: 200, Y: p.Y}
			shoot()
			tt.FingerDown(from)
			follow(tt, from, to, 12, 4, shoot)
			follow(tt, to, ui.Point{X: 70, Y: p.Y}, 12, 6, shoot)
			follow(tt, ui.Point{X: 70, Y: p.Y}, to, 8, 8, shoot)
			tt.FingerUp(to)
			run(tt, shoot, 400)
		}},
		{name: "page", play: after(finger("Search"), times...)},
		{name: "head", prep: quiet, play: after(finger("docs-sync"), 16, 48, 80, 112, 160, 240, 640)},
		{name: "head-back", prep: quiet, ready: click("docs-sync"), play: after(finger("Back"), 32, 96, 160, 400)},
		{name: "agent", prep: quiet, ready: click("billing-split"), play: after(finger("docs-sync"), 16, 48, 96, 160, 240)},
		{name: "back", ready: click("Search"), play: after(finger("Back"), times...)},
		{name: "menu", prep: at(phone.TabTerminal), play: after(finger("Pane menu"), times...)},
		{name: "tray", prep: at(phone.TabTerminal), play: after(finger("Actions"), times...)},
		{name: "tray-shut", prep: at(phone.TabTerminal), ready: click("Actions"), play: after(finger("Actions"), times...)},
		{name: "step", prep: at(phone.TabTerminal), ready: click("Pane menu"), play: after(finger("View"), times...)},
		{name: "step-back", prep: at(phone.TabTerminal), ready: func(tt *ui.Tester) { click("Pane menu")(tt); tt.Advance(time.Second); click("View")(tt) }, play: after(finger("Back"), times...)},
		{name: "dialog", prep: at(phone.TabTerminal), ready: click("Pane menu"), play: after(finger("Rename the p"), times...)},
		{name: "notice", play: func(tt *ui.Tester, _ *phonetest.Backend, a *phone.App, shoot func()) {
			shoot()
			a.Toast("Allowed once for auth-refresh")
			run(tt, shoot, times...)
		}},
		{name: "picture", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Talks["w4"] = appui.Page{Entries: phonetest.PictureTalk(), Cursor: "c1"}
			drawn(b)
			talkOf(2)(a, b)
		}, ready: loaded(startsWith("Worked"), func(tt *ui.Tester) { tt.Scroll(named(tt, "Worked"), 0, -4000) }), play: func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
			shoot()
			finger("Picture. Open")(tt)
			run(tt, shoot, 32, 80, 144, 400, 900)
			from, to := ui.Point{X: 200, Y: 420}, ui.Point{X: 230, Y: 620}
			tt.FingerDown(from)
			follow(tt, from, to, 12, 6, shoot)
			tt.FingerUp(to)
			run(tt, shoot, 48, 112, 400)
		}},
		{name: "read-back", prep: counted, ready: loaded(), play: func(tt *ui.Tester, _ *phonetest.Backend, _ *phone.App, shoot func()) {
			tt.FingerDown(readFrom)
			follow(tt, readFrom, readTo, 40, filmEvery, shoot)
			follow(tt, readTo, readFrom, 40, filmEvery, shoot)
			tt.FingerUp(readFrom)
			run(tt, shoot, 48, 400)
		}},
		{name: "tab", play: after(finger("Projects"), times...)},
		{name: "rows", prep: quiet, play: func(tt *ui.Tester, b *phonetest.Backend, a *phone.App, shoot func()) {
			shoot()
			m := &b.Machines[0].State
			working := m.Inbox.Working
			m.Inbox.Working = nil
			a.Redraw()
			run(tt, shoot, 32, 96, 160, 400)
			m.Inbox.Working = working
			a.Redraw()
			run(tt, shoot, 32, 96, 160, 400)
		}},
	}
}

// shootFilms writes each film as one picture: its moments beside each other. The
// look "still" is a device that asks for less motion.
func shootFilms(out, only string) error {
	looks := []string{"dark", "light", "still"}
	for i := range len(looks) * len(devices[:2]) {
		d, look := devices[i/len(looks)], looks[i%len(looks)]
		for _, f := range films() {
			name := d.name + "-film-" + f.name + "-" + look
			if !strings.Contains(name, only) {
				continue
			}
			b, h := phonetest.New(), phone.Hooks{Files: phonetest.NewFiles(), Kept: lastStarts}
			a := phone.New(b, h, phone.Settings{Notifications: true, FitPanes: true})
			a.Now = func() time.Time { return phonetest.Now }
			if f.prep != nil {
				f.prep(a, b)
			}
			tt := ui.NewTesterWith(a.View, d.w, d.h, ui.TesterOptions{Dark: look == "dark", ReduceMotion: look == "still"})
			tt.SetInsets(d.insets.Top, d.insets.Right, d.insets.Bottom, d.insets.Left)
			settle(tt)
			if f.ready != nil {
				f.ready(tt)
				settle(tt)
			}
			var shots []image.Image
			f.play(tt, b, a, func() { shots = append(shots, tt.Image()) })
			tt.Close()
			if err := strip(filepath.Join(out, name+".png"), shots); err != nil {
				return err
			}
		}
	}
	return nil
}

func strip(path string, shots []image.Image) error {
	const gap = 12
	size := shots[0].Bounds().Size()
	m := image.NewRGBA(image.Rect(0, 0, (size.X+gap)*len(shots)+gap, size.Y+2*gap))
	draw2.Draw(m, m.Bounds(), image.NewUniform(color.RGBA{90, 90, 110, 255}), image.Point{}, draw2.Src)
	for i, s := range shots {
		at := image.Pt(gap+i*(size.X+gap), gap)
		draw2.Draw(m, image.Rectangle{Min: at, Max: at.Add(size)}, s, s.Bounds().Min, draw2.Src)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, m); err != nil {
		return err
	}
	return f.Close()
}
