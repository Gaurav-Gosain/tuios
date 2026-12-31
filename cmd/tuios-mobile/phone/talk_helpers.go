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

type helper struct {
	key, harness, name, words string
	since                     int64
	lamp                      lamp
	to                        Route
	pane                      bool
	stops                     bool
	asks                      bool
}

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

type crew struct {
	needs, stopped, works, done int
	held                        int
	one                         helper
	marks                       [2]string
}

func crewOf(all []helper, bar bool) crew {
	var c crew
	for i, h := range all {
		if i < len(c.marks) {
			c.marks[i] = h.harness
		}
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

func (c crew) priority() (string, lamp, int) {
	switch {
	case c.held > 0:
		n := c.held + c.needs
		return itoa(n) + " waiting", lampNeed, n
	case c.needs > 0:
		return plural(c.needs, "needs you", "need you"), lampNeed, c.needs
	case c.stopped > 0:
		return itoa(c.stopped) + " stopped", lampErr, c.stopped
	case c.works > 0:
		return itoa(c.works) + " at work", lampWork, c.works
	}
	return "Finished", lampOff, c.done
}

func (a *App) helpersRow(t *talk) {
	now := ui.NewMemo(func() crew { a.on(); return crewOf(a.helpersOf(t.r), t.asking.Get()) })
	opensLine(func() string { return now.Get().String() }, t.helpers, func() {
		ui.DynamicOn(now.Get, func(c crew) {
			words, l, n := c.priority()
			color := l.color()
			if l == lampWork {
				color = tone.Text2
			}
			total := c.busy() + c.held + c.done
			if total == 1 && c.one.key != "" {
				tile(c.one.harness, 24, lampOff, tone.Raised)
				line(c.one.name, fontStep, tone.Text).Style(s.FontWeight(500), s.MaxWidth(s.Percent(50)), s.NoShrink(true))
				clr := tone.Text2
				if l == lampNeed || l == lampErr {
					clr = l.color()
				}
				line(c.one.words, fontStep, clr).Style(s.MinWidth(0), s.Shrink(1))
				return
			}
			room := func() float32 { return (t.page().Width - 2*margin) / a.scale() }
			ui.DynamicOn(func() bool { return room() < 224 }, func(compact bool) {
				face := fontStep
				if compact {
					face = fontResult
				} else {
					ui.Show(func() bool { return room() >= 350 && total >= 2 }, func() {
						row(s.NoShrink(true)).AccessHidden(true).Children(func() {
							for i, h := range c.marks {
								row(s.Radius(10), s.MarginLeft(float32(-8*i)), s.Padding(2), s.Background(tone.Raised)).Children(func() {
									tile(h, 24, lampOff, tone.Raised)
								})
							}
						})
					}, func() { signBox(func() { Icon("users", 20, l.color()) }) })
				}
				line(plural(total, "helper", "helpers"), face, tone.Text).Style(s.FontWeight(500), tabular, s.MinWidth(0), s.Grow(1), s.Basis(0), s.TextAlign(s.Start))
				if compact && l != lampOff {
					sign := "circle-help"
					switch l {
					case lampWork:
						sign = "play"
					case lampErr:
						sign = "circle-alert"
					}
					row(s.Gap(4), s.NoShrink(true)).Children(func() {
						Icon(sign, 16, l.color())
						line(itoa(n), fontResult, color).Style(s.FontWeight(500), tabular)
					})
					return
				}
				if c.works > 0 && l != lampWork {
					ui.Show(func() bool { return room() >= 330 }, func() {
						line(itoa(c.works)+" at work", fontResult, tone.Text2).Style(tabular)
					})
				}
				line(words, fontResult, color).Style(s.FontWeight(600), tabular, s.NoShrink(true))
			})
		})
	}).Style(s.PaddingX(8), s.Radius(cardRound), s.Background(tone.Fill)).Description(func() string {
		c := now.Get()
		if c.held > 0 {
			return plural(c.held, "helper waits for your answer", "helpers wait for your answer")
		}
		return ""
	})
}

func opensLine(label func() string, open *ui.Signal[bool], content func()) ui.Element {
	return tap(label, func() { open.Set(true) }).Expanded(open.Get).Style(foldStyle, s.MarginX(0), s.NoShrink(true)).Children(func() {
		row(s.Gap(12), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(content)
		Icon("chevron-up", 18, tone.Text3)
	})
}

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
					}).EstimatedRowHeight(64).MadeWhileShown(func(string) bool { return len(keys.Peek()) > 16 })
				})
			}
		})
	})
}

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
		ui.DynamicOn(func() look { h := now.Get(); return look{h.harness, h.lamp} }, func(l look) { tile(l.harness, 32, l.lamp, tone.Sheet) })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			line(func() string { return now.Get().name }, font.Header, tone.Text).Style(s.TextAlign(s.Start))
			ui.Show(func() bool { return now.Get().words != "" }, func() {
				line(func() string { return now.Get().words }, font.Line, tone.Text2).Style(s.TextAlign(s.Start), s.TextColor(func() s.Color {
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
	row(s.Gap(12), s.MinHeight(64), s.Wrap(large), s.Justify(s.End), s.MarginTop(at(8)), s.PaddingX(at(16)), s.PaddingY(func() float32 { return max(8, at(12)()) }), s.Radius(16), s.Background(card)).Children(func() {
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
			tap(func() string { return label + " " + now.Get().name }, fn).Style(s.PaddingX(12), s.Radius(12), s.Background(tone.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { txt(label, font.Line, tone.Text).Style(s.FontWeight(500)) })
		}
		ui.Show(func() bool { return pane && now.Get().lamp == lampNeed }, func() { act("Answer", open) }, func() {
			ui.Show(func() bool { return now.Get().stops }, func() { act("Stop", func() { a.stopWork(now.Peek().to) }) })
		})
	})
}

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

func (a *App) settle(st *appui.Step, w said) {
	on := ui.NewSignal(true)
	ui.Current().After(0, func() { on.Set(false) })
	ui.Show(on.Get, func() {
		column(ui.Animate(rowMove), s.Exit(s.Opacity(0), s.Collapse(true))).Children(func() { a.liveWell(st, w) })
	})
}
