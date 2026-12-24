package main

import (
	"log"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func tailShots() []shot {
	in := func(st phone.TailnetState) func(*phone.Hooks) {
		return func(h *phone.Hooks) {
			h.Scan = lens
			h.Tailnet = phonetest.NewTailnet(st)
		}
	}
	walk := func(names ...string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			for _, name := range names {
				if err := tt.Click(name); err != nil {
					log.Print(err)
				}
				for range 4 {
					tt.Advance(300 * time.Millisecond)
					time.Sleep(10 * time.Millisecond)
				}
			}
		}
	}
	more := func(a *phone.App, _ *phonetest.Backend) { a.SetTab(phone.TabMore) }
	none := func(_ *phone.App, b *phonetest.Backend) { b.Machines = nil }
	page := func(a *phone.App, b *phonetest.Backend) {
		none(a, b)
		a.OpenTailscale()
	}
	soon := phonetest.SignedIn()
	soon.Expires = phonetest.Now.Add(3 * 24 * time.Hour)
	asked := phone.TailnetState{Phase: phone.TailnetSignIn, Asked: true, Since: phonetest.Now.Add(-12 * time.Second), Page: phonetest.SignInPage}
	ended := phone.TailnetState{Phase: phone.TailnetSignIn, Expired: true}
	offline := phone.TailnetState{Phase: phone.TailnetSignIn, Asked: true, Since: phonetest.Now.Add(-48 * time.Second)}
	refused := phone.TailnetState{Phase: phone.TailnetSignIn, Asked: true, Problem: "this device was removed from the account"}
	list := func(change func(*phonetest.Tailnet)) func(*phone.Hooks) {
		return func(h *phone.Hooks) {
			n := phonetest.NewTailnet(phonetest.SignedIn())
			change(n)
			h.Scan, h.Tailnet = lens, n
		}
	}
	return []shot{
		{name: "tail-first", hooks: in(phone.TailnetState{}), prep: none},
		{name: "tail-add", hooks: in(phone.TailnetState{}), prep: more, act: walk("Add a machine")},
		{name: "tail-off", hooks: in(phone.TailnetState{}), prep: page},
		{name: "tail-page", hooks: in(asked), prep: page},
		{name: "tail-offline", hooks: in(offline), prep: page},
		{name: "tail-refused", hooks: in(refused), prep: page},
		{name: "tail-approval", hooks: in(phone.TailnetState{Phase: phone.TailnetApproval, Asked: true}), prep: page},
		{name: "tail-looking", hooks: list(func(n *phonetest.Tailnet) { n.Slow = true }), prep: page},
		{name: "tail-nobody", hooks: list(func(n *phonetest.Tailnet) { n.Clear() }), prep: page},
		{name: "tail-ended", hooks: in(ended), prep: page},
		{name: "tail-on", hooks: in(soon), prep: page},
		{name: "tail-pick", hooks: in(phonetest.SignedIn()), prep: page, act: walk("nas")},
		{name: "tail-leave", hooks: in(phonetest.SignedIn()), prep: page, act: walk("Sign out")},
		{name: "tail-lost", hooks: in(ended), prep: func(a *phone.App, b *phonetest.Backend) {
			b.Machines[2] = phonetest.Down(b.Machines[2])
			b.Machines[2].NoRoute, b.Machines[2].SignIn = true, true
			b.Machines[2].Advice = "The Tailscale sign-in of this device ended. Sign in again."
			a.SetTab(phone.TabMore)
		}, act: walk("build-01, The Tailscale sign-in of this device ended. Sign in again.")},
	}
}
