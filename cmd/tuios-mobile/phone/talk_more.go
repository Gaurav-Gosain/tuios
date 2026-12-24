package phone

import (
	"cmp"
	"slices"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const listEvery = 5 * time.Second

// repeat runs fn now and again after each step while the page shows and the
// machine is connected. fn calls next on the main thread when it is done.
func (a *App) repeat(machine string, fn func(next func())) {
	c := ui.Current()
	round := 0
	ui.Watch(func() bool { a.on(); return a.isUp(machine) }, func(up, _ bool) {
		round++
		if !up {
			return
		}
		mine := round
		var run func()
		run = func() {
			if round == mine {
				fn(func() { c.After(listEvery, run) })
			}
		}
		run()
	})
	ui.OnCleanup(func() { round++ })
}

func (a *App) loadingLine() {
	row(s.Gap(10), s.PaddingTop(24)).Children(func() {
		ui.Spinner().Style(s.TextColor(tone.Text3))
		txt("Loading", font.Line, tone.Text2)
	})
}

// messagesPage are the messages between the agent at r and the others: agents,
// machines and the person.
func (a *App) messagesPage(r Route) {
	t := a.talkOf(r)
	a.followQueue(t)
	type state struct {
		loaded bool
		err    string
	}
	now := ui.NewSignal(state{})
	var got []dc.Message
	list := ui.NewMemoFunc(func() []dc.Message { a.on(); return got }, func(x, y []dc.Message) bool {
		return slices.EqualFunc(x, y, func(m, n dc.Message) bool { return m.ID == n.ID && m.Text == n.Text && m.FromName == n.FromName })
	})
	a.repeat(r.Machine, func(next func()) {
		go func() {
			msgs, err := a.B.Thread(r.Machine, r.Session)
			a.later(func() {
				defer next()
				st := state{loaded: true}
				if err != nil {
					st.err = refusedWords(r.Machine, "mail", err)
				} else {
					got = filterThread(msgs, r.Window)
				}
				now.Set(st)
			})
		}()
	})
	a.sub(func() string { a.on(); return "Messages of " + a.nameAt(r) }, func() {
		column(s.MaxWidth(talkWidth)).Children(func() {
			ui.Show(func() bool { return now.Get().err != "" }, func() { txt(func() string { return now.Get().err }, font.Line, tone.Err).Style(s.PaddingTop(12)) })
			ui.Show(func() bool { a.on(); return !now.Get().loaded && !a.isUp(r.Machine) }, func() {
				txt(r.Machine+" is not connected. The messages show here when it connects again.", font.Body, tone.Text2).Style(s.PaddingTop(24))
			})
			ui.Show(func() bool { a.on(); return !now.Get().loaded && a.isUp(r.Machine) }, a.loadingLine)
			ui.Show(func() bool { st := now.Get(); return st.loaded && st.err == "" && len(list.Get()) == 0 }, func() {
				txt("No messages yet.", font.Name, tone.Text).Style(s.PaddingTop(24))
				txt("Messages between this agent and other agents show here.", font.Line, tone.Text2).Style(s.PaddingTop(4))
			})
			ui.For(list, func(m dc.Message) string { return itoa(int(m.ID)) }, func(m dc.Message) { a.mailRow(m, r) })
		})
	})
	a.compose(t)
}

func (a *App) mailRow(m dc.Message, r Route) {
	from := cmp.Or(m.FromName, m.From)
	if m.From != r.Window && (from == "" || strings.Contains(from, "unnamed")) {
		from = "You"
	}
	text := m.Text
	if m.Subject != "" && !strings.HasPrefix(text, m.Subject) {
		text = m.Subject + "\n" + text
	}
	column(s.Gap(4), s.PaddingY(12)).Children(func() {
		row(s.Gap(8)).Children(func() {
			named(fixed(from), font.Name, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			txt(func() string { a.clock.Get(); return Age(a.now(), m.SentAt, false) }, font.Small, tone.Text3).Style(s.NoShrink(true), s.FontFeatures("cv11, ss01, tnum"))
		})
		txt(text, font.Line, tone.Text2).Selectable()
	})
	hairline(0)
}

func filterThread(msgs []dc.Message, window string) []dc.Message {
	if window == "" {
		return msgs
	}
	var out []dc.Message
	for _, m := range msgs {
		if m.From == window || m.To == window || m.To == "" {
			out = append(out, m)
		}
	}
	return out
}

// checkpoint is a copy of the files that tuios keeps when an agent ends a turn.
type checkpoint struct {
	N     int    `json:"n"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	State string `json:"state"`
	At    int64  `json:"at"`
	Turn  int    `json:"turn"`
}

func (k checkpoint) title() string {
	switch {
	case k.Label != "":
		return k.Label
	case k.Kind == "safety":
		return "Before a restore"
	}
	return "Turn " + itoa(k.Turn)
}

func (a *App) checkpointsPage(r Route) {
	type state struct {
		loaded bool
		err    string
	}
	now, round := ui.NewSignal(state{}), 0
	var got []checkpoint
	list := ui.NewMemoFunc(func() []checkpoint { a.on(); return got }, slices.Equal)
	var read func(next func())
	read = func(next func()) {
		round++
		mine := round
		go func() {
			var out struct {
				Checkpoints []checkpoint `json:"checkpoints"`
			}
			err := a.B.Call(r.Machine, "list-checkpoints", map[string]any{"session": r.Session, "window": r.Window}, &out)
			a.later(func() {
				defer next()
				if mine != round {
					return
				}
				st := state{loaded: true}
				if err != nil {
					st.err = refusedWords(r.Machine, "list", err)
				} else {
					slices.Reverse(out.Checkpoints)
					got = out.Checkpoints
				}
				now.Set(st)
			})
		}()
	}
	a.repeat(r.Machine, read)
	a.sub(fixed("Checkpoints"), func() {
		column(s.MaxWidth(talkWidth)).Children(func() {
			txt(func() string {
				a.on()
				return "tuios keeps a copy of the files each time " + a.nameAt(r) + " ends its turn. You can go back to one of them."
			}, font.Line, tone.Text2).Style(s.PaddingTop(8), s.PaddingBottom(16))
			ui.Show(func() bool { return now.Get().err != "" }, func() { txt(func() string { return now.Get().err }, font.Line, tone.Err) })
			ui.Show(func() bool { a.on(); return !now.Get().loaded && !a.isUp(r.Machine) }, func() {
				txt(r.Machine+" is not connected. The checkpoints show here when it connects again.", font.Body, tone.Text2)
			})
			ui.Show(func() bool { a.on(); return !now.Get().loaded && a.isUp(r.Machine) }, a.loadingLine)
			ui.Show(func() bool { st := now.Get(); return st.loaded && st.err == "" && len(list.Get()) == 0 }, func() {
				txt("No checkpoints yet. tuios keeps them in a git repository only.", font.Body, tone.Text2)
			})
			ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
				card(func() {
					ui.For(list, func(k checkpoint) int { return k.N }, func(k checkpoint) {
						item{Icon: "history", Name: fixed(k.title()), First: ui.Untrack(list.Get)[0].N == k.N, NoChevron: true, Line: func() string {
							a.clock.Get()
							words := "Checkpoint " + itoa(k.N)
							if age := Age(a.now(), k.At, false); age != "" {
								words += ", " + age
							}
							return words
						}, Tap: func() { a.askRestore(r, k, func() { read(func() {}) }) }}.show()
					})
				})
			})
		})
	})
}

func (a *App) askRestore(r Route, k checkpoint, then func()) {
	if !a.may(r.Machine, "write") {
		return
	}
	a.askSure("Go back to "+k.title()+"?", "The files of "+a.nameAt(r)+" go back to checkpoint "+itoa(k.N)+". tuios keeps the files as they are now in a new checkpoint first, so you can return to them.", "Go back", func() {
		var out struct {
			Safety struct {
				N int `json:"n"`
			} `json:"safety"`
		}
		if err := a.B.Call(r.Machine, "restore-checkpoint", map[string]any{"session": r.Session, "window": r.Window, "n": k.N}, &out); err != nil {
			a.fail(r.Machine, "The files did not change", err)
			return
		}
		a.Toast("The files are back at checkpoint " + itoa(k.N) + ". Checkpoint " + itoa(out.Safety.N) + " has the files from before.")
		a.later(then)
	})
}

// helpers are the agents that the agent at r started, or that it leads.
func (a *App) helpers(r Route) []Row {
	for _, t := range a.teams() {
		if paneKey(t.Lead.Machine, t.Lead.Agent.Session, t.Lead.Agent.Window) != r.key() {
			continue
		}
		out := make([]Row, 0, len(t.Members))
		for _, m := range t.Members {
			out = append(out, a.rowAt(Route{Machine: m.Machine, Session: m.Agent.Session, Window: m.Agent.Window}))
		}
		return slices.DeleteFunc(out, func(x Row) bool { return x.Agent == nil })
	}
	return nil
}

// helperLine says under the name of an agent how many agents work for it.
func (a *App) helperLine(t *talk) {
	type counts struct{ all, need, work, quiet int }
	now := ui.NewMemo(func() counts {
		a.on()
		var n counts
		for _, h := range a.helpers(t.r) {
			n.all++
			switch lampOf(h) {
			case lampNeed, lampErr:
				n.need++
			case lampWork:
				n.work++
			case lampOff:
				n.quiet++
			}
		}
		return n
	})
	ui.Show(func() bool { return now.Get().all > 0 }, func() {
		words := func() string { return plural(now.Get().all, "agent works for it", "agents work for it") }
		state := func() string {
			switch n := now.Get(); {
			case n.need > 0:
				return plural(n.need, "needs you", "need you")
			case n.work > 0:
				return itoa(n.work) + " at work"
			case n.quiet > 0:
				return itoa(n.quiet) + " quiet"
			}
			return "Finished"
		}
		a.inColumn(func() {
			tap(func() string { return words() + ", " + state() }, a.over(t.r, routeWorkers)).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.MinHeight(48), s.Padding(6, 12, 6, 16), s.MarginBottom(8), s.Radius(18), s.Background(tone.Fill)).Children(func() {
				Icon("bot", 18, tone.Text2)
				line(words, font.Line, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start))
				txt(state, font.Small, tone.Text2).Style(s.NoShrink(true), s.TextColor(func() s.Color {
					if now.Get().need > 0 {
						return tone.Need
					}
					return tone.Text2
				}))
				Icon("chevron-right", 18, tone.Text3)
			})
		})
	})
}

func (a *App) helpersPage(r Route) {
	rows := ui.NewMemoFunc(func() []entry { a.on(); return a.entries(a.helpers(r)) }, equalEntries)
	a.sub(func() string { a.on(); return "Agents of " + a.nameAt(r) }, func() {
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			txt("No agent works for this one now.", font.Body, tone.Text2).Style(s.PaddingTop(24))
		})
		column(s.Gap(2), s.MarginX(-12), s.PaddingTop(8)).Children(func() {
			a.homeRows(rows, nil)
		})
	})
}

// helperUpdate is a message between an agent and one that works for it.
type helperUpdate struct {
	pane, label, text string
	at                int64
}

type helperMail struct {
	busy    bool
	round   int
	byReply map[string][]helperUpdate
}

// followHelpers reads what the agents that work for the agent of t told it, and
// puts it over the reply that came after.
func (a *App) followHelpers(t *talk) {
	type need struct {
		on    bool
		mark  uint64
		takes int
	}
	c := ui.Current()
	ui.Watch(func() need {
		a.on()
		n := need{on: a.onTop(t.r) && a.isUp(t.r.Machine) && t.why == nil && t.conv.Loaded() && len(a.helpers(t.r)) > 0, takes: t.takes}
		if m := a.machineOf(t.r.Machine); m != nil {
			n.mark = m.State.Mark(t.r.Window)
		}
		return n
	}, func(n, _ need) {
		if n.on {
			a.readHelpers(c, t)
		}
	})
}

func (a *App) readHelpers(c *ui.Context, t *talk) {
	if t.mail.busy {
		t.mail.round++
		return
	}
	t.mail.busy = true
	r, round := t.r, t.mail.round
	go func() {
		msgs, err := a.B.Thread(r.Machine, r.Session)
		a.later(func() {
			t.mail.busy = false
			switch {
			case err != nil:
				c.After(talkRetry, func() { a.readHelpers(c, t) })
			case round != t.mail.round:
				a.readHelpers(c, t)
			default:
				t.mail.byReply = updatesByReply(r, a.helpers(r), msgs, t.conv.Blocks())
			}
		})
	}()
}

func updatesByReply(r Route, helpers []Row, msgs []dc.Message, blocks []appui.Block) map[string][]helperUpdate {
	pane := func(machine, window string) string { return strings.ToLower(machine) + "\x00" + window }
	known := map[string]Row{}
	for _, h := range helpers {
		known[pane(h.Machine, h.Window())] = h
	}
	var updates []helperUpdate
	for _, m := range msgs {
		if m.Held || m.SentAt <= 0 || m.Session != "" && m.Session != r.Session {
			continue
		}
		at, peer, to := m.SentAt, "", ""
		switch {
		case m.From == r.Window && m.OriginPane == "":
			peer, to = pane(r.Machine, m.To), "To "
		case m.To == r.Window && !m.Unread:
			peer, at = pane(r.Machine, m.From), max(at, m.ReadAt)
			if m.OriginPane != "" {
				peer = pane(m.OriginLink, m.OriginPane)
			}
		default:
			continue
		}
		h, ok := known[peer]
		if !ok {
			continue
		}
		text := m.Text
		if m.Subject != "" {
			text = strings.TrimSpace(m.Subject + "\n" + text)
		}
		updates = append(updates, helperUpdate{peer, to + h.Name(), text, time.Unix(0, at).UnixMilli()})
	}
	slices.SortStableFunc(updates, func(x, y helperUpdate) int { return cmp.Compare(x.at, y.at) })
	out := map[string][]helperUpdate{}
	var start int64
	for i := range blocks {
		b := &blocks[i]
		if b.Kind != appui.BlockPrompt && b.Kind != appui.BlockProse {
			continue
		}
		end := b.Entry.At
		if b.Kind == appui.BlockProse && start > 0 && end >= start {
			for len(updates) > 0 && updates[0].at <= end {
				if updates[0].at >= start {
					out[b.Key] = append(out[b.Key], updates[0])
				}
				updates = updates[1:]
			}
		}
		start = end
	}
	return out
}

func (a *App) helperUpdates(t *talk, key string) {
	ui.DynamicOn(func() int { a.on(); return len(t.mail.byReply[key]) }, func(n int) {
		if n == 0 {
			return
		}
		list := t.mail.byReply[key]
		from := map[string]bool{}
		for _, u := range list {
			from[u.pane] = true
		}
		label := plural(n, "message", "messages") + " with " + plural(len(from), "agent", "agents")
		id := "mail-" + key
		open := a.isOpen(t, id)
		tap(label, func() { a.unfold(t, id) }).Expanded(open).Style(stepStyle).Children(func() {
			Icon("mail", 19, tone.Text2)
			txt(label, font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextAlign(s.Start))
			chevron(open)
		})
		ui.Show(open, func() {
			column(s.Padding(12, 16), s.Gap(12), s.MarginBottom(12), s.Radius(14), s.Background(tone.Well)).Children(func() {
				for _, u := range list {
					column(s.Gap(3)).Children(func() {
						txt(u.label, font.Section, tone.Text2)
						txt(u.text, font.Line, tone.Text).Selectable()
					})
				}
			})
		})
	})
}
