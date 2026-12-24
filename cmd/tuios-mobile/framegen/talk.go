package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// talkOf opens the conversation of agent i of the first machine.
func talkOf(i int, more ...func(b *phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
	return func(a *phone.App, b *phonetest.Backend) {
		for _, fn := range more {
			fn(b)
		}
		m := &b.Machines[0]
		a.OpenAlert(phone.Row{Machine: m.Name, Agent: &m.State.Agents[i], State: m.State.Agents[i].State})
	}
}

// loaded waits for the conversation, which comes on a goroutine.
func loaded(act ...func(*ui.Tester)) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		for range 40 {
			tt.Advance(20 * time.Millisecond)
			time.Sleep(2 * time.Millisecond)
		}
		for _, fn := range act {
			fn(tt)
			tt.Advance(400 * time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func typed(name, text string) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		click(name)(tt)
		tt.Type(text)
	}
}

func talkShots() []shot {
	many := func(b *phonetest.Backend) { b.Talks["w4"] = appui.Page{Entries: phonetest.LongTalk(), Cursor: "c1"} }
	queue := func(b *phonetest.Backend) {
		b.Waiting = []phone.Queued{
			{ID: "q1", Preview: "When the tests pass, commit it with a short message.", State: "waiting"},
			{ID: "q2", Preview: "Then look at the refund path. It has the same bug, and the test for it does not run on CI because of the build tag.", State: "waiting"},
		}
	}
	return []shot{
		{name: "talk-work", prep: talkOf(2), act: loaded()},
		{name: "talk-work-plan", prep: talkOf(2), act: loaded(click("Plan, 3 of 4, Move payments to their own package"))},
		{name: "talk-work-typed", prep: talkOf(2), act: loaded(typed("Add a message", "Keep the old name as an alias, and say so in the changelog. Do not touch the API of the payments package before I looked at it."))},
		{name: "talk-work-queue", prep: talkOf(2, queue), act: loaded()},
		{name: "talk-menu", prep: talkOf(2), act: loaded(click("Conversation menu"))},
		{name: "talk-asks", prep: talkOf(0), act: loaded()},
		{name: "talk-done", prep: talkOf(3), act: loaded()},
		{name: "talk-done-open", prep: talkOf(3), act: loaded(click("Changed token.go, +6 -1"))},
		{name: "talk-long", prep: talkOf(2, many), act: loaded(func(tt *ui.Tester) { tt.Scroll(ui.Point{X: 220, Y: 400}, 0, -900) })},
		{name: "talk-none", prep: talkOf(4), act: loaded()},
		{name: "talk-no-file", prep: talkOf(4, func(b *phonetest.Backend) { b.Unread = phonetest.NoTranscript() }), act: loaded()},
		{name: "talk-no-right", prep: talkOf(4, func(b *phonetest.Backend) { b.Unread = phonetest.NoGrant() }), act: loaded()},
		{name: "talk-away", prep: talkOf(2, func(b *phonetest.Backend) { b.Machines[0] = phonetest.Down(b.Machines[0]) }), act: loaded()},
		{name: "talk-lost", prep: func(a *phone.App, b *phonetest.Backend) {
			talkOf(2)(a, b)
			lose = func() { b.Machines[0].Status = dc.TransportStatus{State: dc.TransportDown}; a.Redraw() }
		}, act: loaded(func(*ui.Tester) { lose() }, typed("Add a message", "Stop after the tests, I want to look at it first."), click("Send"))},
		{name: "talk-long-names", prep: talkOf(2, long), act: loaded()},
	}
}

var lose func()
