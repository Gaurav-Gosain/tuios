package phone

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// helper is an agent that works for another one: in a pane of its own, or
// inside the agent.
type helper struct {
	key, harness, name, words string
	since                     int64
	lamp                      lamp
	// to is the conversation of a helper in a pane. One inside its agent has
	// none.
	to    Route
	pane  bool
	stops bool
}

// helpersOf are the helpers of the agent at r that work or that need the person,
// and then the ones that are done.
func (a *App) helpersOf(r Route) []helper {
	var out []helper
	for _, h := range a.helpers(r) {
		to := pageOf(routeTalk, h)
		x := helper{key: to.key(), harness: h.Agent.Harness, name: h.Name(), since: h.Since, lamp: lampOf(h), to: to, pane: true, stops: h.State == dc.AgentWorking && steers(h.Agent)}
		x.words = oneLine(cmp.Or(h.Agent.Message, h.Agent.Reason), 160)
		if x.lamp == lampNeed {
			x.words = "Waiting for you"
			if h.Item != nil {
				x.words = "Asks: " + oneLine(cmp.Or(h.Item.Summary, "a question"), 160)
			}
		}
		out = append(out, x)
	}
	if ag := a.rowAt(r).Agent; ag != nil {
		for _, h := range ag.SubagentList {
			if h.State != "running" {
				continue
			}
			out = append(out, helper{key: h.ID, harness: ag.Harness, name: oneLine(cmp.Or(h.Description, h.Type, "Helper"), 80), words: oneLine(cmp.Or(h.Now, h.Last), 160), since: h.StartedAt, lamp: lampWork})
		}
	}
	slices.SortStableFunc(out, func(x, y helper) int { return cmp.Compare(x.order(), y.order()) })
	return out
}

func (h helper) order() int {
	switch h.lamp {
	case lampNeed, lampErr:
		return 0
	case lampWork:
		return 1
	}
	return 2
}

func (h helper) busy() bool { return h.order() < 2 }

// helpersRow shows who works for the agent, at the end of its conversation.
func (a *App) helpersRow(t *talk) {
	now := ui.NewMemoFunc(func() []helper { a.on(); return a.helpersOf(t.r) }, slices.Equal)
	busy := ui.NewMemoFunc(func() []helper {
		return slices.DeleteFunc(slices.Clone(now.Get()), func(h helper) bool { return !h.busy() })
	}, slices.Equal)
	words := func() said {
		if n := len(busy.Get()); n > 0 {
			return said{plural(n, "helper", "helpers"), plural(n, "works", "work")[len(itoa(n))+1:]}
		}
		return said{plural(len(now.Get()), "helper", "helpers"), "finished"}
	}
	panes := func() bool { return slices.ContainsFunc(now.Get(), func(h helper) bool { return h.pane }) }
	row(s.Gap(8)).Children(func() {
		tap(func() string { return words().String() }, a.over(t.r, routeWorkers)).Disabled(func() bool { return !panes() }).DimDisabled(false).Style(foldStyle, s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			signBox(func() { Icon("users", 20, tone.Text3) })
			ui.RichText(func() {
				ui.Text(func() string { return words().verb }).Style(s.FontWeight(500), s.TextColor(tone.Text))
				ui.Text(func() string { return " " + words().object }).Style(s.TextColor(tone.Text2))
			}).Style(face(fontStep), tabular, shortLine(), s.TextAlign(s.Start))
		})
		ui.Show(func() bool {
			n := 0
			for _, h := range busy.Get() {
				if h.stops {
					n++
				}
			}
			return n > 1
		}, func() {
			tap("Stop all", func() {
				for _, h := range busy.Peek() {
					if h.stops {
						a.stopTalk(&talk{r: h.to})
					}
				}
			}).Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() { txt("Stop all", fontResult, tone.Text2) })
		})
	})
	column(s.PaddingLeft(stepIndent)).Children(func() {
		ui.For(busy, func(h helper) string { return h.key }, a.helperRow)
	})
}

func (a *App) helperRow(h helper) {
	face := func() {
		ui.DynamicOn(a.pageTone, func(under s.Color) { tile(h.harness, 34, h.lamp, under) })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			line(h.name, font.Header, tone.Text).Style(s.TextAlign(s.Start))
			if h.words != "" {
				clr := tone.Text2
				if h.lamp == lampNeed {
					clr = tone.Need
				}
				line(h.words, fontResult, clr).Style(s.TextAlign(s.Start))
			}
		})
		txt(func() string { a.clock.Get(); return Age(a.now(), h.since, h.lamp == lampWork) }, fontResult, tone.Text3).Style(s.NoShrink(true), tabular)
	}
	large := func() bool { return a.scale() >= hugeText }
	// With large text the button goes below the words, so a card shows whose
	// button it is.
	at := func(big float32) func() float32 {
		return func() float32 {
			if large() {
				return big
			}
			return 0
		}
	}
	card := func() s.Color {
		if large() {
			return tone.Well
		}
		return s.Transparent
	}
	row(s.Gap(10), s.MinHeight(58), s.Wrap(large), s.Justify(s.End), s.MarginTop(at(10)), s.PaddingX(at(14)), s.PaddingY(at(12)), s.Radius(18), s.Background(card)).Children(func() {
		look := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(12), s.Grow(1), s.Basis(func() s.Length {
			if large() {
				return s.Percent(100)
			}
			return s.Px(0)
		}), s.MinWidth(0), s.MinHeight(54))
		if h.pane {
			tap(strings.TrimSpace(h.name+", "+h.words), func() { a.Open(h.to, false) }).Style(look).Children(face)
		} else {
			ui.Row().Style(look).Children(face)
		}
		act := func(label string, fn func()) {
			tap(label+" "+h.name, fn).Style(s.PaddingX(14), s.Radius(14), s.Background(tone.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { txt(label, font.Section, tone.Text) })
		}
		switch {
		case h.pane && h.lamp == lampNeed:
			act("Answer", func() { a.Open(h.to, false) })
		case h.stops:
			act("Stop", func() { a.stopTalk(&talk{r: h.to}) })
		}
	})
}

// helperUpdates are the messages between the agent and its helpers that came
// before an answer.
func (a *App) helperUpdates(t *talk, key string) {
	ui.DynamicOn(func() int { a.on(); return len(t.mail.byReply[key]) }, func(n int) {
		if n == 0 {
			return
		}
		wrote := map[string]bool{}
		for i, u := range t.mail.byReply[key] {
			words, first := said{u.name, "wrote"}, false
			switch {
			case u.sent:
				words, first = said{"Wrote to", u.name}, true
				wrote[u.pane] = true
			case wrote[u.pane]:
				words.object = "answered"
			}
			a.mailStep(t, "mail-"+key+"-"+itoa(i), words, first, u)
		}
		ui.Box().Style(s.Height(8))
	})
}

func (a *App) mailStep(t *talk, id string, w said, verbFirst bool, u helperUpdate) {
	open := a.isOpen(t, id)
	head, rest, _ := strings.Cut(strings.TrimSpace(u.text), "\n")
	more := strings.TrimSpace(rest) != "" || len([]rune(head)) > 40
	content := func() {
		signBox(func() { Icon("mail", 20, tone.Text3) })
		a.stepWords(func() {
			if verbFirst {
				saidText(w, false).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
				return
			}
			ui.RichText(func() {
				ui.Text(w.verb).Style(s.TextColor(tone.Text), s.FontWeight(500))
				ui.Text(" " + w.object).Style(s.TextColor(tone.Text2))
			}).Style(face(fontStep), s.TextAlign(s.Start), shortLine(), s.Grow(1), s.Basis(0), s.MinWidth(0))
		}, func() {
			txt(func() string { a.clock.Get(); return clockOf(a.now(), u.at) }, fontResult, tone.Text3).Style(s.NoShrink(true), tabular)
		}, func() {
			ui.Show(func() bool { return !more || !open() }, func() { line(head, fontStep, tone.Text3).Style(s.TextAlign(s.Start)) })
		})
	}
	style := s.Of(foldStyle, s.Align(s.Start), s.PaddingY(11))
	if !more {
		ui.Row().Style(style).Children(content)
		return
	}
	tap(w.String()+", "+head, func() { a.unfold(t, id) }).Expanded(open).Style(style).Children(content)
	ui.Show(open, func() {
		panel(func() {
			txt(u.text, font.Line, tone.Text).Selectable().Style(s.Padding(14, 16))
		})
	})
}

// settle shows the lines of a step that just ended, and closes them.
func (a *App) settle(st *appui.Step, w said) {
	on := ui.NewSignal(true)
	ui.Current().After(0, func() { on.Set(false) })
	ui.Show(on.Get, func() {
		column(ui.Animate(rowMove), s.Exit(s.Opacity(0), s.Collapse(true))).Children(func() { a.liveWell(st, w) })
	})
}
