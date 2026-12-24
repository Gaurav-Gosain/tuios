// Command framegen draws the phone app's screens with fixed data at the sizes
// of a phone and a tablet, dark and light, without a window:
//
//	cd cmd/tuios-mobile && GOWORK=off go run ./framegen -out DIR
package main

import (
	"errors"
	"flag"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// shot is one frame: what prep sets before the first frame, and what act does
// after it.
type shot struct {
	name string
	prep func(a *phone.App, b *phonetest.Backend)
	act  func(tt *ui.Tester)
}

type device struct {
	name   string
	w, h   float32
	insets ui.Insets
}

var devices = []device{
	{"phone", 402, 874, ui.Insets{Top: 62, Bottom: 34}},
	{"tablet", 1376, 1032, ui.Insets{Top: 32, Bottom: 20}},
}

func click(name string) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		if err := tt.Click(name); err != nil {
			log.Print(err)
		}
	}
}

func shots() []shot {
	tab := func(t phone.Tab) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, _ *phonetest.Backend) { a.SetTab(t) }
	}
	return append(talkShots(), []shot{
		{name: "home"},
		{name: "home-none", prep: func(_ *phone.App, b *phonetest.Backend) { b.Machines = nil }},
		{name: "home-away", prep: func(_ *phone.App, b *phonetest.Backend) { b.Machines[2] = phonetest.Down(b.Machines[2]) }},
		{name: "home-notice", act: func(tt *ui.Tester) { notice() }},
		{name: "new", act: click("New")},
		{name: "projects", prep: tab(phone.TabProjects)},
		{name: "projects-none", prep: func(a *phone.App, b *phonetest.Backend) { b.Machines = nil; a.SetTab(phone.TabProjects) }},
		{name: "projects-empty", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines = b.Machines[:1]
			b.Machines[0].State = appui.State{Up: true}
			a.SetTab(phone.TabProjects)
		}},
		{name: "projects-away", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines[0] = phonetest.Down(b.Machines[0])
			a.SetTab(phone.TabProjects)
		}},
		{name: "projects-long", prep: func(a *phone.App, b *phonetest.Backend) {
			long(b)
			a.SetTab(phone.TabProjects)
		}},
		{name: "projects-new", prep: tab(phone.TabProjects), act: func(tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 4000)
			tt.Advance(time.Second)
			click("New project")(tt)
		}},
		{name: "projects-menu", prep: tab(phone.TabProjects), act: click("Menu of web, devbox · .../src/web")},
		{name: "terminal", prep: tab(phone.TabTerminal)},
		{name: "more", prep: tab(phone.TabMore)},
		{name: "more-away", prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines[2] = phonetest.Down(b.Machines[2])
			a.SetTab(phone.TabMore)
		}},
		{name: "actions", prep: tab(phone.TabMore), act: click("Search all actions")},
	}...)
}

var notice = func() {}

func long(b *phonetest.Backend) {
	m := &b.Machines[0]
	m.Name = "gauge-production-eu-west-worker-01"
	const session = "customer-dashboard-redesign-2026-phase-two"
	m.State.Sessions = []dc.SessionRow{{Name: session, Dir: "/home/me/src/customers/dashboard/frontend/packages/redesign"}, {Name: "quiet", Dir: "/srv/quiet"}}
	for i := range m.State.Agents {
		m.State.Agents[i].Session = session
		m.State.Agents[i].Name += "-and-the-tests-of-the-upload-queue"
	}
	for i := range m.State.Items {
		m.State.Items[i].Session = session
	}
	more := m.State.Agents[4]
	for _, w := range []string{"w20", "w21"} {
		more.Window = w
		m.State.Agents = append(m.State.Agents, more)
	}
}

func main() {
	out := flag.String("out", "frames", "folder for the PNG files")
	only := flag.String("only", "", "draw only the frames whose name has this text")
	hard := flag.Bool("hard", false, "draw also the sizes and the states of hard.go")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	sizes, all := devices, shots()
	if *hard {
		sizes, all = append(sizes, hardDevices...), append(all, hardShots()...)
	}
	for _, d := range sizes {
		for _, sh := range all {
			for _, dark := range []bool{true, false} {
				name := d.name + "-" + sh.name + map[bool]string{true: "-dark", false: "-light"}[dark]
				if !strings.Contains(name, *only) {
					continue
				}
				if err := draw(filepath.Join(*out, name+".png"), d, sh, dark); err != nil {
					log.Fatal(err)
				}
			}
		}
	}
}

func draw(path string, d device, sh shot, dark bool) error {
	b := phonetest.New()
	a := phone.New(b, phone.Hooks{}, phone.Settings{Notifications: true, FitPanes: true})
	a.Now = func() time.Time { return phonetest.Now }
	if sh.prep != nil {
		sh.prep(a, b)
	}
	tt := ui.NewTesterWith(a.View, d.w, d.h, ui.TesterOptions{Dark: dark})
	defer tt.Close()
	tt.SetScale(2)
	tt.SetInsets(d.insets.Top, d.insets.Right, d.insets.Bottom, d.insets.Left)
	tt.Frame()
	notice = func() { a.Toast("Allowed once for auth-refresh") }
	if sh.act != nil {
		sh.act(tt)
	}
	tt.Advance(800 * time.Millisecond)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(f, tt.Image()), f.Close())
}
