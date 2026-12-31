package phone

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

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

func (a *App) homePage(title func() string, agents *ui.Signal[bool], foot, content func()) {
	lost := func() bool { return a.reach.Get() == reachLost }
	either := func(gone, here func() string) func() string {
		return func() string {
			if lost() {
				return gone()
			}
			return here()
		}
	}
	a.mainWith(mainHead{title: either(a.lostTitle, title), sub: either(a.lostLine, fixed("")), refresh: true, foot: foot, buttons: func() {
		if agents != nil {
			ui.Show(func() bool { return !lost() && a.compactAgents() }, func() {
				iconButton("users", "Show agents", func() { agents.Set(true) })
			})
		}
		iconButton("layout-template", "Change the look of Home", func() { a.homeOpen.Set(true) })
	}}, func() {
		ui.Show(lost, func() {
			ui.Box().Style(s.Height(8), s.NoShrink(true))
			a.lostMachines()
		}, func() {
			a.homeOutbox()
			a.awayMachines()
		})
		content()
		if agents == nil {
			a.notifyOffer()
		}
	})
}

func (a *App) homeSheet() {
	a.sheet(a.homeOpen, "Home", 0.92, func() { homeViewChoice(a.homeNow, a.SetHome) })
}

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

const homeShown = 5

func (a *App) homeAgents(label string, pick func(Inbox) []Row) { a.homeGroup(label, homeShown, pick) }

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
				section(label, "").Style(s.Dynamic(func() s.Attr {
					if a.hasList() {
						return s.Padding(24, 0, 8, 0)
					}
					return s.Padding(16, 0, 0, 0)
				}))
			} else {
				ui.Box().Style(s.Height(12), s.NoShrink(true))
			}
			column(s.MarginX(-12)).Children(func() {
				a.homeRows(rows, a.teamLine)
			})
			ui.Show(func() bool { return hidden() > 0 }, func() {
				row(s.PaddingTop(4), s.MarginLeft(homeTile+12-20)).Children(func() {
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

func (a *App) homeNotices() {
	rows := ui.NewMemoFunc(func() []entry { return a.noticeEntries(a.inbox.Get().Notices) }, equalEntries)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		section("Notices", "")
		column(s.MarginX(-12)).Children(func() {
			ui.For(rows, func(e entry) string { return e.key }, func(e entry) {
				tap(e.name+", "+e.where+", "+e.words, func() { a.Open(e.to, a.isWide()) }).
					Style(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(12), s.Padding(12), s.MinHeight(52), s.Radius(12)).Children(func() {
					Icon("circle-alert", 20, tone.Need).Style(s.MarginTop(1))
					txt(e.name+" on "+e.to.Machine+". "+e.words, font.Line, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
					Icon("chevron-right", 16, tone.Text3).Style(s.MarginTop(2))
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

func (a *App) compactAgents() bool {
	n := len(questions(a.inbox.Get()))
	return !a.hasList() && n > 0 && (a.scale() >= hugeText || n > 2)
}

func (a *App) questionWords() string {
	n := len(questions(a.inbox.Get()))
	if a.scale() >= hugeText && a.compactAgents() && a.width() < 420 {
		return plural(n, "asks", "ask")
	}
	if n == 0 {
		if a.reach.Get() == reachWaits {
			return "Checking for questions"
		}
		return "No questions"
	}
	return questionCount(n)
}

func questionCount(n int) string {
	if n == 1 {
		return "1 needs you"
	}
	return strconv.Itoa(n) + " need you"
}

func (a *App) homeNeedsYou() {
	open := ui.NewSignal(false)
	a.homePage(a.questionWords, open, nil, func() {
		a.homeQuestions("")
		ui.Show(func() bool { return a.reach.Get() != reachLost && !a.compactAgents() }, func() {
			a.agentSummary(open)
		})
		a.notifyOffer()
		a.homeAgents("Stopped", func(b Inbox) []Row { return b.Failed })
		a.homeAgents("At work", func(b Inbox) []Row { return b.Working })
		a.homeAgents("Finished", func(b Inbox) []Row { return b.Done })
		a.homeAgents("Ready for work", func(b Inbox) []Row { return b.Ready })
		a.homeAgents("Snoozed", func(b Inbox) []Row { return b.Snoozed })
		a.homeNotices()
	})
	a.agentSheet(open)
}

func (a *App) agentSummary(open *ui.Signal[bool]) {
	words := ui.NewMemo(func() string {
		if a.reach.Get() == reachWaits {
			return "Show agents"
		}
		b := a.inbox.Get()
		width := a.width()
		if a.hasList() {
			width = a.listWidth()
		}
		if width < 380*a.scale() {
			return strings.NewReplacer(", ", ", ", " ", "\u00a0").Replace(homeLine(b))
		}
		return homeLine(b)
	})
	tap("Show agents", func() { open.Set(true) }).Expanded(open.Get).Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Radius(12),
		s.Background(tone.Fill), s.Padding(4, 12), s.MarginTop(func() float32 {
			if len(questions(a.inbox.Get())) == 0 {
				return 0
			}
			return 8
		}),
	).Children(func() {
		Icon("users", 20, tone.Text2)
		txt(words.Get, font.Line, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), tabular)
		Icon("chevron-right", 16, tone.Text2)
	})
}

func (a *App) agentSheet(open *ui.Signal[bool]) {
	a.sheet(open, "Agents", 0.92, func() {
		show := func(e entry) {
			tap(e.name+", "+e.where, func() {
				open.Set(false)
				a.Open(e.to, a.isWide())
			}).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.MinHeight(64), s.PaddingY(8)).Children(func() {
				tile(e.harness, 32, e.lamp, tone.Sheet)
				column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
					line(e.name, font.Name, tone.Text).TruncateMiddle()
					line(e.where, font.Line, tone.Text2)
				})
				txt(func() string {
					a.clock.Get()
					return Age(a.now(), e.since, e.timer)
				}, font.Small, tone.Text3).Style(tabular, s.NoWrap(true))
			})
		}
		group := func(label string, pick func(Inbox) []Row) {
			rows := ui.NewMemoFunc(func() []entry {
				list := pick(a.inbox.Get())
				out := make([]entry, len(list))
				for i, r := range list {
					out[i] = entryOf(r)
				}
				return out
			}, equalEntries)
			ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
				column().Children(func() {
					section(label, func() string { return itoa(len(rows.Get())) }).Style(s.Padding(0))
					ui.For(rows, func(e entry) string { return e.key }, show)
				})
			})
		}
		group("Needs you", questions)
		group("Stopped", func(b Inbox) []Row { return b.Failed })
		group("At work", func(b Inbox) []Row { return b.Working })
		group("Finished", func(b Inbox) []Row { return b.Done })
		group("Ready for work", func(b Inbox) []Row { return b.Ready })
		group("Snoozed", func(b Inbox) []Row { return b.Snoozed })
	})
}
