package phone

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func (a *App) homeOutbox() {
	n := ui.NewMemo(func() int { a.on(); return len(a.out.all()) })
	ui.Show(func() bool { return n.Get() > 0 }, func() {
		label := func() string { return "Outbox, " + plural(n.Get(), "message", "messages") }
		tap(label, func() { a.Open(Route{Kind: routeOutbox, Title: "Outbox"}, a.isWide()) }).
			Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Padding(12, 16), s.MarginBottom(12), s.Gap(12), s.Radius(controlRadius), s.Background(tone.Fill)).
			Children(func() {
				ui.Show(func() bool { return n.Get() < 100 || a.scale() < hugeText }, func() {
					Icon("message-square", 20, tone.Text2)
				})
				txt("Outbox", font.Name, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
				txt(func() string { return itoa(n.Get()) }, font.Line, tone.Text2)
				Icon("chevron-right", 18, tone.Text2)
			})
	})
}

// An outbox entry keeps only what the row shows. Pictures stay in the store.
type outboxEntry struct {
	id, title, where, text, state, files string
	pictures                             int
	going, reachable                     bool
	to                                   Route
	talk                                 string
}

func (a *App) outboxEntries() []outboxEntry {
	a.on()
	list := a.out.all()
	type destination struct{ machine, session, title string }
	panes := map[destination]string{}
	for _, u := range list {
		k := destination{u.Machine, u.Session, u.Title}
		if old, ok := panes[k]; ok && old != u.Window {
			panes[k] = ""
		} else {
			panes[k] = u.Window
		}
	}
	rows := make([]outboxEntry, 0, len(list))
	for _, u := range list {
		e := outboxEntry{id: u.ID, title: cmp.Or(u.Title, u.Window), where: meta(u.Session, u.Machine), text: u.message(), state: a.outboxState(u),
			pictures: len(u.Images), going: u.State == sendGoing, reachable: u.reachable(a.machineOf(u.Machine)), to: u.route(), talk: u.Talk}
		if panes[destination{u.Machine, u.Session, u.Title}] == "" {
			e.where = meta(e.where, u.Window)
		}
		if u.Mail {
			e.to.Kind = routeThread
		}
		var names []string
		for _, f := range u.Files {
			names = append(names, f.Name)
		}
		e.files = strings.Join(names, "\n")
		rows = append(rows, e)
	}
	return rows
}

func (a *App) outboxPage() {
	a.sub(fixed("Outbox"), func() {
		list := ui.NewMemoFunc(a.outboxEntries, slices.Equal)
		column(s.Width(s.Fill), s.MaxWidth(readWidth), s.AlignSelf(s.Center), s.Gap(16), s.PaddingTop(8)).Children(func() {
			ui.Show(func() bool { return len(list.Get()) == 0 }, func() { txt("The outbox is empty.", font.Body, tone.Text2) })
			ui.For(list, func(e outboxEntry) string { return e.id }, a.outboxRow)
		})
	})
}

func (a *App) outboxState(u Unsent) string {
	switch u.State {
	case sendUnsure, sendAsks:
		return "Delivery unconfirmed. Check before you send it again."
	case sendGoing, sendRefused:
		return strings.TrimSpace(a.unsentWhy(u, true))
	case sendOther:
		return "Not sent. " + agentGone(u.Title)
	}
	m := a.machineOf(u.Machine)
	if m == nil || !m.Up() || u.Why != "" {
		return "Not sent. " + a.unsentWhy(u, true)
	}
	return "Not sent yet."
}

// A name can belong to another pane. Require the saved destination and any
// conversation ID that the device knew when it saved the message.
func (u Unsent) reachable(m *Machine) bool {
	if m == nil || !m.Up() || !m.State.Fresh() || u.State == sendOther || u.Window == "" || u.Session == "" {
		return false
	}
	ag := agentIn(m.State, u.Session, u.Window)
	return ag != nil && ag.Harness == u.Harness && (u.Talk == "" || ag.AgentSessionID == u.Talk)
}

func (a *App) openWaiting(e outboxEntry) {
	m := a.B.Snapshot().machine(e.to.Machine)
	if !slices.ContainsFunc(a.out.all(), func(u Unsent) bool {
		return u.ID == e.id && u.key() == e.to.key() && u.Harness == e.to.Harness && u.Talk == e.talk && u.reachable(m)
	}) {
		a.redraw()
		return
	}
	a.talkOf(e.to).waits.Set(true)
	a.Open(e.to, false)
}

func (a *App) outboxRow(e outboxEntry) {
	text := e.text
	about := oneLine(cmp.Or(text, e.files, e.title), 80)
	card(func() {
		column(s.Padding(16), s.Gap(8)).Children(func() {
			column(s.Gap(2)).Children(func() {
				txt(e.title, font.Name, tone.Text)
				txt(e.where, font.Small, tone.Text2)
			})
			txt(e.state, font.Line, tone.Text2)
			if e.pictures > 0 {
				txt(plural(e.pictures, "picture", "pictures"), font.Small, tone.Text2)
			}
			if e.files != "" {
				txt(e.files, font.Small, tone.Text2)
			}
			preview := oneLine(text, 120)
			full := ui.NewSignal(false)
			if text != "" {
				ui.Show(func() bool { return !full.Get() }, func() { txt(preview, font.Body, tone.Text) })
			}
			row(s.Wrap(true), s.Justify(s.End), s.Gap(4)).Children(func() {
				if !e.going {
					button("Delete", lookQuiet, func() { a.dropUnsent(e.id) }).Label("Delete: " + about)
				}
				if text != "" {
					button("Copy", lookPlain, func() {
						if a.out.has(e.id) {
							a.copy(text)
						}
					}).Label("Copy: " + about)
				}
			})
			if e.reachable {
				button("Open conversation", lookPlain, func() { a.openWaiting(e) }).Label("Open conversation: " + about)
			}
			if text != preview {
				button(func() string {
					if full.Get() {
						return "Show less"
					}
					return "Read more"
				}, lookQuiet, func() { full.Set(!full.Peek()) })
				ui.Show(full, func() { txt(text, font.Body, tone.Text) })
			}
		})
	})
}
