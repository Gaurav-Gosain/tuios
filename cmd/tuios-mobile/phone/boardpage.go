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

// cardKey is what a card drags: its key.
type cardKey string

// finishedShown is how many finished cards show before "Show more".
const finishedShown = 8

// boardPage is the task board: one column at a time on a phone, all of them on a
// tablet.
func (a *App) boardPage() {
	t := &a.tasks
	t.shown++
	ui.OnCleanup(func() { t.shown-- })
	ui.Current().Post(func() { a.change(func() { a.freshTasks(); a.readTasks() }) })
	view := ui.NewMemoFunc(a.boardNow, func(x, y boardView) bool { return reflect.DeepEqual(x, y) })
	row(s.Gap(4), s.MinHeight(56), s.NoShrink(true), s.Padding(4, margin, 4, 8)).Children(func() {
		tap("Back", func() { a.back() }).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			Icon("chevron-left", 22, tone.Text)
		})
		scale, size, small, win := textScale(), textSize(font.Title), textSize(font.Sheet), ui.Current().Size()
		txt("Board", font.Title, tone.Text).Role(ui.RoleHeading).Style(s.LetterSpacing(-0.6), s.Grow(1), s.NoShrink(a.wide), s.MinWidth(0), s.Basis(func() s.Length {
			if a.wide() {
				return s.Auto
			}
			return s.Px(0)
		}), s.FontSize(func() float32 {
			if !a.wide() && (scale() >= hugeText || win.Get().Width < 350*scale()) {
				return small()
			}
			return size()
		}))
		ui.Show(a.wide, a.boardFilters, a.boardFilterButton)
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
		return t.filter.Get() == (taskFilter{}) && view.Get().empty() && (a.tasksRead() || len(a.upMachines("")) == 0)
	}, a.noTasks, func() {
		ui.Show(a.wide, func() { a.wideBoard(view) }, func() { a.narrowBoard(view) })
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

// tasksRead reports whether each connected machine gave its cards.
func (a *App) tasksRead() bool {
	for _, m := range a.snap.Machines {
		if t := a.tasks.by[m.Name]; m.Up() && (t == nil || !t.got) {
			return false
		}
	}
	return true
}

// empty reports whether no column has a card.
func (b boardView) empty() bool {
	return !slices.ContainsFunc(b[:], func(l []cardView) bool { return len(l) > 0 })
}

// first is the column to show first under the filter. See appui.Board.First.
func (b boardView) first() appui.Column {
	var full appui.Board
	for col, l := range b {
		full[col] = make([]appui.Card, len(l))
	}
	return full.First()
}

// boardNotes say which machines do not give their cards, one line each.
func (a *App) boardNotes() {
	notes := ui.NewMemoFunc(func() []string {
		a.on()
		var out []string
		for _, m := range a.snap.Machines {
			t := a.tasks.by[m.Name]
			switch {
			case t != nil && t.why != "":
				out = append(out, t.why)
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
		for _, m := range a.snap.Machines {
			if m.Up() && a.cardsLocked(m.Name) {
				out = append(out, m.Name)
			}
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(locked.Get()) > 0 }, func() {
		column(s.Gap(8), s.NoShrink(true), s.Padding(0, margin, 12, margin)).Children(func() {
			a.manyInSheet(locked, "Cards that you cannot change", func(n int) string { return itoa(n) + " machines do not let this device change cards" }, a.cardsLookOnly)
		})
	})
	ui.Show(func() bool { return len(notes.Get()) > 0 }, func() {
		column(s.Gap(4), s.NoShrink(true), s.Padding(0, margin, 8, margin)).Children(func() {
			a.manyInSheet(notes, "Cards that are missing or old", func(n int) string { return "Cards of " + itoa(n) + " machines are missing or old" }, func(n string) { txt(n, font.Line, tone.Text2) })
		})
	})
}

// manyInSheet shows one item in its place. For more of them it shows one line
// that opens them in a sheet, so that they never push the page away.
func (a *App) manyInSheet(items *ui.Memo[[]string], title string, words func(n int) string, show func(string)) {
	each := func() { ui.For(items, func(x string) string { return x }, show) }
	ui.Show(func() bool { return len(items.Get()) > 1 }, func() {
		open := ui.NewSignal(false)
		a.sheet(open, title, 0.86, each)
		now := func() string { return words(len(items.Get())) }
		opensLine(now, open, func() { line(now, font.Line, tone.Text2).Style(tabular) })
	}, each)
}

// cardsLookOnly says that this device may not change the cards of a machine,
// with the way to allow it. It shows nothing when the device may.
func (a *App) cardsLookOnly(machine string) {
	a.lookOnly(machine, func() string {
		a.on()
		if !a.cardsLocked(machine) {
			return ""
		}
		return machine + " does not let this device change its cards."
	}, func() appui.Grant { a.on(); return a.grantOf(machine, "write") })
}

// noTasks is the board without a card. It leads to what comes first: a machine,
// a machine that answers, or a card.
func (a *App) noTasks() {
	part := func(title, words string, do func()) func() {
		return func() {
			column(s.PaddingX(margin)).Children(func() { a.emptyPage(title, words, do) })
		}
	}
	ui.Show(func() bool { a.on(); return len(a.snap.Machines) == 0 },
		part("No machine yet", "The board shows the cards of your machines. Add a machine first.", func() {
			button("Add a machine", lookMain, a.goTo(routePair, "Add a machine"))
		}), func() {
			ui.Show(func() bool { a.on(); return len(a.upMachines("")) == 0 },
				part("No machine answers now", "The board shows the cards when a machine answers.", func() { a.tryAgain(lookMain) }),
				part("No cards yet", "Write down what you want done. Start an agent on it now or later.", func() { button("Add a card", lookMain, a.writeCard) }))
		})
}

// boardChip is a small round choice: a project, or the agent harness with its
// agents.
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
	return tap(label, fn).AccessSelected(on).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MinHeight(44), s.PaddingX(16), s.Radius(22), s.Background(func() s.Color {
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

// filterChoice is a project or a team that the board can show alone.
type filterChoice struct {
	taskFilter
	name, harness string
}

func (a *App) filterChoices() []filterChoice {
	a.on()
	var out []filterChoice
	seen := map[string]bool{}
	cards, held := a.taskCards(), map[string]bool{}
	for _, c := range cards {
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

// boardFilters are the projects and the teams beside the title of a tablet.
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

// boardFilterButton is the same choice on a phone, as a menu.
func (a *App) boardFilterButton() {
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
		tap(func() string { return "Show: " + name() }, func() { open.Set(true) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.MinHeight(48), s.Padding(0, 12, 0, 18), s.MarginRight(6), s.Radius(24), s.Background(tone.Fill), s.MaxWidth(150)).Children(func() {
			line(name, font.Line, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
			Icon("chevron-down", 16, tone.Text2)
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
		t.addTo = Target{}
		if list := a.sessionPlaces(); len(list) > 0 {
			t.addTo = list[0]
		}
	})
	t.adding.Set(true)
}

// takesCards makes el a place to drop cards of the board: col lights up while a
// card that can go there is over it.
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

// columnMin is the least width of a column. The board scrolls sideways where the
// five do not fit.
const (
	columnMin = 226
	columnGap = 10
)

// wideBoard is every column side by side.
func (a *App) wideBoard(view *ui.Memo[boardView]) {
	size, safe, scale := ui.Current().Size(), ui.Current().SafeArea(), textScale()
	width := func() s.Length {
		in := safe.Get()
		room := size.Get().Width - in.Left - in.Right - railWidth - 2*margin - columnGap*float32(appui.Columns-1)
		return s.Px(max(columnMin*max(1, scale()), float32(int(room/float32(appui.Columns)))))
	}
	needs := func() bool { a.on(); return len(view.Get()[appui.ColNeedsYou]) > 0 }
	columns := func() {
		for col := range appui.Columns {
			el := column(s.Width(width), s.NoShrink(true), s.Radius(22), s.BorderWidth(1), s.BorderColor(func() s.Color {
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
				row(s.Gap(8), s.Padding(16, 14, 10, 14), s.NoShrink(true)).Role(ui.RoleHeading).Children(func() {
					if col == appui.ColNeedsYou {
						ui.Show(needs, waitDot)
					}
					txt(col.String(), font.Header, tone.Text)
					txt(func() string { return strconv.Itoa(len(view.Get()[col])) }, font.Line, tone.Text3)
				})
				a.columnCards(view, col, 10, 14)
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
	withMark(ui.Row().Style(s.Overflow(s.ScrollX), s.Grow(1), s.Basis(0), s.Align(s.Stretch), s.Gap(columnGap), s.Padding(8, margin, 28, margin)), MarkWide).Children(columns)
}

// waitDot marks the column of what waits for the person.
func waitDot() {
	ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.NoShrink(true), s.Background(tone.Need))
}

// narrowBoard is one column with the names of all above it. A swipe goes to the
// next.
func (a *App) narrowBoard(view *ui.Memo[boardView]) {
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
		column(s.Height(s.Fill)).Children(func() { a.columnCards(view, appui.Column(i), margin, barRoom+8) })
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

// dropWords say what letting go does now.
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

// columnTab is the name of a column with its count. All five fit beside each
// other, so a card can go to any of them at once. With large text they are as
// wide as their names, and the row moves sideways.
func (a *App) columnTab(view *ui.Memo[boardView], col appui.Column, large bool) ui.Element {
	t := &a.tasks
	on := func() bool { return t.col.Get() == int(col) }
	count := func() string { return strconv.Itoa(len(view.Get()[col])) }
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
	el := tap(func() string { return col.String() + ", " + count() }, func() { t.col.Set(int(col)) }).Role(ui.RoleTab).AccessSelected(on).
		Style(columnStyle, s.Align(s.Center), s.Justify(s.Center), s.Gap(1), s.Grow(share), s.Basis(0), s.MinWidth(0), s.Shrink(1), s.MinHeight(56), s.PaddingY(6), s.Radius(18), s.Background(func() s.Color {
			switch {
			case a.dropsHere(col):
				return tone.PrimBg
			case on():
				return tone.Fill2
			}
			return tone.Fill
		}))
	name := font.Tab
	if large {
		name = font.Line
		el.Style(s.Grow(0), s.Basis(s.Auto), s.NoShrink(true), s.PaddingX(16))
	}
	return a.takesCards(el, col).Children(func() {
		row(s.Gap(6)).Children(func() {
			ui.Show(waits, waitDot)
			txt(count, font.Name, tone.Text2).Style(s.FontWeight(600), s.TextColor(fg(tone.Text2, tone.Text)), s.FontFeatures("cv11, ss01, tnum"))
		})
		txt(col.String(), name, tone.Text2).Style(s.TextAlign(s.Center), s.FontWeight(500), s.TextColor(fg(tone.Text2, tone.Text)))
	})
}

// columnCards are the cards of a column, below each other.
func (a *App) columnCards(view *ui.Memo[boardView], col appui.Column, side, end float32) {
	list := ui.NewMemoFunc(func() []cardView {
		l := view.Get()[col]
		if col == appui.ColDone && !a.tasks.all.Get() {
			l = l[:min(len(l), finishedShown)]
		}
		return l
	}, slices.Equal)
	more := func() int {
		if col != appui.ColDone || a.tasks.all.Get() {
			return 0
		}
		return max(0, len(view.Get()[col])-finishedShown)
	}
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), columnStyle).Children(func() {
		column(s.Gap(10), s.Padding(2, side, end, side)).Children(func() {
			ui.For(list, func(v cardView) string { return v.key }, a.taskCard)
			ui.Show(func() bool { return more() > 0 }, func() {
				button(func() string { return "Show " + strconv.Itoa(more()) + " more" }, lookQuiet, func() { a.tasks.all.Set(true) })
			})
			ui.Show(func() bool { a.on(); return len(list.Get()) == 0 && col != appui.ColToDo && a.tasksRead() }, func() {
				txt(map[appui.Column]string{
					appui.ColWorking:  "No agent is at work on a card.",
					appui.ColNeedsYou: "Nothing needs you.",
					appui.ColReview:   "Nothing to look at.",
					appui.ColDone:     "Nothing is finished yet.",
				}[col], font.Line, tone.Text3).Style(s.Padding(8, 4))
			})
			if col == appui.ColToDo {
				tap("Add a card", a.writeCard).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.MinHeight(48), s.Radius(controlRadius), s.Background(tone.Fill)).Children(func() {
					Icon("plus", 18, tone.Text2)
					txt("Add a card", font.Button, tone.Text2)
				})
			}
		})
	})
}

// taskCard is a card. A touch opens its agent, or the card itself while it has
// none. Held, it goes to another column.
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
		if v.work != workNone {
			column(s.Padding(0, 12, 12, 12)).Children(func() {
				look := lookPlain
				if v.work == workAnswer {
					look = lookMain
				}
				button(v.work.String(), look, func() { a.cardWork(v) }).Label(v.work.String() + ": " + v.title).Style(s.PaddingX(8))
			})
		}
	})
}

// taskFace is what a card says: the work, its project, and its agent.
func (a *App) taskFace(v cardView) {
	column(s.Padding(12, 14, 14, 16), s.Gap(2)).Children(func() {
		column(s.PaddingRight(40), s.Gap(1)).Children(func() {
			txt(v.title, font.Name, tone.Text).Style(s.MaxLines(4))
			line(v.where, font.Small, tone.Text3)
		})
		if v.agent != "" {
			row(s.Gap(10), s.PaddingTop(10)).Children(func() {
				if v.to == (Route{}) {
					tile(v.harness, 26, v.lamp, tone.Raised)
				} else {
					a.tileOf(v.to, v.harness, 26, v.lamp, tone.Raised)
				}
				line(v.agent, font.Name, tone.Text).Style(s.Grow(1), s.Basis(0))
				if v.since > 0 {
					txt(func() string {
						a.clock.Get()
						return Age(a.now(), v.since, v.timer)
					}, font.Small, tone.Text3).Style(s.FontFeatures("cv11, ss01, tnum"), s.NoWrap(true))
				}
			})
		}
		if v.words != "" {
			txt(v.words, font.Line, tone.Text2).Style(s.MaxLines(2), s.PaddingTop(6))
		}
	})
}

// columnIcon is the sign of a column in a menu. No card goes to Needs you.
var columnIcon = [...]string{"clipboard-paste", "bot", "", "file-pen", "check"}

// movesTo are the columns that a person can put a card in.
var movesTo = []appui.Column{appui.ColToDo, appui.ColWorking, appui.ColReview, appui.ColDone}

// canDelete reports whether a card can go: not while an agent works on it.
func canDelete(c appui.Card) bool { return c.Holder == nil || c.Column() == appui.ColDone }

// cardActs are what a person can do with a card now. The answer to a question is
// on the page of the question, so the menu only leads there.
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

// carried is how a card looks under the finger. On a phone it is small and below
// the finger, so that it leaves the name of the column in sight.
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

// cardSheet is all of a card, and what the person can do with it.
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

// addParts is the sheet of a new card: the text, which stays over the keyboard,
// and the projects.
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
				choiceRow("folder", fixed(p.Session), fixed(p.Machine), func() bool { a.on(); return t.addTo.sameRun(p) }, func() { a.change(func() { t.addTo = p }) })
			})
		})
	}
}

// noProjects is the list of projects without one, with the way to the first.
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
