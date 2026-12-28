package main

import (
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// hardDevices are the sizes that break a layout first: a small phone, a phone on
// its side, an upright tablet and a half-folded phone.
var hardDevices = []device{
	{"small", 360, 740, ui.Insets{Top: 24, Bottom: 16}},
	{"mini", 360, 640, ui.Insets{Top: 24, Bottom: 16}},
	{"land", 874, 402, ui.Insets{Left: 62, Right: 62, Bottom: 21}},
	{"tall", 834, 1194, ui.Insets{Top: 32, Bottom: 20}},
	{halfFolded, 701, 841, ui.Insets{Top: 24, Bottom: 20}},
}

// halfFolded is a device that stands like a laptop, with the fold across.
const halfFolded = "folded"

// hardShots are the states that people forget: long names, many agents, no agent,
// no answer from any machine. Add the hard cases of your screen here.
func hardShots() []shot {
	long := func(_ *phone.App, b *phonetest.Backend) {
		m := &b.Machines[0]
		m.Name = "gpu-workstation-in-the-basement-office"
		m.State.Sessions = append([]dc.SessionRow{{Name: "customer-portal-frontend-redesign"}, {Name: "batch"}}, m.State.Sessions...)
		for i := range m.State.Agents {
			m.State.Agents[i].Name = "refactor-the-authentication-and-session-layer-" + strconv.Itoa(i)
			m.State.Agents[i].Session = "customer-portal-frontend-redesign"
		}
		for i := range m.State.Items {
			m.State.Items[i].Session = "customer-portal-frontend-redesign"
			m.State.Items[i].Name = "refactor-the-authentication-and-session-layer-" + strconv.Itoa(i)
		}
		for i := range 18 {
			m.State.Agents = append(m.State.Agents, dc.Agent{Window: "x" + strconv.Itoa(i), Session: "batch", Name: "worker-" + strconv.Itoa(i), Harness: "claude-code", State: dc.AgentWorking, StateAt: phonetest.Ago(time.Duration(i) * time.Hour), Message: "Running go test ./..."})
		}
		m.State.Inbox = appui.BuildInbox(m.State.Agents, m.State.Items)
	}
	calm := func(_ *phone.App, b *phonetest.Backend) {
		m := &b.Machines[0]
		m.State.Items = nil
		m.State.Agents = m.State.Agents[2:]
		m.State.Inbox = appui.BuildInbox(m.State.Agents, nil)
	}
	none := func(_ *phone.App, b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		b.Machines[0].State = appui.State{Up: true, Sessions: []dc.SessionRow{}}
	}
	view := func(id string, prep func(*phone.App, *phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) { prep(a, b); a.SetHome(id) }
	}
	return []shot{
		{name: "hard-home-ask-long", prep: view("ask", long)},
		{name: "hard-home-ask-calm", prep: view("ask", calm)},
		{name: "hard-home-ask-none", prep: view("ask", none)},
		{name: "hard-home-projects-long", prep: view("projects", long)},
		{name: "hard-home-projects-calm", prep: view("projects", calm)},
		{name: "hard-home-projects-none", prep: view("projects", none)},
		{name: "hard-long", prep: long},
		{name: "hard-long-more", prep: func(a *phone.App, b *phonetest.Backend) { long(a, b); a.SetTab(phone.TabMore) }},
		{name: "hard-no-question", prep: calm},
		{name: "hard-no-agent", prep: none},
		{name: "hard-all-down", prep: func(_ *phone.App, b *phonetest.Backend) {
			for i := range b.Machines {
				b.Machines[i] = phonetest.Down(b.Machines[i])
			}
		}},
		{name: "hard-search", prep: func(a *phone.App, _ *phonetest.Backend) { a.SetTab(phone.TabMore) }, act: func(tt *ui.Tester) {
			click("Search all actions")(tt)
			tt.Advance(time.Second)
			click("Search")(tt)
			tt.Type("terminal")
		}},
		{name: "hard-open", act: click("auth-refresh")},
	}
}
