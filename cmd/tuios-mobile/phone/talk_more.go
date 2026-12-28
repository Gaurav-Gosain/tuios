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

type startList func(active func() bool)

func newListPoll[T any](a *App, r Route, read func() ([]T, error), show func([]T, error)) startList {
	return func(active func() bool) { pollList(a, r, active, read, show) }
}

// pollList keeps one timer per visible page. Each new visit or connection
// supersedes outstanding reads, including failures on the old connection.
func pollList[T any](a *App, r Route, active func() bool, read func() ([]T, error), show func([]T, error)) {
	link := func() uint64 {
		a.on()
		if a.away.Get() || !active() {
			return 0
		}
		top, ok := a.top()
		if !ok || top.Kind != r.Kind || top.key() != r.key() {
			return 0
		}
		return a.linkOf(r.Machine)
	}
	round := 0
	var cancel func()
	stop := func() {
		round++
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	ui.OnCleanup(stop)
	ui.Watch(link, func(up, _ uint64) {
		stop()
		if up == 0 {
			return
		}
		mine := round
		current := func() bool { return mine == round && link() == up }
		var run func()
		run = func() {
			if !current() {
				return
			}
			go func() {
				list, err := read()
				a.later(func() {
					if current() {
						show(list, err)
						cancel = a.after(listEvery, run)
					}
				})
			}()
		}
		run()
	})
}

func (a *App) loadingLine() {
	column(s.Width(s.Fill), s.PaddingTop(16)).Children(func() { waits("Loading", true) })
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
	now := ui.NewSignal(state{loaded: t.mail.messages != nil})
	list := ui.NewMemoFunc(func() []dc.Message { a.on(); return t.mail.messages }, func(x, y []dc.Message) bool {
		return slices.EqualFunc(x, y, func(m, n dc.Message) bool { return m.ID == n.ID && m.Text == n.Text && m.FromName == n.FromName })
	})
	t.mail.startList = newListPoll(a, r, func() ([]dc.Message, error) { return a.B.Thread(r.Machine, r.Session) }, func(msgs []dc.Message, err error) {
		st := state{loaded: true}
		if err != nil {
			st.err = refusedWords(r.Machine, "mail", err)
		} else {
			got := filterThread(msgs, r.Window)
			if got == nil {
				got = []dc.Message{}
			}
			t.mail.messages = got
		}
		now.Set(st)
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
	a.compose(t, nil)
	a.waitsSheet(t, routeThread)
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
	t := a.talkOf(r)
	now := ui.NewSignal(state{loaded: t.mail.checkpoints != nil})
	list := ui.NewMemoFunc(func() []checkpoint { a.on(); return t.mail.checkpoints }, slices.Equal)
	t.mail.startList = newListPoll(a, r, func() ([]checkpoint, error) {
		var out struct {
			Checkpoints []checkpoint `json:"checkpoints"`
		}
		err := a.B.Call(r.Machine, "list-checkpoints", map[string]any{"session": r.Session, "window": r.Window}, &out)
		return out.Checkpoints, err
	}, func(list []checkpoint, err error) {
		st := state{loaded: true}
		if err != nil {
			st.err = refusedWords(r.Machine, "list", err)
		} else {
			slices.Reverse(list)
			if list == nil {
				list = []checkpoint{}
			}
			t.mail.checkpoints = list
		}
		now.Set(st)
	})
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
						item{Icon: "history", Name: fixed(k.title()), First: ui.Untrack(list.Get)[0].N == k.N, Line: func() string {
							a.clock.Get()
							words := "Checkpoint " + itoa(k.N)
							if age := Age(a.now(), k.At, false); age != "" {
								words += ", " + age
							}
							return words
						}, Tap: func() {
							to := r
							to.Kind, to.N, to.Label, to.Title = routeCheckpoint, k.N, k.title(), a.nameAt(r)
							a.Open(to, false)
						}}.show()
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

// helperUpdate is a message between an agent and one that works for it.
type helperUpdate struct {
	pane, name, text string
	// sent is set for a message that the agent itself wrote.
	sent bool
	at   int64
}

type helperMail struct {
	startList startList

	// The last successful lists live as long as the conversation, even
	// when Back removes the page that read them.
	messages    []dc.Message
	checkpoints []checkpoint

	busy  bool
	round int
	// on is set while the conversation shows and its machine answers, and
	// again stops a read that waits after a failed one.
	on      bool
	again   func()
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
	stop := func() {
		t.mail.on = false
		if t.mail.again != nil {
			t.mail.again()
			t.mail.again = nil
		}
	}
	ui.OnCleanup(stop)
	ui.Watch(func() need {
		a.on()
		n := need{on: a.onTop(t.r) && !a.away.Get() && a.isUp(t.r.Machine) && t.why == nil && t.conv.Loaded() && len(a.helpers(t.r)) > 0, takes: t.takes}
		if m := a.machineOf(t.r.Machine); m != nil {
			n.mark = m.State.Mark(t.r.Window)
		}
		return n
	}, func(n, _ need) {
		stop()
		if t.mail.on = n.on; n.on {
			a.readHelpers(t)
		}
	})
}

func (a *App) readHelpers(t *talk) {
	if t.mail.busy {
		t.mail.round++
		return
	}
	t.mail.busy = true
	r, round := t.r, t.mail.round
	fetch(a, r.Machine, func() ([]dc.Message, error) { return a.B.Thread(r.Machine, r.Session) }, func(msgs []dc.Message, err error) {
		t.mail.busy = false
		switch {
		case !t.mail.on && (err != nil || round != t.mail.round):
		case err != nil:
			t.mail.again = a.after(talkRetry, func() { a.readHelpers(t) })
		case round != t.mail.round:
			a.readHelpers(t)
		default:
			t.mail.byReply = updatesByReply(r, a.helpers(r), msgs, t.conv.Blocks())
		}
	})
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
		at, peer, sent := m.SentAt, "", false
		switch {
		case m.From == r.Window && m.OriginPane == "":
			peer, sent = pane(r.Machine, m.To), true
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
		updates = append(updates, helperUpdate{peer, h.Name(), text, sent, time.Unix(0, at).UnixMilli()})
	}
	slices.SortStableFunc(updates, func(x, y helperUpdate) int { return cmp.Compare(x.at, y.at) })
	out := map[string][]helperUpdate{}
	var start int64
	for i := range blocks {
		b := &blocks[i]
		if b.Kind != appui.BlockPrompt && b.Kind != appui.BlockNote && b.Kind != appui.BlockProse {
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
