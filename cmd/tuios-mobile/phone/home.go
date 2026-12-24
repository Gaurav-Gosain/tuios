package phone

import (
	"cmp"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// entry is a row of Home as it shows. It holds values only, so a row stays as
// it is while nothing in it changed.
type entry struct {
	key, name, where, words, why string
	harness                      string
	lamp                         lamp
	since                        int64
	timer                        bool
	seen                         string
	to                           Route
}

func entryOf(r Row) entry {
	e := entry{key: r.Key(), name: r.Name(), where: meta(r.Session(), r.Machine), words: cmp.Or(r.Line(), r.Task()), harness: r.Harness(), lamp: lampOf(r), since: r.Since,
		timer: r.State == dc.AgentWorking && r.Item == nil, to: routeOf(r)}
	if r.Item != nil {
		e.seen = seenKey(r.Machine, r.Item.ID)
	}
	return e
}

// routeOf is where a touch on r leads: to the thing itself (appui.TouchOf).
func routeOf(r Row) Route {
	to := Route{Kind: routeItem, Machine: r.Machine, Session: r.Session(), Window: r.Window(), Title: r.Name(), Harness: r.Harness()}
	switch appui.TouchOf(r.Agent, r.Item) {
	case appui.TouchTalk:
		to.Kind = routeTalk
	case appui.TouchPane:
		to.Kind = routePane
	default:
		if r.Item != nil {
			to.Label = r.Item.ID
		}
	}
	return to
}

func entries(rows []Row) []entry {
	out := make([]entry, len(rows))
	for i, r := range rows {
		out[i] = entryOf(r)
	}
	return out
}

func questions(b Inbox) []Row {
	if b.Decision == nil {
		return b.Waiting
	}
	return append([]Row{*b.Decision}, b.Waiting...)
}

func (a *App) home() {
	title := func() string {
		a.on()
		n := len(questions(a.inbox.Get()))
		switch {
		case len(a.snap.Machines) == 0:
			return "Connect a machine"
		case n == 1:
			return "1 question"
		case n > 1:
			return strconv.Itoa(n) + " questions"
		}
		return "No questions"
	}
	a.main(title, func() string { return homeLine(a.inbox.Get()) }, true, func() {
		a.awayMachines()
		a.firstUse()
		groups := []struct {
			label string
			rows  func(Inbox) []Row
		}{
			{"Needs you", questions},
			{"Stopped", func(b Inbox) []Row { return b.Failed }},
			{"At work", func(b Inbox) []Row { return b.Working }},
			{"Finished", func(b Inbox) []Row { return b.Done }},
			{"Snoozed", func(b Inbox) []Row { return b.Snoozed }},
		}
		for _, g := range groups {
			rows := ui.NewMemoFunc(func() []entry { return entries(g.rows(a.inbox.Get())) }, equalEntries)
			ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
				section(g.label, func() string { return strconv.Itoa(len(rows.Get())) })
				column(s.Gap(2), s.MarginX(-12)).Children(func() {
					ui.For(rows, func(e entry) string { return e.key }, a.homeRow)
				})
			})
		}
	})
}

func equalEntries(x, y []entry) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// homeLine is the line under the title: "2 at work, 1 finished, 1
// stopped".
func homeLine(b Inbox) string {
	var parts []string
	for _, p := range []struct {
		n    int
		word string
	}{{len(b.Working), "at work"}, {len(b.Done), "finished"}, {len(b.Failed), "stopped"}} {
		if p.n > 0 {
			parts = append(parts, strconv.Itoa(p.n)+" "+p.word)
		}
	}
	return strings.Join(parts, ", ")
}

func (a *App) homeRow(e entry) {
	open := func() bool {
		r, ok := a.top()
		return ok && a.wide() && a.path(r) == a.path(e.to)
	}
	face := tap(e.name+", "+e.where+", "+e.words, func() { a.Open(e.to, a.isWide()) }).
		Style(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(12), s.Padding(11, 12), s.Radius(16), s.Background(func() s.Color {
			if open() {
				return tone.Sel
			}
			return s.Transparent
		})).AccessSelected(open).Children(func() {
		ui.Box().Style(s.PaddingTop(2)).Children(func() { tile(e.harness, appui.PhoneTile, e.lamp, tone.Ground) })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			row(s.Gap(8)).Children(func() {
				line(e.name, font.Name, tone.Text)
				line(e.where, font.Line, tone.Text3).Style(s.Grow(1), s.Basis(0))
				txt(func() string {
					a.clock.Get()
					return Age(a.now(), e.since, e.timer)
				}, font.Line, tone.Text3).Style(s.FontFeatures("cv11, ss01, tnum"), s.NoWrap(true))
			})
			if e.words != "" {
				txt(e.words, font.Line, tone.Text2).Style(s.MaxLines(2))
			}
		})
	})
	if e.seen != "" {
		a.lights(face, e.seen)
	}
}

// awayMachines says which machines do not answer, one line each.
func (a *App) awayMachines() {
	away := ui.NewMemo(func() string {
		a.on()
		var out []string
		for _, m := range a.snap.Machines {
			if m.Up() {
				continue
			}
			words := m.Name + " does not answer."
			if m.Status.State == dc.TransportConnecting {
				words = "Connecting to " + m.Name + "."
			}
			if len(m.State.Agents) > 0 {
				words += " Its agents show as they were."
			}
			out = append(out, words)
		}
		return strings.Join(out, "\n")
	})
	ui.Show(func() bool { return away.Get() != "" }, func() {
		txt(away, font.Small, tone.Text2).Style(s.PaddingTop(8))
	})
}

// firstUse is Home before the app knows a machine: one next step.
func (a *App) firstUse() {
	ui.Show(func() bool {
		a.on()
		return len(a.snap.Machines) == 0
	}, func() {
		column(s.PaddingTop(8), s.Gap(24)).Children(func() {
			txt("Run tuios pair on the machine, then scan the code that it shows.", font.Body, tone.Text2)
			button("Scan the code", lookMain, a.goTo(routePair, "Add a machine"))
		})
	})
}
