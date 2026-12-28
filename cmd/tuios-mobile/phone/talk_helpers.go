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
	// asks is set for a question that shows over the message box in its turn.
	asks bool
}

// helpersOf are the helpers of the agent at r that work or that need the person,
// and then the ones that are done.
func (a *App) helpersOf(r Route) []helper {
	var out []helper
	for _, h := range a.helpers(r) {
		to := pageOf(routeTalk, h)
		x := helper{key: to.key(), harness: h.Agent.Harness, name: h.Name(), since: h.Since, lamp: lampOf(h), to: to, pane: true, stops: h.State == dc.AgentWorking && steers(h.Agent), asks: waitsForAnswer(h.Item)}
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
			x := helper{key: h.ID, harness: ag.Harness, name: oneLine(cmp.Or(h.Description, h.Type, "Helper"), 80), words: oneLine(cmp.Or(h.Now, h.Last), 160), since: h.StartedAt, lamp: lampWork}
			if h.State != "running" {
				x.lamp, x.since, x.words = lampOff, h.EndedAt, oneLine(cmp.Or(h.Result, h.Last, "Finished"), 160)
			}
			out = append(out, x)
		}
	}
	if !slices.ContainsFunc(out, func(h helper) bool { return h.pane || h.busy() }) {
		return nil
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

// crew counts the helpers of an agent by what they do.
type crew struct {
	needs, stopped, works, done int
	// held are the ones whose question the line leaves to the bar over the
	// message box.
	held int
	// one is the only helper that is not done.
	one helper
}

// crewOf counts helpers. bar says that a question shows over the message box.
func crewOf(all []helper, bar bool) crew {
	var c crew
	for _, h := range all {
		if bar && h.asks {
			c.held++
			h.words, h.lamp = "Waits for your answer", lampOff
			c.one = h
			continue
		}
		switch h.lamp {
		case lampNeed:
			c.needs++
		case lampErr:
			c.stopped++
		case lampWork:
			c.works++
		default:
			c.done++
			continue
		}
		c.one = h
	}
	if c.busy()+c.held != 1 {
		c.one = helper{}
	}
	return c
}

func (c crew) busy() int { return c.needs + c.stopped + c.works }

// first says how many helpers need the person, and with none how many stopped.
func (c crew) first() (string, lamp) {
	switch {
	case c.needs > 0:
		return plural(c.needs+c.stopped, "needs you", "need you"), lampNeed
	case c.stopped > 0:
		return itoa(c.stopped) + " stopped", lampErr
	}
	return "", lampOff
}

func (c crew) String() string {
	first, _ := c.first()
	works := plural(c.works, "helper works", "helpers work")
	switch {
	case c.one.key != "":
		return strings.TrimSuffix("Helper "+c.one.name+", "+c.one.words, ", ")
	case c.busy()+c.held == 0:
		return plural(c.done, "helper", "helpers") + " finished"
	case first == "" && c.held > 0:
		all := plural(c.held+c.works+c.done, "helper", "helpers")
		if c.works > 0 {
			all += ", " + itoa(c.works) + " at work"
		}
		return all
	case first == "":
		return works
	case c.works == 0:
		return "Helpers: " + first
	}
	return first + ", " + itoa(c.works) + " at work"
}

// helpersRow is one line at the end of the conversation for all who work for
// the agent, whatever their number. A press shows them.
func (a *App) helpersRow(t *talk) {
	now := ui.NewMemo(func() crew { a.on(); return crewOf(a.helpersOf(t.r), t.asking.Get()) })
	opensLine(func() string { return now.Get().String() }, t.helpers, func() {
		ui.DynamicOn(now.Get, func(c crew) {
			part := func(words any, clr s.Color, weight s.Weight) ui.Element {
				look := s.Of(s.FontWeight(weight), s.SingleLine(true), s.MinWidth(0), tabular)
				if fn, ok := words.(func() string); ok {
					return txt(fn, fontStep, clr).Style(look)
				}
				return txt(words.(string), fontStep, clr).Style(look)
			}
			first, l := c.first()
			switch {
			case c.one.key != "":
				signBox(func() { stateDot(c.one.lamp) })
				clr := tone.Text2
				if c.one.lamp == lampNeed {
					clr = tone.Need
				}
				part(c.one.name, tone.Text, 500).Style(s.MaxWidth(s.Percent(50)), s.NoShrink(true))
				part(c.one.words, clr, 400).Style(s.Shrink(1))
			case c.busy() == 0:
				signBox(func() { Icon("users", 20, tone.Text3) })
				part(c.String(), tone.Text2, 400)
			case first == "":
				signBox(func() { stateDot(lampWork) })
				part(func() string {
					words := c.String()
					if fewLetters(t.page().Width, a.scale()) {
						words, _, _ = strings.Cut(words, ",")
					}
					return words
				}, tone.Text, 500)
			default:
				signBox(func() { stateDot(l) })
				part(first, l.color(), 600).Style(s.NoShrink(true))
				if c.works == 0 {
					return
				}
				stateDot(lampWork)
				part(func() string {
					if fewLetters(t.page().Width, a.scale()) {
						return itoa(c.works)
					}
					return itoa(c.works) + " at work"
				}, tone.Text2, 400).Style(s.Shrink(1))
			}
		})
	}).Style(s.MarginX(-8))
}

// opensLine is one quiet line that stands for a list of any length. A press
// shows the list in a sheet.
func opensLine(label func() string, open *ui.Signal[bool], content func()) ui.Element {
	return tap(label, func() { open.Set(true) }).Expanded(open.Get).Style(foldStyle, s.MarginX(0), s.NoShrink(true)).Children(func() {
		row(s.Gap(12), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(content)
		Icon("chevron-up", 18, tone.Text3)
	})
}

// stateDot is the dot of a state, which breathes at work.
func stateDot(l lamp) {
	if l == lampWork {
		breathes(8, l.color()).Style(s.NoShrink(true))
		return
	}
	ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(l.color()))
}

// helpersSheet lists the helpers: first who needs the person, then who works,
// then who is done.
func (a *App) helpersSheet(t *talk) {
	now := ui.NewMemoFunc(func() []helper { a.on(); return a.helpersOf(t.r) }, slices.Equal)
	a.sheet(t.helpers, "Helpers", 0.86, func() {
		column(s.MarginTop(-16)).Children(func() {
			for at, name := range []string{"Need you", "At work", "Finished"} {
				group := ui.NewMemoFunc(func() []helper {
					return slices.DeleteFunc(slices.Clone(now.Get()), func(h helper) bool { return h.order() != at })
				}, slices.Equal)
				ui.Show(func() bool { return len(group.Get()) > 0 }, func() {
					row().Children(func() {
						section(name, func() string { return itoa(len(group.Get())) }).Style(s.Grow(1))
						ui.Show(func() bool {
							n := 0
							for _, h := range group.Get() {
								if h.stops {
									n++
								}
							}
							return n > 1
						}, func() {
							tap("Stop all", func() {
								for _, h := range group.Peek() {
									if h.stops {
										a.stopWork(h.to)
									}
								}
							}).Style(s.Align(s.Center), s.Justify(s.Center), s.PaddingX(14), s.MarginRight(-14), s.MarginTop(2), s.MarginBottom(-14)).Children(func() { txt("Stop all", font.Section, tone.Text) })
						})
					})
					keys := ui.NewMemoFunc(func() []string {
						var out []string
						for _, h := range group.Get() {
							out = append(out, h.key)
						}
						return out
					}, slices.Equal)
					ui.List(keys, func(k string) string { return k }, func(k string, r ui.ListRow) {
						r.Element().Role(ui.RoleGroup)
						last := helper{}
						a.helperRow(t, ui.NewMemo(func() helper {
							for _, h := range group.Get() {
								if h.key == k {
									last = h
								}
							}
							return last
						}))
					}).EstimatedRowHeight(58).MadeWhileShown(func(string) bool { return len(keys.Peek()) > 16 })
				})
			}
		})
	})
}

// helperRow is the row of one helper. It stays while the helper tells what it
// does now, so that a scroll stays smooth and a button keeps its finger.
func (a *App) helperRow(t *talk, now *ui.Memo[helper]) {
	pane := now.Peek().pane
	open := func() {
		t.helpers.Set(false)
		a.Open(now.Peek().to, false)
	}
	face := func() {
		type look struct {
			harness string
			lamp    lamp
		}
		ui.DynamicOn(func() look { h := now.Get(); return look{h.harness, h.lamp} }, func(l look) { tile(l.harness, 34, l.lamp, tone.Sheet) })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			line(func() string { return now.Get().name }, font.Header, tone.Text).Style(s.TextAlign(s.Start))
			ui.Show(func() bool { return now.Get().words != "" }, func() {
				line(func() string { return now.Get().words }, fontResult, tone.Text2).Style(s.TextAlign(s.Start), s.TextColor(func() s.Color {
					if now.Get().lamp == lampNeed {
						return tone.Need
					}
					return tone.Text2
				}))
			})
		})
		txt(func() string { a.clock.Get(); h := now.Get(); return Age(a.now(), h.since, h.lamp == lampWork) }, fontResult, tone.Text3).Style(s.NoShrink(true), tabular)
	}
	words := func() string {
		a.clock.Get()
		h := now.Get()
		if h.lamp != lampWork {
			return inWords(h.name, h.words)
		}
		return inWords(h.name, cmp.Or(h.words, "at work"), forHowLong(a.now(), h.since))
	}
	size := ui.Current().Size()
	large := func() bool { return a.scale() >= hugeText || size.Get().Width < 300*a.scale() }
	// With large text or on a narrow screen the button goes below the words, so a card shows whose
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
	row(s.Gap(10), s.MinHeight(58), s.Wrap(large), s.Justify(s.End), s.MarginTop(at(10)), s.PaddingX(at(14)), s.PaddingY(func() float32 { return max(5, at(12)()) }), s.Radius(18), s.Background(card)).Children(func() {
		look := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(12), s.Grow(1), s.Basis(func() s.Length {
			if large() {
				return s.Percent(100)
			}
			return s.Px(0)
		}), s.MinWidth(0), s.MinHeight(48))
		if pane {
			tap(words, open).Style(look).Children(face)
		} else {
			readsAs(ui.Row().Style(look), words).Children(face)
		}
		act := func(label string, fn func()) {
			tap(func() string { return label + " " + now.Get().name }, fn).Style(s.PaddingX(14), s.Radius(14), s.Background(tone.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { txt(label, font.Section, tone.Text) })
		}
		ui.Show(func() bool { return pane && now.Get().lamp == lampNeed }, func() { act("Answer", open) }, func() {
			ui.Show(func() bool { return now.Get().stops }, func() { act("Stop", func() { a.stopWork(now.Peek().to) }) })
		})
	})
}

// helperUpdates are the messages between the agent and its helpers that came
// before an answer.
func (a *App) helperUpdates(t *talk, key string) {
	ui.DynamicOn(func() int { a.on(); return len(t.mail.byReply[key]) }, func(n int) {
		if n == 0 {
			return
		}
		steps := func() { a.mailSteps(t, key) }
		if id := "mails-" + key; n > 1 {
			open := a.isOpen(t, id)
			words := itoa(n) + " messages with helpers"
			tap(words, func() { a.unfold(t, id) }).Expanded(open).Style(foldStyle).Children(func() {
				signBox(func() { Icon("mail", 20, tone.Text3) })
				line(words, fontStep, tone.Text).Style(s.FontWeight(500), s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start))
				foldSign(open)
			})
			ui.Show(open, func() { column(s.PaddingLeft(stepIndent)).Children(steps) })
		} else {
			steps()
		}
		ui.Box().Style(s.Height(8))
	})
}

func (a *App) mailSteps(t *talk, key string) {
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
		readsAs(ui.Row().Style(style), inWords(w.String(), head)).Children(content)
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
