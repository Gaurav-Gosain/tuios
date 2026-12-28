package phone

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// Home has three views, and the person picks one. A view only arranges parts:
//
//	homePage      the head line with the search and the choice of the view, the
//	              machines that are away, a list, and a foot over the tabs
//	homeQuestions the questions with their answers (questions says which, and in
//	              what order, for every view)
//	homeAgents    a group of agents with its label
//	projectList   the projects with their agents, and the choice of a machine
//	newComposer   the text box for new work
//	homeNotices   what a machine says about itself
//
// A fix belongs in a part, so that every view has it.

// drawHome draws the view with the id.
func (a *App) drawHome(id string) {
	switch id {
	case viewAsk:
		a.homeAsk()
	case viewProjects:
		a.homeProjects()
	default:
		a.homeNeedsYou()
	}
}

// homeNow is the view that the person picked. In a view it follows the setting.
func (a *App) homeNow() string {
	a.on()
	id := a.Settings().HomeView
	for _, v := range homeViews {
		if v.id == id {
			return id
		}
	}
	return homeViews[0].id
}

// SetHome picks the view of Home with the id.
func (a *App) SetHome(id string) {
	a.setSettings(func(set *Settings) { set.HomeView, set.HomeAsked = id, true })
}

// homeList is Home with something to show. A view that the person saw stays, so
// that its place in the list, an open card and a text are there again.
func (a *App) homeList() {
	for _, v := range homeViews {
		away := func() bool { return a.homeNow() != v.id }
		seen := ui.NewSignal(!ui.Untrack(away))
		ui.Watch(away, func(is, _ bool) {
			if !is {
				seen.Set(true)
			}
		})
		column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Hidden(away).IgnoreInput(away).AccessHidden(away).Children(func() {
			ui.Show(seen, func() { a.drawHome(v.id) })
		})
	}
}

// homePage is the frame of every view: the head line, then the content, which
// scrolls. foot stays over the tabs, and nil is none.
func (a *App) homePage(title, sub func() string, foot, content func()) {
	if sub == nil {
		sub = fixed("")
	}
	lost := func() bool { return a.reach.Get() == reachLost }
	either := func(gone, here func() string) func() string {
		return func() string {
			if lost() {
				return gone()
			}
			return here()
		}
	}
	a.mainWith(mainHead{title: either(a.lostTitle, title), sub: either(a.lostLine, sub), refresh: true, foot: foot, buttons: func() {
		iconButton("layout-template", "Change the look of Home", func() { a.homeOpen.Set(true) })
	}}, func() {
		ui.Show(lost, func() {
			ui.Box().Style(s.Height(8), s.NoShrink(true))
			a.lostMachines()
		}, func() {
			a.homeOutbox()
			a.awayMachines()
		})
		a.notifyOffer()
		content()
	})
}

// homeSheet lets the person pick a view. Home changes behind it at once.
func (a *App) homeSheet() {
	a.sheet(a.homeOpen, "Home", 0.92, func() { homeViewChoice(a.homeNow, a.SetHome) })
}

// homeQuestions are the questions that wait, in the order of every view.
func (a *App) homeQuestions(label string) {
	card := func(r Row) bool { return !a.hasList() && waitsForAnswer(r.Item) }
	cards := ui.NewMemoFunc(func() []string {
		var out []string
		for _, r := range questions(a.inbox.Get()) {
			if card(r) {
				out = append(out, r.Key())
			}
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(cards.Get()) > 0 }, func() { a.askCards(cards) })
	a.homeGroup(label, 0, func(b Inbox) []Row { return slices.DeleteFunc(slices.Clone(questions(b)), card) })
	column(s.Gap(8), s.MarginTop(8)).Children(a.copyCard)
}

// homeShown is how many agents of a long group show before the person asks for
// all of them.
const homeShown = 5

// homeAgents is a group of agents with its label. A long one shows its first
// agents and how many more there are.
func (a *App) homeAgents(label string, pick func(Inbox) []Row) { a.homeGroup(label, homeShown, pick) }

// homeGroup is a group of agents with its label, or without one right under a
// title that says the same. It does not show while no agent is in it. The agents
// of a lead show under it, see foldTeams. With most above 0 the group shows no
// more agents than that until the person asks. Questions never hide.
func (a *App) homeGroup(label string, most int, pick func(Inbox) []Row) {
	open := ui.NewSignal(false)
	all := ui.NewMemoFunc(func() []entry { return a.entries(a.folds.Get().alone(pick(a.inbox.Get()))) }, equalEntries)
	hidden := func() int {
		if n := len(all.Get()) - most; most > 0 && n > 1 {
			return n
		}
		return 0
	}
	rows := ui.NewMemoFunc(func() []entry {
		if n := hidden(); n > 0 && !open.Get() {
			return all.Get()[:most]
		}
		return all.Get()
	}, equalEntries)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		column(flows()).Children(func() {
			if label != "" {
				section(label, "")
			} else {
				ui.Box().Style(s.Height(12), s.NoShrink(true))
			}
			column(s.Gap(2), s.MarginX(-12)).Children(func() {
				a.homeRows(rows, a.teamLine)
			})
			ui.Show(func() bool { return hidden() > 0 }, func() {
				row(s.PaddingTop(4), s.MarginLeft(homeTile+14-20)).Children(func() {
					button(func() string {
						if open.Get() {
							return "Show less"
						}
						return itoa(hidden()) + " more"
					}, lookQuiet, func() { open.Set(!open.Peek()) })
				})
			})
		})
	})
}

// homeNotices is what the machines say about themselves. No agent waits for an
// answer, so they are quiet and no title counts them.
func (a *App) homeNotices() {
	rows := ui.NewMemoFunc(func() []entry { return a.noticeEntries(a.inbox.Get().Notices) }, equalEntries)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		section("Notices", "")
		column(s.MarginX(-12)).Children(func() {
			ui.For(rows, func(e entry) string { return e.key }, func(e entry) {
				tap(e.name+", "+e.where+", "+e.words, func() { a.Open(e.to, a.isWide()) }).
					Style(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(12), s.Padding(11, 12), s.Radius(16)).Children(func() {
					Icon("circle-alert", 18, tone.Text3).Style(s.MarginTop(2), s.MarginX(5))
					txt(e.name+" on "+e.to.Machine+". "+e.words, font.Line, tone.Text2).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
				})
			})
		})
	})
}

func (a *App) noticeEntries(rows []Row) []entry {
	out := a.entries(rows)
	for i, r := range rows {
		if r.Item.Summary == appui.DraftHeld {
			out[i].words = "Your message waits, because the prompt box holds text."
		}
	}
	return out
}

// questionWords is how many agents wait, as the title of Home says it.
func (a *App) questionWords() string {
	switch n := len(questions(a.inbox.Get())); n {
	case 0:
		return "No questions"
	case 1:
		return "1 needs you"
	default:
		return strconv.Itoa(n) + " need you"
	}
}

// homeNeedsYou is the view with the questions first.
func (a *App) homeNeedsYou() {
	a.homePage(a.questionWords, func() string {
		b := a.inbox.Get()
		if a.scale() >= hugeText && len(questions(b)) > 0 {
			return ""
		}
		if a.scale() >= largeText {
			return strings.NewReplacer(", ", ", ", " ", "\u00a0").Replace(homeLine(b))
		}
		return homeLine(b)
	}, nil, func() {
		a.homeQuestions("")
		a.homeAgents("Stopped", func(b Inbox) []Row { return b.Failed })
		a.homeAgents("At work", func(b Inbox) []Row { return b.Working })
		a.homeAgents("Finished", func(b Inbox) []Row { return b.Done })
		a.homeAgents("Ready for work", func(b Inbox) []Row { return b.Ready })
		a.homeAgents("Snoozed", func(b Inbox) []Row { return b.Snoozed })
		a.homeNotices()
	})
}
