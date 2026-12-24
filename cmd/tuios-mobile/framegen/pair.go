//go:build mygo0

package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const pairLink = "tuios://pair?v=1&m=studio&u=me&s=studio.example.ts.net,192.168.1.20&p=192.168.1.20:41873"

func (f *fixture) Pair(ctx context.Context, link, _ string, step func(phone.PairStep)) (phone.Paired, error) {
	step(phone.PairStep{Machine: "studio", Check: "482913"})
	fault := func(k phone.PairFault, text, next string) (phone.Paired, error) {
		return phone.Paired{}, &phone.PairError{Fault: k, Machine: "studio", Text: text, Next: next}
	}
	switch {
	case strings.HasSuffix(link, "#wait"):
		<-ctx.Done()
		return phone.Paired{}, ctx.Err()
	case strings.HasSuffix(link, "#name"):
		return phone.Paired{}, phone.ErrNameInUse
	case strings.HasSuffix(link, "#off"):
		return fault(phone.PairUnreachable, "The app cannot reach studio.", "Turn on Tailscale on this device, or join the same Wi-Fi network as studio.")
	case strings.HasSuffix(link, "#used"):
		return fault(phone.PairUsed, "This code does not work any more.", "Run tuios pair on studio again, then scan the new code.")
	}
	return phone.Paired{Name: "studio"}, nil
}

func (f *fixture) Add(context.Context, string, string) (string, error) {
	return "", errors.New("Not connected. Join the same Wi-Fi network as 192.168.1.20. Check that 192.168.1.20 is on.")
}

func (f *fixture) camera(c *ui.Context, found func(string)) ui.Element {
	if f.code != "" {
		found(f.code)
	}
	return ui.Box(c.Key("lens")).Background(ui.RGB(52, 55, 62)).Center().Children(func() {
		const n = 29
		cell := float32(5)
		if _, h := c.Size(); h < 500 {
			cell = 3
		}
		r := rand.New(rand.NewPCG(4, 2))
		finder := func(x, y int) (on, in bool) {
			for _, at := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
				dx, dy := x-at[0], y-at[1]
				if dx < -1 || dy < -1 || dx > 7 || dy > 7 {
					continue
				}
				edge := dx == 0 || dy == 0 || dx == 6 || dy == 6
				return dx >= 0 && dy >= 0 && dx < 7 && dy < 7 && (edge || dx > 1 && dx < 5 && dy > 1 && dy < 5), true
			}
			return false, false
		}
		ui.Column(c).Padding(14).Background(ui.RGB(236, 236, 238)).Radius(4).Children(func() {
			for y := range n {
				ui.Row(c).Height(cell).Children(func() {
					for x := range n {
						on, in := finder(x, y)
						if !in {
							on = r.IntN(2) == 0
						}
						b := ui.Box(c).Size(cell, cell)
						if on {
							b.Background(ui.RGB(18, 18, 20))
						}
					}
				})
			}
		})
	})
}

func pairShots(click func(tt *ui.Tester, name string)) []shot {
	scan := func(a *phone.App, f *fixture) {
		a.SetTab(phone.TabMachines)
		a.Open(phone.Route{Kind: 3}, false)
	}
	link := func(how string) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) { a.OpenLink(pairLink + "#" + how) }
	}
	studio := func(f *fixture, st dc.TransportState) {
		m := phone.Machine{Name: "studio", Addrs: []string{"studio.example.ts.net:22", "192.168.1.20:22"}, Status: dc.TransportStatus{State: st, Text: "Connecting"}}
		if st == dc.TransportUp {
			m.Via, m.Addr, m.State.Up, m.Status.Text = "SSH", "192.168.1.20:22", true, "Connected, tuios v0.14.0, 9 ms"
		}
		if st == dc.TransportDown {
			m = offline(m)
			m.Advice = "Turn on Tailscale on this device, or join the same Wi-Fi network as studio."
		}
		f.machines = append(f.machines, m)
	}
	done := func(st dc.TransportState) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) {
			studio(f, st)
			link("ok")(a, f)
		}
	}
	add := func(a *phone.App, f *fixture) {
		a.SetTab(phone.TabMachines)
		a.Open(phone.Route{Kind: 4}, false)
	}
	var out []shot
	each := func(name string, prep func(a *phone.App, f *fixture), act func(tt *ui.Tester)) {
		for _, size := range sizes {
			out = append(out, shot{name: "pair-" + name + "-" + size.name, w: size.w, h: size.h, zoom: size.zoom, prep: prep, act: act})
		}
	}
	each("scan", scan, nil)
	each("wrong-code", func(a *phone.App, f *fixture) {
		f.code = "https://example.com/menu"
		scan(a, f)
	}, nil)
	each("camera-ask", func(a *phone.App, f *fixture) {
		f.lens = phone.CameraAsk
		scan(a, f)
	}, nil)
	each("camera-off", func(a *phone.App, f *fixture) {
		f.lens = phone.CameraOff
		scan(a, f)
	}, nil)
	each("no-camera", func(a *phone.App, f *fixture) {
		f.lens = phone.CameraNone
		scan(a, f)
	}, nil)
	each("compare", link("wait"), nil)
	each("name", link("name"), nil)
	each("unreachable", link("off"), nil)
	each("used", link("used"), nil)
	each("connecting", done(dc.TransportConnecting), nil)
	each("connected", done(dc.TransportUp), nil)
	each("saved", done(dc.TransportDown), nil)
	each("address", add, nil)
	each("address-failed", add, func(tt *ui.Tester) {
		for i, text := range []string{"192.168.1.20", "me"} {
			n, ok := tt.Access([]string{"Address", "User"}[i])
			if !ok {
				continue
			}
			tt.ClickAt(n.Bounds.X+40, n.Bounds.Y+n.Bounds.H+30)
			tt.Type(text)
		}
		tt.SetInsets(24, 0, 16, 0)
		click(tt, "Connect")
	})
	each("machines", func(a *phone.App, f *fixture) { a.SetTab(phone.TabMachines) }, nil)
	each("settings", func(a *phone.App, f *fixture) { a.SetTab(phone.TabSettings) }, nil)
	return out
}
