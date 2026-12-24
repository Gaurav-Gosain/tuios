package phone

import (
	"cmp"
	"reflect"
	"slices"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	// readEvery is how often a session on the screen is read again.
	readEvery = 4 * time.Second
	// titleHeight is the least height of the row of a pane with its name and its buttons.
	titleHeight = 48
)

// stageView is what the page of a session shows now.
type stageView struct {
	pane   string
	space  int
	spaces []int
	// tree is what box shows, and whole the layout of the workspace.
	tree, whole *Tree
	box         arrange.Rect
	hidden      []string
	// own says that tree is the layout of the machine, so that a border
	// moves and a pane has true sides.
	own bool
	// single is one pane alone, and many says that the workspace has more.
	single, many bool
	// turn changes with each step of a border that a finger moves.
	turn uint64
}

func (v stageView) panes() []string {
	if v.box.W <= 0 || v.box.H <= 0 {
		return nil
	}
	ids := v.tree.Leaves()
	slices.Sort(ids)
	return ids
}

func (a *App) viewFor(st *stage, box ui.Size) stageView {
	ws := a.panes(st)
	v := stageView{pane: a.paneIn(st, ws), box: arrange.Rect{W: box.Width, H: box.Height}, single: a.lay.Get().Panes == 1 || st.enlarged || a.tightTyping()}
	for _, w := range ws {
		if w.ID == v.pane {
			v.space = w.Workspace
		}
		if !slices.Contains(v.spaces, w.Workspace) {
			v.spaces = append(v.spaces, w.Workspace)
		}
	}
	if v.pane == "" {
		return v
	}
	v.whole, v.own = st.treeOf(ws, v.pane, v.space)
	v.many = len(v.whole.Leaves()) > 1
	if v.single {
		v.tree = &Tree{Pane: v.pane}
		return v
	}
	v.tree, v.hidden = arrange.Fit(v.whole, v.pane, v.box, func(id string) bool { return a.paneRow(st.route(id)).Item != nil })
	v.own = v.own && v.tree == v.whole
	for _, w := range ws {
		if w.Workspace == v.space && !slices.Contains(v.whole.Leaves(), w.ID) {
			v.hidden = append(v.hidden, w.ID)
		}
	}
	return v
}

// terminal is the Terminal screen: the session used last.
func (a *App) terminal() {
	at := ui.NewMemo(func() string {
		a.on()
		return a.lastStage().key()
	})
	ui.DynamicOn(at.Get, func(string) {
		r := a.lastStage()
		if was := a.known.last; was.Machine != "" && was.key() != r.key() {
			st := a.stageOf(was)
			if a.whereIs(st) != "" {
				a.sessionRenamed(was.Machine, was.Session, r.Session)
			} else if st.id != "" {
				ui.AfterFrame(func() { a.say("The project "+was.Session+" ended.", nil) })
			}
		}
		if r.Machine == "" {
			a.noTerminal()
			return
		}
		a.session(r, TabTerminal, true)
	})
}

func (a *App) noTerminal() {
	a.main(fixed("Terminal"), nil, true, func() {
		known := func() bool {
			a.on()
			return len(a.snap.Machines) > 0
		}
		ui.Show(func() bool { return !known() }, func() { column(s.MaxWidth(440)).Children(a.connect) })
		ui.Show(func() bool { return len(a.upMachines("")) > 0 }, func() {
			a.emptyWords("No terminal is open", "Open one in the home folder of a machine.")
			row(s.PaddingTop(20)).Children(func() { button("New terminal", lookMain, func() { a.newProject("") }) })
		}, a.awayMachines)
	})
}

func (a *App) emptyWords(title, words string) {
	column(s.PaddingTop(40), s.Gap(8)).Children(func() {
		txt(title, font.Sheet, tone.Text)
		txt(words, font.Body, tone.Text2)
	})
}

// session is the page of a session: its panes side by side, or one of them on a
// phone. root says that it is a main screen and has no page before it.
func (a *App) session(r Route, t Tab, root bool) {
	st := a.stageOf(r)
	if r.Window != "" && st.pane != r.Window {
		if !st.loaded && !has(st.ws, r.Window) {
			st.ws = append(st.ws, dc.WindowRow{ID: r.Window, DisplayName: r.Title, Harness: r.Harness})
			st.titles[r.Window] = cmp.Or(st.titles[r.Window], r.Title)
		}
		a.choose(st, r.Window)
	}
	ui.Show(func() bool { return a.tab.Get() == t }, func() {
		a.usedNow(st.at)
		a.follow(st)
		a.steps(st)
		a.stagePage(st, root)
	})
}

// follow keeps st up to date while its page shows.
func (a *App) follow(st *stage) {
	c := ui.Current()
	ui.Watch(func() [2]uint64 {
		a.on()
		return a.panesMark(st.at)
	}, func(_, _ [2]uint64) { a.readStage(st) })
	var stop func()
	var again func()
	again = func() {
		a.readStage(st)
		stop = c.After(readEvery, again)
	}
	stop = c.After(0, again)
	ui.OnCleanup(func() { stop() })
	ui.Watch(func() string {
		a.on()
		return a.whereIs(st)
	}, func(now, _ string) {
		switch {
		case now == "" && st.id != "":
			a.say("The project "+st.at.Session+" ended.", nil)
			a.leaveSession(st.at.Machine, st.at.Session)
		case now != "" && now != st.at.Session:
			a.sessionRenamed(st.at.Machine, st.at.Session, now)
		}
	})
}

// whereIs is the name of the session of st now, or empty when it ended. A
// session keeps its id when it gets a new name.
func (a *App) whereIs(st *stage) string {
	m := a.machineOf(st.at.Machine)
	if m == nil || !m.Up() || !m.State.Fresh() {
		return st.at.Session
	}
	name := ""
	for _, ss := range m.State.Sessions {
		if ss.Name == st.at.Session {
			st.id, st.was = ss.ID, ""
			return ss.Name
		}
		if ss.ID != "" && ss.ID == st.id {
			name = ss.Name
			if name == st.was {
				name = st.at.Session
			}
		}
	}
	return name
}

func (a *App) stagePage(st *stage, root bool) {
	live := ui.NewSignal(uint64(0))
	size := ui.NewSignal(ui.Size{})
	view := ui.NewMemoFunc(func() stageView {
		a.on()
		v := a.viewFor(st, size.Get())
		v.turn = live.Get()
		return v
	}, func(x, y stageView) bool { return x.whole == y.whole && reflect.DeepEqual(x, y) })
	a.chords(func() Route { return st.route(view.Peek().pane) })
	p := &stagePart{a: a, st: st, view: view, live: live, drag: ui.NewSignal(uint64(0)), moving: ui.NewSignal(false), tabs: map[int]ui.Element{}, heads: map[string]ui.Element{}}
	a.sheet(p.moving, "Move the pane", 0.62, p.places)
	loud := func() bool { return !a.tightTyping() }
	empty := func() bool {
		a.on()
		return st.loaded && view.Get().pane == ""
	}
	column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Show(loud, func() {
			p.bar(root)
			ui.Show(func() bool { return a.lay.Get().Panes == 1 }, p.strip, p.hiddenPanes)
		})
		ui.Show(empty, p.empty, func() {
			ui.Show(func() bool {
				a.on()
				return !st.loaded && view.Get().pane == ""
			}, func() {
				txt(func() string {
					a.on()
					if st.err != "" {
						return st.err
					}
					if m := a.machineOf(st.at.Machine); m != nil && !m.Up() {
						return a.listWords(m.Name, nil)
					}
					return "Loading the panes"
				}, font.Line, tone.Text2).Style(s.Padding(12, margin))
			})
			body := ui.Box().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Margin(func() s.Edges {
				if a.lay.Get().Panes == 1 || a.tightTyping() {
					return s.Edges{}
				}
				return s.Edges{Left: appui.StageGap, Right: appui.StageGap, Bottom: appui.StageGap}
			}))
			p.body = body
			body.Children(p.stage)
			ui.Watch(body.Size().Get, func(v, _ ui.Size) { size.Set(v) })
			a.paneKeys(func() (Route, bool) {
				id := view.Get().pane
				return st.route(id), id != ""
			})
		})
	})
	ui.Show(func() bool {
		a.on()
		return st.enlarged && a.lay.Get().Panes != 1 && view.Get().many
	}, func() {
		ui.Shortcut(0, ui.KeyBack, func() { a.change(func() { st.enlarged = false }) })
	})
	ui.Watch(func() string { return view.Get().pane }, func(now, was string) {
		if was != "" && now != was && !has(a.panes(st), was) && !a.known.gone[st.route(was).key()] {
			a.say("The pane "+st.titles[was]+" closed.", nil)
		}
		a.look()
	})
}
