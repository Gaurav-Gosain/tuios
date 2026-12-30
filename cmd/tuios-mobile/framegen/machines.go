package main

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const longMachine = "render-farm-controller-eu-west-1.internal"

func clicks(names ...string) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		for _, name := range names {
			err := tt.Click(name)
			for i := 0; err != nil && i < 12; i++ {
				tt.Scroll(ui.Point{X: 200, Y: 300}, 0, 160)
				settle(tt)
				err = tt.Click(name)
			}
			if err != nil {
				log.Print(err)
			}
			tt.Advance(time.Second)
		}
	}
}

func lens(func(string)) ui.Element {
	const n, cell = 29, 5
	r := rand.New(rand.NewPCG(4, 2))
	return ui.Box().Style(s.Background(s.RGB(52, 55, 62)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Box().Style(s.Size(s.Px(n*cell+28)), s.Radius(4), s.Background(s.RGB(236, 236, 238))).Draw(func(p *ui.Painter, b ui.Rect) {
			for y := range n {
				for x := range n {
					on := r.IntN(2) == 0
					for _, at := range [][2]int{{0, 0}, {n - 7, 0}, {0, n - 7}} {
						if dx, dy := x-at[0], y-at[1]; dx >= -1 && dy >= -1 && dx <= 7 && dy <= 7 {
							edge := dx == 0 || dy == 0 || dx == 6 || dy == 6
							on = dx >= 0 && dy >= 0 && dx < 7 && dy < 7 && (edge || dx > 1 && dx < 5 && dy > 1 && dy < 5)
						}
					}
					if on {
						p.Fill(ui.Rect{X: b.X + 14 + float32(x*cell), Y: b.Y + 14 + float32(y*cell), W: cell, H: cell}, s.RGB(18, 18, 20), 0)
					}
				}
			}
		})
	})
}

func machineShots() []shot {
	camera := func(st phone.CameraState) func(*phone.Hooks) {
		return func(h *phone.Hooks) {
			h.Scan, h.Camera, h.CameraSettings = lens, func() phone.CameraState { return st }, func() {}
		}
	}
	pairs := func(name string, state dc.TransportState, waits bool, fail error) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			m := phonetest.New().Machines[1]
			m.Name, m.Status.State = name, state
			if state == dc.TransportDown {
				m = phonetest.Down(m)
				m.Advice = "Turn on Tailscale on this device, or join the same Wi-Fi network as " + name + "."
			}
			b.Machines = append(b.Machines, m)
			b.OnPair = func(ctx context.Context, _, _ string, step func(phone.PairStep)) (phone.Paired, error) {
				step(phone.PairStep{Machine: name, Check: "482913"})
				if errors.Is(fail, context.Canceled) {
					<-ctx.Done()
				}
				return phone.Paired{Name: name, Waits: waits}, fail
			}
			a.OpenLink("tuios://pair?x")
		}
	}
	pair := func(name string, state dc.TransportState, fail error) func(*phone.App, *phonetest.Backend) {
		return pairs(name, state, false, fail)
	}
	settle := func(tt *ui.Tester) {
		for range 10 {
			time.Sleep(5 * time.Millisecond)
			tt.Advance(300 * time.Millisecond)
		}
	}
	fault := func(k phone.PairFault, name, text, next string) error {
		return &phone.PairError{Fault: k, Machine: name, Text: text, Next: next}
	}
	machine := func(name string, change func(m *phone.Machine)) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			m := b.Machines[1]
			m.Name = name
			m.Rights = phone.Rights{May: map[string]bool{"list": true, "write": true, "open": false, "respond": true, "mail": true, "transcripts": true, "preview": false}, Table: "[hosts.phone]"}
			m.Status.DaemonVersion = "v0.14.0"
			if change != nil {
				change(&m)
			}
			b.Machines[1] = m
			a.SetTab(phone.TabMore)
		}
	}
	open := func(name string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			for _, i := range tt.AccessAll() {
				if i.Role == ui.RoleButton && len(i.Name) > len(name) && i.Name[:len(name)] == name {
					if err := tt.Click(i.Name); err != nil {
						tt.Scroll(ui.Point{X: 160, Y: 260}, 0, i.UnclippedBounds.Y-104)
						settle(tt)
						clicks(i.Name)(tt)
					}
					tt.Advance(time.Second)
					return
				}
			}
			log.Print("no machine ", name)
		}
	}
	down := func(advice, detail string) func(m *phone.Machine) {
		return func(m *phone.Machine) {
			*m = phonetest.Down(*m)
			m.Advice, m.Status.Detail = advice, detail
			m.Seen = phonetest.Now.Add(-40 * time.Minute)
		}
	}
	lost := func(n int) func(*phone.App, *phonetest.Backend) {
		return func(_ *phone.App, b *phonetest.Backend) {
			for i := range b.Machines {
				b.Machines[i] = phonetest.Down(b.Machines[i])
				b.Machines[i].NoRoute = true
				b.Machines[i].Advice = "Join the same Wi-Fi network as " + b.Machines[i].Name + ". Check that " + b.Machines[i].Name + " is on."
				b.Machines[i].State.Refreshed = phonetest.Now.Add(-4 * time.Minute)
				b.Machines[i].Seen = b.Machines[i].State.Refreshed
			}
			b.Machines = slices.Clip(b.Machines[:n])
		}
	}
	return []shot{
		{name: "idle", prep: func(_ *phone.App, b *phonetest.Backend) {
			b.Machines = b.Machines[1:2]
			b.Machines[0].State.Agents, b.Machines[0].State.Inbox = nil, appui.Inbox{}
		}},
		{name: "idle-bare", prep: func(_ *phone.App, b *phonetest.Backend) {
			b.Machines = b.Machines[1:2]
			b.Machines[0].State = appui.State{Up: true}
		}},
		{name: "lost-all", prep: lost(3)},
		{name: "lost-one", prep: lost(1)},
		{name: "lost-bare", prep: func(a *phone.App, b *phonetest.Backend) {
			lost(1)(a, b)
			b.Machines[0].State = appui.State{}
		}},
		{name: "pair-scan", hooks: camera(phone.CameraOn), act: clicks("More", "Add a machine")},
		{name: "pair-ask", hooks: camera(phone.CameraAsk), act: clicks("More", "Add a machine")},
		{name: "pair-off", hooks: camera(phone.CameraOff), act: clicks("More", "Add a machine")},
		{name: "pair-none", act: clicks("More", "Add a machine", "Paste")},
		{name: "pair-compare", prep: pair("studio", dc.TransportConnecting, context.Canceled), act: settle},
		{name: "pair-compare-long", prep: pair(longMachine, dc.TransportConnecting, context.Canceled), act: settle},
		{name: "pair-name", prep: pair("studio", dc.TransportConnecting, phone.ErrNameInUse), act: settle},
		{name: "pair-failed", prep: pair("studio", dc.TransportConnecting, fault(phone.PairUnreachable, "studio", "The app cannot reach studio.", "Turn on Tailscale on this device, or join the same Wi-Fi network as studio.")), act: settle},
		{name: "pair-used", prep: pair(longMachine, dc.TransportConnecting, fault(phone.PairUsed, longMachine, "This code does not work any more.", "Run tuios pair on "+longMachine+" again, then use the new code.")), act: settle},
		{name: "pair-done", prep: pair("studio", dc.TransportUp, nil), act: settle},
		{name: "pair-waits", prep: pairs("studio", dc.TransportUp, true, nil), act: settle},
		{name: "pair-saved", prep: pair("studio", dc.TransportDown, nil), act: settle},
		{name: "address", act: func(tt *ui.Tester) {
			clicks("More", "Add a machine", "Type an address")(tt)
		}},
		{name: "address-failed", prep: func(_ *phone.App, b *phonetest.Backend) {
			b.OnAdd = func(string, string) (string, error) {
				return "", errors.New("Not connected. Join the same Wi-Fi network as 192.168.1.20. Check that 192.168.1.20 is on.")
			}
		}, act: func(tt *ui.Tester) {
			clicks("More", "Add a machine", "Type an address")(tt)
			if f, ok := tt.AccessByRole(ui.RoleTextField, "Address"); ok {
				tt.ClickAt(f.Bounds.Center())
			}
			tt.Type("me@192.168.1.20")
			clicks("Connect")(tt)
			settle(tt)
		}},
		{name: "machine-up", prep: machine("laptop", nil), act: open("laptop")},
		{name: "machine-hold", prep: machine("laptop", down("Start laptop, then try again.", "")), act: func(tt *ui.Tester) {
			for _, i := range tt.AccessAll() {
				if i.Role == ui.RoleButton && strings.HasPrefix(i.Name, "laptop, ") {
					p := i.Bounds.Center()
					tt.FingerDown(p)
					tt.Advance(700 * time.Millisecond)
					tt.FingerUp(p)
					break
				}
			}
			settle(tt)
		}},
		{name: "machine-long", prep: machine(longMachine, func(m *phone.Machine) {
			m.Addrs = []string{longMachine + ":22", "192.168.1.20:22", "[2001:db8:85a3::8a2e:370:7334]:22"}
			m.Addr = m.Addrs[0]
		}), act: open(longMachine)},
		{name: "machine-down", prep: machine("laptop", down("Turn on Tailscale on this device, or join the same Wi-Fi network as laptop.", "dial tcp 192.168.1.20:22: i/o timeout")), act: open("laptop")},
		{name: "machine-refused", prep: machine(longMachine, func(m *phone.Machine) {
			down(longMachine+" does not accept the key of this device. Pair the machine again.", "ssh: handshake failed: ssh: unable to authenticate")(m)
			m.NoRoute, m.PairAgain = false, true
		}), act: open(longMachine)},
		{name: "machine-forget", prep: machine("laptop", down("Start laptop, then try again.", "")), act: func(tt *ui.Tester) {
			open("laptop")(tt)
			clicks("Forget this machine")(tt)
		}},
	}
}
