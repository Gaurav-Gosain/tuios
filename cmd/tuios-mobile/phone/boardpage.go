package phone

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/transfer"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/mobile"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type cardKey string

const (
	finishedShown = 8
	taskInset     = 16
	columnSide    = 8
)

type boardPlaces [appui.Columns]*ui.ScrollState

func (a *App) boardPage() {
	var places boardPlaces
	for i := range places {
		places[i] = ui.NewScrollState()
	}
	t := &a.tasks
	safe := ui.Current().SafeArea()
	wide := func() bool {
		in := safe.Get()
		room := a.width() - in.Left - in.Right - railWidth - 2*margin
		return a.wide() && !a.lay.Get().Short && room >= 3*columnMin*max(1, a.scale())+2*columnGap
	}
	tab := a.tab.Peek()
	ui.Show(func() bool {
		r, ok := a.top()
		return a.tab.Get() == tab && ok && r.Kind == routeBoard
	}, func() {
		t.shown++
		ui.OnCleanup(func() { t.shown-- })
		ui.Current().Post(func() { a.change(func() { a.freshTasks(); a.readTasks() }) })
	})
	view := ui.NewMemoFunc(a.boardNow, func(x, y boardView) bool { return reflect.DeepEqual(x, y) })
	row(s.Gap(4), s.MinHeight(56), s.NoShrink(true), s.Padding(4, margin, 4, 8)).Children(func() {
		tap("Back", func() { a.back() }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("chevron-left", 22, tone.Text)
		})
		scale, size, small, win := textScale(), textSize(font.Title), textSize(font.Sheet), ui.Current().Size()
		txt("Board", font.Title, tone.Text).Role(ui.RoleHeading).Style(s.LetterSpacing(-0.6), s.Grow(1), s.NoShrink(wide), s.MinWidth(0), s.Basis(func() s.Length {
			if wide() {
				return s.Auto
			}
			return s.Px(0)
		}), s.FontSize(func() float32 {
			if !wide() && (scale() >= hugeText || win.Get().Width < 350*scale()) {
				return min(small(), size())
			}
			return size()
		}))
		ui.Show(func() bool { a.on(); return slices.ContainsFunc(a.taskCards(), a.olderCard) }, func() {
			ui.Show(wide, func() { boardChip("Older cards", "", t.older.Get, func() { t.older.Set(!t.older.Peek()) }) }, func() {
				iconButton("history", "Older cards", func() { t.older.Set(!t.older.Peek()) }).AccessSelected(t.older.Get)
			})
		})
		ui.Show(wide, a.boardFilters, a.boardFilterButton)
		iconButton("search", "Search", func() { a.Open(Route{Kind: routeActions, Title: "All actions"}, false) })
	})
	a.boardNotes()
	ui.Watch(func() bool {
		a.on()
		f := t.filter.Get()
		return f != (taskFilter{}) && a.tasksRead() && !slices.ContainsFunc(a.filterChoices(), func(c filterChoice) bool { return c.taskFilter == f })
	}, func(gone, _ bool) {
		if gone {
			t.filter.Set(taskFilter{})
		}
	})
	ui.Watch(func() bool {
		a.on()
		_, ok := a.cardOf(t.card.Get())
		return t.sheet.Get() && !ok
	}, func(gone, _ bool) {
		if !gone {
			return
		}
		if t.sheet.Set(false); !strings.HasPrefix(ui.Untrack(t.card.Get), savingID) {
			a.say("Another device deleted this card.", nil)
		}
	})
	ui.Show(func() bool {
		a.on()
		return t.filter.Get() == (taskFilter{}) && view.Get().empty() && len(a.taskCards()) == 0 && (a.boardComplete() || len(a.upMachines("")) == 0)
	}, a.noTasks, func() {
		ui.Show(func() bool {
			a.on()
			if !view.Get().empty() {
				return false
			}
			for _, m := range a.eligible {
				t := a.tasks.by[m.Name]
				if m.Up() && (t == nil || !t.got && t.loading) {
					return true
				}
			}
			return false
		}, func() {
			column(s.Padding(12, margin), s.Grow(1)).Children(func() { waits("Loading cards", false) })
		}, func() {
			ui.Show(wide, func() { a.wideBoard(view, places) }, func() { a.narrowBoard(view, places) })
		})
	})
	a.sheetAs(t.sheet, "Card", func() string {
		a.on()
		if c, ok := a.cardOf(t.card.Get()); ok {
			return c.Title
		}
		return "Card"
	}, 0.78, a.cardSheet)
	a.sheetOver(t.adding, "Add a card", fixed("Add a card"), 0.78, a.addParts)
}

func (a *App) tasksRead() bool {
	for _, m := range a.eligible {
		if t := a.tasks.by[m.Name]; m.Up() && (t == nil || !t.got) {
			return false
		}
	}
	return true
}

func (a *App) boardComplete() bool {
	a.on()
	for _, m := range a.eligible {
		t := a.tasks.by[m.Name]
		if !m.Up() || t == nil || !t.got || t.why != "" {
			return false
		}
	}
	return true
}

func (a *App) columnCount(view *ui.Memo[boardView], col appui.Column) func() string {
	return func() string {
		n := len(view.Get()[col])
		if n == 0 && !a.boardComplete() {
			return "?"
		}
		return strconv.Itoa(n)
	}
}

func (b boardView) empty() bool {
	return !slices.ContainsFunc(b[:], func(l []cardView) bool { return len(l) > 0 })
}

func (b boardView) first() appui.Column {
	var full appui.Board
	for col, l := range b {
		full[col] = make([]appui.Card, len(l))
	}
	return full.First()
}

func (a *App) boardNotes() {
	notes := ui.NewMemoFunc(func() []string {
		a.on()
		var out []string
		for _, m := range a.eligible {
			t := a.tasks.by[m.Name]
			switch {
			case t != nil && t.why != "":
				why := t.why
				if !strings.Contains(why, m.Name) {
					why = m.Name + " · " + why
				}
				out = append(out, why)
			case !m.Up() && t != nil && len(t.cards) > 0:
				out = append(out, m.Name+" does not answer. Its cards show as they were.")
			case !m.Up():
				out = append(out, m.Name+" does not answer.")
			}
		}
		return out
	}, slices.Equal)
	locked := ui.NewMemoFunc(func() []string {
		a.on()
		var out []string
		for _, m := range a.eligible {
			if m.Up() && a.cardsLocked(m.Name) {
				out = append(out, m.Name)
			}
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(locked.Get()) > 0 }, func() {
		column(s.Gap(8), s.NoShrink(true), s.Padding(0, margin, 12, margin)).Children(func() {
			ui.Show(func() bool { return !a.wide() && a.scale() >= largeText && len(locked.Get()) == 1 }, func() {
				open := ui.NewSignal(false)
				opensLine(fixed("Read-only cards"), open, func() { line("Read-only cards", font.Line, tone.Text2) })
				a.sheet(open, "Read-only cards", 0.86, func() { ui.For(locked, func(m string) string { return m }, a.cardsLookOnly) })
			}, func() {
				a.manyInSheet(locked, "Cards that you cannot change", func(n int) string { return itoa(n) + " machines do not let this device change cards" }, a.cardsLookOnly)
			})
		})
	})
	ui.Show(func() bool { return len(notes.Get()) > 0 }, func() {
		column(s.Gap(4), s.NoShrink(true), s.Padding(0, margin, 8, margin)).Children(func() {
			failed := func() bool {
				a.on()
				for _, m := range a.eligible {
					if t := a.tasks.by[m.Name]; m.Up() && t != nil && t.why != "" {
						return true
					}
				}
				return false
			}
			a.manyInSheet(notes, "Cards that are missing or old", func(n int) string { return "Cards of " + itoa(n) + " machines are missing or old" }, func(n string) { txt(n, font.Line, tone.Text2) })
			ui.Show(failed, func() {
				button("Try again", lookPlain, func() {
					a.change(func() { a.freshTasks(); a.readTasks() })
				})
			})
		})
	})
}

func (a *App) manyInSheet(items *ui.Memo[[]string], title string, words func(n int) string, show func(string)) {
	each := func() { ui.For(items, func(x string) string { return x }, show) }
	ui.Show(func() bool { return len(items.Get()) > 1 }, func() {
		open := ui.NewSignal(false)
		a.sheet(open, title, 0.86, each)
		now := func() string { return words(len(items.Get())) }
		opensLine(now, open, func() { line(now, font.Line, tone.Text2).Style(tabular) })
	}, each)
}

func (a *App) cardsLookOnly(machine string) {
	a.lookOnly(machine, func() string {
		a.on()
		if !a.cardsLocked(machine) {
			return ""
		}
		return machine + " does not let this device change its cards."
	}, func() appui.Grant { a.on(); return a.grantOf(machine, "write") })
}

func (a *App) noTasks() {
	part := func(title, words string, do func()) func() {
		return func() {
			column(s.PaddingX(margin)).Children(func() { a.emptyPage(title, words, do) })
		}
	}
	ui.Show(func() bool { a.on(); return len(a.eligible) == 0 },
		part("No machine yet", "The board shows the cards of your machines. Add a machine first.", func() {
			button("Add a machine", lookMain, a.goTo(routePair, "Add a machine"))
		}), func() {
			ui.Show(func() bool { a.on(); return len(a.upMachines("")) == 0 },
				part("No machine answers now", "The board shows the cards when a machine answers.", func() { a.tryAgain(lookMain) }),
				part("No cards yet", "Add a task. You can start an agent now or later.", func() { button("Add a card", lookMain, a.writeCard) }))
		})
}

func boardChip(label, harness string, on func() bool, fn func()) ui.Element {
	fg := func() s.Color {
		if on() {
			return tone.Text
		}
		return tone.Text2
	}
	if harness != "" {
		label += " and its agents"
	}
	return tap(label, fn).AccessSelected(on).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MinHeight(touch), s.PaddingX(12), s.Radius(12), s.BorderWidth(1.5), s.BorderColor(func() s.Color {
		if on() {
			return tone.Accent
		}
		return s.Transparent
	}), s.Background(func() s.Color {
		if on() {
			return tone.Fill2
		}
		return tone.Fill
	})).Children(func() {
		if harness != "" {
			ui.Box().Style(s.MarginLeft(-6)).Children(func() { tile(harness, 24, lampOff, tone.Fill) })
		}
		txt(label, font.Line, tone.Text2).Style(s.FontWeight(500), s.TextColor(fg), s.NoWrap(true))
	})
}

type filterChoice struct {
	taskFilter
	name, harness string
}

func (a *App) filterChoices() []filterChoice {
	a.on()
	var out []filterChoice
	seen := map[string]bool{}
	cards, held := a.taskCards(), map[string]bool{}
	older := a.tasks.older.Get()
	for _, c := range cards {
		if c.Host != "" || !older && a.olderCard(c) {
			continue
		}
		if session, window, ok := c.Pane(); ok {
			held[paneKey(c.Machine, session, window)] = true
		}
		if p := projectOf(c); !seen[p] {
			seen[p] = true
			out = append(out, filterChoice{taskFilter{Project: p}, p, ""})
		}
	}
	slices.SortFunc(out, func(x, y filterChoice) int {
		if x.name < y.name {
			return -1
		}
		return 1
	})
	if len(out) < 2 && a.tasks.filter.Get().Project == "" {
		out = nil
	}
	for _, t := range a.teams() {
		if !slices.ContainsFunc(append(t.Members, t.Lead), func(m appui.TeamMember) bool { return held[paneKey(m.Machine, m.Agent.Session, m.Agent.Window)] }) {
			continue
		}
		r := Row{Machine: t.Lead.Machine, Agent: &t.Lead.Agent}
		out = append(out, filterChoice{taskFilter{Lead: paneKey(t.Lead.Machine, t.Lead.Agent.Session, t.Lead.Agent.Window)}, r.Name(), r.Harness()})
	}
	return out
}

func (a *App) boardFilters() {
	f := a.tasks.filter
	choices := ui.NewMemoFunc(a.filterChoices, slices.Equal)
	ui.Show(func() bool { return len(choices.Get()) > 0 }, func() {
		withMark(ui.Row().Style(s.Overflow(s.ScrollX), s.Shrink(1), s.MinWidth(0), s.Gap(8), s.PaddingX(8), s.Align(s.Center)), MarkWide).Children(func() {
			boardChip("All", "", func() bool { return f.Get() == (taskFilter{}) }, func() { f.Set(taskFilter{}) })
			ui.For(choices, func(c filterChoice) taskFilter { return c.taskFilter }, func(c filterChoice) {
				boardChip(c.name, c.harness, func() bool { return f.Get() == c.taskFilter }, func() { f.Set(c.taskFilter) })
			})
		})
	})
}

func (a *App) boardFilterButton() {
	size := ui.Current().Size()
	f := a.tasks.filter
	choices := ui.NewMemoFunc(a.filterChoices, slices.Equal)
	open := ui.NewSignal(false)
	name := func() string {
		for _, c := range choices.Get() {
			if c.taskFilter == f.Get() {
				return c.name
			}
		}
		return "All"
	}
	ui.Show(func() bool { return len(choices.Get()) > 0 }, func() {
		tap(func() string { return "Show: " + name() }, func() { open.Set(true) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.MinHeight(48), s.PaddingX(12), s.MarginRight(4), s.Radius(12), s.Background(tone.Fill), s.MaxWidth(150)).Children(func() {
			ui.Show(func() bool { return size.Get().Width < 300*a.scale() }, func() {
				ui.Show(func() bool { return f.Get() != (taskFilter{}) }, func() {
					Icon("layers", 20, tone.Accent)
				}, func() { Icon("layers", 20, tone.Text2) })
			}, func() {
				line(name, font.Line, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
				Icon("chevron-down", 16, tone.Text2)
			})
		})
	})
	a.sheet(open, "Show", 0.78, func() {
		column().Children(func() {
			set := func(v taskFilter) func() { return func() { f.Set(v); open.Set(false) } }
			choiceRow("layers", fixed("All cards"), fixed(""), func() bool { return f.Get() == (taskFilter{}) }, set(taskFilter{}))
			ui.For(choices, func(c filterChoice) taskFilter { return c.taskFilter }, func(c filterChoice) {
				icon, words := "folder", ""
				if c.Lead != "" {
					icon, words = "bot", "and its agents"
				}
				choiceRow(icon, fixed(c.name), fixed(words), func() bool { return f.Get() == c.taskFilter }, set(c.taskFilter))
			})
		})
	})
}

func (a *App) writeCard() {
	t := &a.tasks
	a.change(func() {
		if t.addTo != (Target{}) && strings.TrimSpace(t.text.Peek()) != "" {
			return
		}
		t.addTo = Target{}
		if list := a.sessionPlaces(); len(list) > 0 {
			t.addTo = list[0]
		}
	})
	t.adding.Set(true)
}

func (a *App) takesCards(el ui.Element, col appui.Column) ui.Element {
	can := func(k cardKey) bool {
		c, ok := a.cardOf(string(k))
		return ok && c.Column() != col && c.MoveTo(col).Why == ""
	}
	el.OnDropOperation(func(k cardKey, _ transfer.Offer) transfer.Operation {
		if can(k) {
			return transfer.Move
		}
		return transfer.None
	})
	el.OnDragOver(func(k cardKey, over bool) {
		if over && can(k) {
			a.tasks.over.Set(int(col))
		} else if a.tasks.over.Peek() == int(col) {
			a.tasks.over.Set(-1)
		}
	})
	return el.OnDrop(func(k cardKey, _ ui.Point) {
		a.tasks.over.Set(-1)
		a.moveCard(string(k), col)
	})
}

func (a *App) dropsHere(col appui.Column) bool {
	return a.tasks.held.Get() != "" && a.tasks.over.Get() == int(col)
}

const (
	columnMin = 226
	columnGap = 12
)

func (a *App) wideBoard(view *ui.Memo[boardView], places boardPlaces) {
	size, safe, scale := ui.Current().Size(), ui.Current().SafeArea(), textScale()
	const tightGap = 6
	room := func() float32 {
		in := safe.Get()
		return size.Get().Width - in.Left - in.Right - railWidth
	}
	tight := func() bool {
		cards := 4 * columnMin * max(1, scale())
		return room() >= cards+5*tightGap && room() < cards+2*margin+3*columnGap
	}
	width := func() s.Length {
		available := room() - 2*margin - columnGap*float32(appui.Columns-1)
		return s.Px(max(columnMin*max(1, scale()), float32(int(available/float32(appui.Columns)))))
	}
	needs := func() bool { a.on(); return len(view.Get()[appui.ColNeedsYou]) > 0 }
	columns := func() {
		for col := range appui.Columns {
			el := column(s.Width(width), s.NoShrink(true), s.Radius(20), s.BorderWidth(1), s.BorderColor(func() s.Color {
				if a.dropsHere(col) {
					return tone.Accent
				}
				return s.Transparent
			}), s.Background(func() s.Color {
				if a.dropsHere(col) {
					return tone.Accent.Alpha(0.16)
				}
				return tone.Fill.Alpha(0.6)
			})).Label(col.String()).Role(ui.RoleGroup)
			a.takesCards(el, col).Children(func() {
				row(s.Gap(8), s.Padding(16, 12, 12, 12), s.NoShrink(true)).Role(ui.RoleHeading).Children(func() {
					if col == appui.ColNeedsYou {
						ui.Show(needs, waitDot)
					}
					txt(col.String(), font.Header, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
					txt(a.columnCount(view, col), font.Line, tone.Text2).Style(tabular)
				})
				a.columnCards(view, col, columnSide, 16, places[col])
				ui.Watch(places[col].Y, func(now, was float32) {
					if now != was {
						a.tasks.col.Set(int(col))
					}
				})
			})
			if col == appui.ColNeedsYou {
				reveal := func() { el.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true}) }
				came := ui.Untrack(needs)
				if came {
					reveal()
				}
				ui.Watch(needs, func(on, _ bool) {
					if on && !came {
						came = true
						reveal()
					}
				})
			}
		}
	}
	deck := withMark(ui.Row().Style(s.Overflow(s.ScrollX), s.Grow(1), s.Basis(0), s.Align(s.Stretch), s.Gap(columnGap), s.Padding(8, margin, 16, margin),
		s.When(tight, s.Gap(tightGap), s.PaddingX(tightGap))), MarkWide)
	transientScroll(deck, true)
	ui.Watch(tight, func(small, _ bool) {
		side := float32(margin)
		if small {
			side = tightGap
		}
		deck.ScrollbarInsets(s.Edges{Left: side, Right: side, Bottom: 5})
	})
	deck.Children(columns)
}

func waitDot() {
	ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
}

func (a *App) narrowBoard(view *ui.Memo[boardView], places boardPlaces) {
	t := &a.tasks
	large := func() bool { return a.scale() >= hugeText }
	tabs := func() {
		wide := ui.Untrack(large)
		for col := range appui.Columns {
			el := a.columnTab(view, col, wide)
			if !wide {
				continue
			}
			on := func() bool { return t.col.Get() == int(col) }
			reveal := func() { el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center, NearestContainer: true}) }
			if ui.Untrack(on) {
				reveal()
			}
			ui.Watch(on, func(is, _ bool) {
				if is {
					reveal()
				}
			})
		}
	}
	bar := s.Of(s.NoShrink(true), s.Align(s.Stretch), s.Gap(4), s.Padding(4, 12, 12, 12))
	ui.Show(large, func() {
		withMark(ui.Row().Style(bar, s.Overflow(s.ScrollX)).Scrollbars(false).Role(ui.RoleTabList), MarkWide).Children(tabs)
	}, func() { row(bar).Role(ui.RoleTabList).Children(tabs) })
	ui.Watch(t.col.Get, func(v, _ int) { t.picked = t.picked || v != t.auto })
	ui.Watch(t.filter.Get, func(_, _ taskFilter) {
		b := view.Peek()
		if len(b[t.col.Peek()]) == 0 {
			t.col.Set(int(b.first()))
		}
	})
	withMark(mobile.PageView(t.col, int(appui.Columns), func(i int) {
		column(s.Height(s.Fill)).Children(func() { a.columnCards(view, appui.Column(i), margin, barRoom+8, places[i]) })
	}), MarkPages)
	ui.Show(func() bool { return t.held.Get() != "" }, func() {
		safe := ui.Current().SafeArea()
		ui.Overlay(func() {
			row(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Justify(s.Center), s.Bottom(func() s.Length { return s.Px(safe.Get().Bottom + barRoom) })).Children(func() {
				row(noticeStyle, s.Padding(4, 20)).Role(ui.RoleStatus).Children(func() { txt(a.dropWords, font.Line, tone.Ground) })
			})
		})
	})
}

func (a *App) dropWords() string {
	c, ok := a.cardOf(a.tasks.held.Get())
	over := a.tasks.over.Get()
	switch {
	case !ok || over < 0:
		return "Take it to the name of a column"
	case c.MoveTo(appui.Column(over)).Start:
		return "Let go to start an agent"
	case c.MoveTo(appui.Column(over)).Do == nil:
		return "Let go to leave it here"
	}
	return "Let go to move it to " + appui.Column(over).String()
}

func (a *App) columnTab(view *ui.Memo[boardView], col appui.Column, large bool) ui.Element {
	t := &a.tasks
	on := func() bool { return t.col.Get() == int(col) }
	count := a.columnCount(view, col)
	fg := func(plain, chosen s.Color) func() s.Color {
		return func() s.Color {
			switch {
			case a.dropsHere(col):
				return tone.PrimFg
			case on():
				return chosen
			}
			return plain
		}
	}
	share := float32(1)
	if col == appui.ColNeedsYou {
		share = 1.25
	}
	waits := func() bool { return col == appui.ColNeedsYou && len(view.Get()[col]) > 0 }
	label := func() string {
		if count() == "?" {
			return col.String() + ", count unavailable"
		}
		return col.String() + ", " + count()
	}
	el := tap(label, func() { t.col.Set(int(col)) }).Role(ui.RoleTab).AccessSelected(on).
		Style(columnStyle, s.Align(s.Center), s.Justify(s.Center), s.Gap(2), s.Grow(share), s.Basis(0), s.MinWidth(0), s.Shrink(1), s.MinHeight(56), s.PaddingY(8), s.Radius(12), s.Background(func() s.Color {
			switch {
			case a.dropsHere(col):
				return tone.PrimBg
			case on():
				return tone.Raised
			}
			return s.Transparent
		}))
	name := font.Tab
	if large {
		name = font.Line
		el.Style(s.Grow(0), s.Basis(s.Auto), s.NoShrink(true), s.PaddingX(16))
	}
	return a.takesCards(el, col).Children(func() {
		row(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Justify(s.Center)).IgnoreInput(true).Children(func() {
			ui.Box().Style(s.Width(24), s.Height(3), s.Radius(2), s.Background(func() s.Color {
				if on() && !a.dropsHere(col) {
					return tone.Accent
				}
				return s.Transparent
			}))
		})
		row(s.Gap(4)).Children(func() {
			ui.Show(waits, waitDot)
			txt(count, font.Name, tone.Text2).Style(s.FontWeight(600), s.TextColor(fg(tone.Text2, tone.Text)), s.FontFeatures("cv11, ss01, tnum"))
		})
		txt(col.String(), name, tone.Text2).Style(s.TextAlign(s.Center), s.FontWeight(500), s.TextColor(fg(tone.Text2, tone.Text)))
	})
}

func (a *App) columnCards(view *ui.Memo[boardView], col appui.Column, side, end float32, sc *ui.ScrollState) {
	rows := ui.NewMemoFunc(func() []cardView {
		cards := view.Get()[col]
		if col == appui.ColDone && !a.tasks.all.Get() && len(cards) > finishedShown {
			return append(cards[:finishedShown:finishedShown], cardView{})
		}
		if col == appui.ColToDo || len(cards) == 0 {
			return append(cards[:len(cards):len(cards)], cardView{})
		}
		return cards
	}, slices.Equal)
	column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
		list := ui.List(rows, func(v cardView) string { return v.key }, func(v cardView, _ ui.ListRow) {
			if v.key != "" {
				a.taskCard(v)
				return
			}
			if col == appui.ColToDo {
				tap("Add a card", a.writeCard).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.MinHeight(48), s.Radius(controlRadius), s.Background(tone.Fill)).Children(func() {
					Icon("plus", 18, tone.Text2)
					txt("Add a card", font.Button, tone.Text2)
				})
				return
			}
			ui.Show(func() bool { return len(view.Get()[col]) > 0 }, func() {
				button(func() string { return "Show " + strconv.Itoa(len(view.Get()[col])-finishedShown) + " more" }, lookQuiet, func() { a.tasks.all.Set(true) })
			}, func() {
				ui.Show(func() bool { a.on(); return a.boardComplete() }, func() {
					txt(map[appui.Column]string{
						appui.ColWorking:  "No agent is at work on a card.",
						appui.ColNeedsYou: "Nothing needs you.",
						appui.ColReview:   "No cards need review.",
						appui.ColDone:     "Nothing is finished yet.",
					}[col], font.Line, tone.Text3).Style(s.Padding(8, 4))
				})
			})
		}).EstimatedRowHeight(180)
		list.Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(2, side, end, side), s.Gap(12)).ScrollbarInsets(s.Edges{Right: 1, Bottom: 12, Top: 2})
		trackTransient(list.Element, sc, false)
		if side != columnSide {
			a.pageEdges(list.Element, sc)
		} else {
			ui.Show(func() bool { return sc.MaxY()-sc.Y() > 1 }, func() {
				ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Bottom(0), s.Left(side), s.Right(side), s.Height(20)).Draw(func(p *ui.Painter, box ui.Rect) {
					theme := p.Theme()
					ground := theme.Resolve(tone.Fill).Alpha(0.6).Over(theme.Resolve(tone.Ground))
					p.FillGradient(box, ui.LinearGradient{From: ground.Alpha(0), To: ground, Angle: 180}, 0)
				})
			})
		}
	})
}

func (a *App) taskCard(v cardView) {
	t := &a.tasks
	open := func() {
		if v.saving {
			return
		}
		if v.to != (Route{}) {
			a.Open(v.to, false)
			return
		}
		a.openCard(v.key)
	}
	held := func() bool { return t.held.Get() == v.key }
	box := column(cardStyle, s.NoShrink(true))
	if !v.moving && !v.locked {
		box.Drag(cardKey(v.key)).DragStartDistance(8).
			DragLook(a.carried()...).
			OnDragging(func(on bool) {
				if on {
					t.held.Set(v.key)
					return
				}
				t.held.Set("")
				t.over.Set(-1)
			})
	}
	a.onHold(box, v.title, func() { a.taskFace(v) }, func() []act { return a.cardActs(v.key) })
	box.Style(s.Opacity(func() float32 {
		switch {
		case a.isRaised(box):
			return 0
		case held():
			return 0.3
		case v.moving:
			return 0.45
		}
		return 1
	}))
	box.Children(func() {
		name := v.title + ", " + v.where
		if v.agent != "" {
			name += ", " + v.agent
		}
		if v.words != "" {
			name += ", " + v.words
		}
		tap(name, open).Style(columnStyle).Children(func() { a.taskFace(v) })
		if !v.saving {
			tap("More for "+v.title, func() { a.openCard(v.key) }).Style(s.Position(s.Absolute), s.Top(2), s.Right(4), s.Size(s.Px(touch)), s.Radius(22), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				Icon("ellipsis", 20, tone.Text2)
			})
		}
		short := func() bool { return v.col == appui.ColReview && !a.wide() && a.scale() >= hugeText }
		if v.col == appui.ColReview && !v.locked && !v.moving && !v.saving {
			ui.Show(func() bool { return !a.wide() }, func() {
				column(s.Padding(0, taskInset, 12, taskInset)).Children(func() {
					button("Finish", lookPlain, func() { a.moveCard(v.key, appui.ColDone) }).Label("Finish: " + v.title).Style(s.When(short, s.PaddingY(4)))
				})
			})
		}
		if v.work != workNone {
			column(s.Padding(0, taskInset, taskInset, taskInset)).Children(func() {
				look := lookPlain
				if v.work == workAnswer {
					look = lookMain
				}
				button(v.work.String(), look, func() { a.cardWork(v) }).Label(v.work.String()+": "+v.title).Style(s.PaddingX(4), s.When(short, s.PaddingY(4)))
			})
		}
	})
}

func (a *App) taskFace(v cardView) {
	compact := func() bool { return !a.wide() && a.scale() >= hugeText && (v.locked || v.col == appui.ColReview) }
	column(s.Padding(taskInset), s.Gap(4), s.When(compact, s.Padding(8, 12))).Children(func() {
		column(s.PaddingRight(32), s.Gap(4)).Children(func() {
			txt(v.title, font.Name, tone.Text).Style(s.MaxLines(4), s.When(compact, s.MaxLines(2)))
			line(v.where, font.Small, tone.Text3)
		})
		if v.agent != "" {
			row(s.Gap(12), s.PaddingTop(8)).Children(func() {
				if v.to == (Route{}) {
					tile(v.harness, 32, v.lamp, tone.Raised)
				} else {
					a.tileOf(v.to, v.harness, 32, v.lamp, tone.Raised)
				}
				line(v.agent, font.Line, tone.Text).Style(s.FontWeight(500), s.Grow(1), s.Basis(0))
				if v.since > 0 {
					txt(func() string {
						a.clock.Get()
						return Age(a.now(), v.since, v.timer)
					}, font.Small, tone.Text3).Style(s.FontFeatures("cv11, ss01, tnum"), s.NoWrap(true))
				}
			})
		}
		if v.words != "" {
			lines := 3
			if v.work == workAnswer {
				lines = 6
			}
			ui.Show(func() bool { return !compact() || v.work != workAnswer && v.col != appui.ColReview }, func() {
				txt(v.words, font.Line, tone.Text2).Style(s.MaxLines(lines), s.PaddingTop(4), s.When(compact, s.MaxLines(1)))
			})
		}
	})
}

var columnIcon = [...]string{"clipboard-paste", "bot", "", "file-pen", "check"}

var movesTo = []appui.Column{appui.ColToDo, appui.ColWorking, appui.ColReview, appui.ColDone}

func canDelete(c appui.Card) bool { return c.Holder == nil || c.Column() == appui.ColDone }

func (a *App) cardActs(key string) []act {
	c, ok := a.cardOf(key)
	if !ok {
		return nil
	}
	v := a.cardViewOf(c, true)
	if v.saving {
		return nil
	}
	var out []act
	switch v.work {
	case workStart:
		out = append(out, act{icon: "bot", name: "Start an agent", run: func() { a.cardWork(v) }})
	case workAnswer:
		out = append(out, act{icon: "circle-alert", name: "Open the question", run: func() { a.cardWork(v) }})
	}
	if v.to != (Route{}) {
		to := v.to
		to.Kind, to.Label = routeTalk, ""
		out = append(out, act{icon: "message-square", name: "Open the agent", run: func() { a.Open(to, false) }})
	}
	if !v.locked && !v.moving {
		for _, col := range movesTo {
			if m := c.MoveTo(col); col != v.col && m.Why == "" && !m.Start {
				out = append(out, act{icon: columnIcon[col], name: "Move to " + col.String(), run: func() { a.moveCard(key, col) }})
			}
		}
	}
	out = append(out, act{icon: "copy", name: "Copy the title", run: func() { a.copy(v.title) }})
	if !v.locked && !v.moving && canDelete(c) {
		out = append(out, act{icon: "trash-2", name: "Delete the card", danger: true, run: func() {
			if now, ok := a.cardOf(key); ok && canDelete(now) {
				a.deleteCard(now)
			}
		}})
	}
	return out
}

func (a *App) carried() []s.Attr {
	look := []s.Attr{s.Opacity(1), s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: tone.Shadow})}
	if a.isWide() {
		return append(look, s.Rotate(2))
	}
	return append(look, s.Scale(0.5), s.TranslatePercent(0, 45))
}

func (a *App) cardWork(v cardView) {
	switch v.work {
	case workStart:
		if c, ok := a.cardOf(v.key); ok {
			a.startCard(c)
		}
	case workAnswer:
		a.Open(v.to, false)
	case workChanges:
		to := v.to
		to.Kind, to.Label = routeReview, ""
		a.Open(to, false)
	}
}

func (a *App) cardSheet() {
	t := &a.tasks
	card := func() appui.Card {
		a.on()
		c, _ := a.cardOf(t.card.Get())
		return c
	}
	v := ui.NewMemo(func() cardView {
		c := card()
		if c.ID == "" {
			return cardView{}
		}
		return a.cardViewOf(c, true)
	})
	column(s.Gap(4)).Children(func() {
		txt(func() string { return v.Get().where }, font.Line, tone.Text3)
		ui.Show(func() bool { a.on(); w := t.words[t.card.Get()]; return w != "" && w != card().Title }, func() {
			txt(func() string { a.on(); return t.words[t.card.Get()] }, font.Body, tone.Text2).Selectable()
		})
	})
	ui.Show(func() bool { return v.Get().words != "" && v.Get().agent != "" }, func() {
		row(s.Gap(12)).Children(func() {
			ui.DynamicOn(func() [2]string { return [2]string{v.Get().harness, strconv.Itoa(int(v.Get().lamp))} }, func([2]string) {
				tile(v.Peek().harness, 32, v.Peek().lamp, tone.Sheet)
			})
			column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				line(func() string { return v.Get().agent }, font.Name, tone.Text)
				txt(func() string { return v.Get().words }, font.Line, tone.Text2).Style(s.MaxLines(3))
			})
		})
	})
	ui.Show(func() bool { return v.Get().work != workNone }, func() {
		column(s.Gap(8)).Children(func() {
			button(func() string { return v.Get().work.String() }, lookMain, func() {
				t.sheet.Set(false)
				a.cardWork(v.Peek())
			})
			ui.Show(func() bool { return v.Get().work == workStart }, func() {
				ui.Show(func() bool { return a.startWords(card()) != "" }, func() {
					txt(func() string { return a.startWords(card()) }, font.Small, tone.Text3).Style(s.TextAlign(s.Center))
					button("Choose another agent or folder", lookQuiet, func() {
						c, ok := a.cardOf(t.card.Peek())
						t.sheet.Set(false)
						if ok {
							a.newFor(c)
						}
					})
				})
			})
		})
	})
	column().Children(func() {
		ui.DynamicOn(func() string { return card().Machine }, a.cardsLookOnly)
		section("Move to", "").Style(s.PaddingTop(func() float32 {
			if v.Get().locked {
				return 20
			}
			return 0
		}))
		for _, col := range movesTo {
			why := func() string {
				m := card().MoveTo(col)
				switch {
				case v.Get().locked:
					return ""
				case m.Start:
					return "Starts an agent"
				case m.Why == "" && col == appui.ColDone && card().Holder != nil && card().Column() != col:
					return "Its agent stays open"
				}
				return m.Why
			}
			on := func() bool { return v.Get().col == col }
			choiceRow(columnIcon[col], fixed(col.String()), why, on, func() {
				t.sheet.Set(false)
				a.moveCard(t.card.Peek(), col)
			}).Disabled(func() bool { return v.Get().locked || card().MoveTo(col).Why != "" })
		}
		hairline(0)
		ui.Show(func() bool { return v.Get().to != (Route{}) }, func() {
			choiceRow("message-square", fixed("Open the agent"), fixed(""), nil, func() {
				to := v.Peek().to
				to.Kind, to.Label = routeTalk, ""
				t.sheet.Set(false)
				a.Open(to, false)
			})
		})
		ui.Show(func() bool { return canDelete(card()) }, func() {
			choiceRow("trash-2", fixed("Delete the card"), fixed(""), func() bool { return false }, func() {
				if c, ok := a.cardOf(t.card.Peek()); ok {
					a.deleteCard(c)
				}
			}).Disabled(func() bool { return v.Get().locked })
		})
	})
}

func (a *App) addParts() (stays, rest func()) {
	t := &a.tasks
	stays = func() {
		column(raisedStyle, s.Radius(24), s.Padding(6)).Children(func() {
			roundText(func() *ui.TextAreaElement {
				in := ui.TextAreaBase(t.text).Placeholder("What do you want done?").Lines(3, 9)
				in.Label("What do you want done?").Style(s.PaddingX(12), face(font.Body), s.MaxHeight(a.composerHeight(a.ownLine, font.Body)), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
				return in
			}).OnSubmit(a.addCard)
			row(s.Justify(s.End)).Children(func() {
				button("Add", lookMain, a.addCard).Disabled(func() bool {
					a.on()
					return strings.TrimSpace(t.text.Get()) == "" || !a.canAdd()
				})
			})
		})
	}
	return stays, func() {
		column().Children(func() {
			ui.DynamicOn(func() string { a.on(); return t.addTo.Machine }, a.cardsLookOnly)
			section("Project", "").Style(s.PaddingTop(4))
			ui.Show(func() bool { return a.noPlaceWhy() != "" }, func() {
				txt(a.noPlaceWhy, font.Line, tone.Text2).Style(s.PaddingBottom(8))
			})
			places := ui.NewMemoFunc(func() []Target { a.on(); return a.sessionPlaces() }, slices.Equal)
			ui.Watch(func() bool { return len(places.Get()) > 0 }, func(some, _ bool) {
				if some && t.addTo == (Target{}) {
					a.change(func() { t.addTo = places.Peek()[0] })
				}
			})
			ui.Show(func() bool { return len(places.Get()) == 0 }, a.noProjects)
			ui.For(places, func(p Target) Target { return p }, func(p Target) {
				choiceRow("folder", fixed(p.Session), fixed(p.Machine), func() bool { a.on(); return t.addTo.sameRun(p) }, func() {
					a.change(func() { t.addTo = p })
					if t.text.Peek() != "" {
						a.keepDrafts()
					}
				})
			})
		})
	}
}

func (a *App) noProjects() {
	up := ui.NewMemoFunc(func() []string { a.on(); return a.upMachines("") }, slices.Equal)
	column(s.Gap(12), s.Align(s.Start), s.PaddingY(8)).Children(func() {
		txt(func() string {
			switch names := up.Get(); len(names) {
			case 0:
				return "No machine answers now. Your text stays here."
			case 1:
				return names[0] + " has no project yet."
			}
			return "Your machines have no project yet."
		}, font.Body, tone.Text2)
		ui.Show(func() bool { return len(up.Get()) > 0 }, func() {
			button("New project", lookPlain, func() { a.newProject("") })
		}, func() { a.tryAgain(lookPlain) })
	})
}
