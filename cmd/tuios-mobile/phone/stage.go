package phone

import (
	"cmp"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	readEvery   = 4 * time.Second
	titleHeight = 48
	titleRoom   = 460
	onlyLook    = "This device may only look"
)

type stageView struct {
	pane         string
	space        int
	spaces       []int
	tree, whole  *Tree
	box          arrange.Rect
	hidden       []string
	own          bool
	single, many bool
	turn         uint64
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
		if w.Workspace > 0 && !slices.Contains(v.spaces, w.Workspace) {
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

func (a *App) terminal() {
	at := ui.NewMemo(func() *stage {
		a.on()
		if r := a.lastStage(); r.Machine != "" {
			return a.stageOf(r)
		}
		return nil
	})
	var shown *stage
	ui.DynamicOn(at.Get, func(st *stage) {
		if shown != nil && shown != st && shown.over {
			words := "The " + a.sessionWord() + " " + shown.at.Session + " ended."
			afterFrame(func() { a.say(words, nil) })
		}
		if shown = st; st == nil {
			a.noTerminal()
			return
		}
		a.session(st.at, TabTerminal, true)
	})
}

func (a *App) noTerminal() {
	a.main(fixed("Terminal"), nil, true, func() {
		known := func() bool {
			a.on()
			return len(a.snap.Machines) > 0
		}
		ui.Show(func() bool { return !known() }, a.connectUnder)
		ui.Show(func() bool { return len(a.upMachines("")) > 0 }, func() {
			a.emptyPage("No terminal is open", "Open one in the home folder of a machine.", func() { button("New terminal", lookMain, func() { a.newProject("") }) })
		}, func() {
			ui.Box().Style(s.Height(8), s.NoShrink(true))
			a.awayRows(a.awayOnes(func(Machine) bool { return false }), func() {})
		})
	})
}

func (a *App) emptyWords(title, words string) {
	column(s.PaddingTop(40), s.Gap(8)).Children(func() {
		withMark(txt(title, font.Sheet, tone.Text), MarkEmpty)
		txt(words, font.Body, tone.Text2)
	})
}

func (a *App) emptyPage(title, words string, do func()) {
	column(s.Width(s.Fill), s.MaxWidth(440)).Children(func() {
		a.emptyWords(title, words)
		column(s.PaddingTop(24), s.Gap(10)).Children(do)
	})
}

func (a *App) session(r Route, t Tab, root bool) {
	st := a.stageOf(r)
	if r.Window != "" && st.pane != r.Window {
		if !has(st.ws, r.Window) {
			st.rev++
			st.ws = append(st.ws, dc.WindowRow{ID: r.Window, DisplayName: r.Title, Harness: r.Harness})
			st.titles[r.Window] = cmp.Or(st.titles[r.Window], r.Title)
		}
		a.choose(st, r.Window)
	}
	ui.Show(func() bool { return a.draws(t) }, func() {
		if st.over && !root {
			afterFrame(func() { a.stageEnded(st) })
		}
		a.whereIs(st)
		a.usedNow(st.at)
		a.follow(st, root)
		a.steps(st)
		a.stagePage(st, root)
	})
}

func (a *App) stageEnded(st *stage) {
	a.say("The "+a.sessionWord()+" "+st.at.Session+" ended.", nil)
	a.leaveSession(st.at.Machine, st.at.Session)
}

func (a *App) follow(st *stage, root bool) {
	c := ui.Current()
	ui.Watch(func() [2]uint64 {
		a.on()
		return a.panesMark(st.at)
	}, func(_, _ [2]uint64) { a.readStage(st) })
	var stop func()
	var again func()
	again = func() {
		if !st.busy {
			a.readStage(st)
		}
		stop = c.After(readEvery, again)
	}
	stop = c.After(0, again)
	ui.OnCleanup(func() { stop() })
	ui.Watch(func() string {
		a.on()
		a.whereIs(st)
		return st.id
	}, func(id, _ string) {
		if id != "" && !st.over {
			a.usedNow(st.at)
		}
	})
	if !root {
		ui.Watch(func() bool {
			a.on()
			return st.over
		}, func(over, _ bool) {
			if over {
				a.stageEnded(st)
			}
		})
	}
}

func (a *App) whereIs(st *stage) string {
	m := a.machineOf(st.at.Machine)
	if m == nil || !m.Up() || !m.State.Fresh() {
		return st.at.Session
	}
	named := -1
	for i, ss := range m.State.Sessions {
		if ss.ID == st.id && (st.id != "" || ss.Name == st.was) {
			if ss.Name == st.was {
				return st.at.Session
			}
			st.was = ""
			return ss.Name
		}
		if ss.Name == st.at.Session {
			named = i
		}
	}
	if named < 0 || st.id != "" && m.State.Sessions[named].ID != "" {
		return ""
	}
	st.id, st.was = m.State.Sessions[named].ID, ""
	return st.at.Session
}

func (a *App) stagePage(st *stage, root bool) {
	live := ui.NewSignal(uint64(0))
	size := ui.NewSignal(ui.Size{})
	move := newSlide()
	view := ui.NewMemoFunc(func() stageView {
		a.on()
		room := size.Get()
		room.Height = move.height(room.Height)
		v := a.viewFor(st, room)
		v.turn = live.Get()
		return v
	}, func(x, y stageView) bool { return x.whole == y.whole && reflect.DeepEqual(x, y) })
	a.chords(func() Route { return st.route(view.Peek().pane) })
	p := &stagePart{a: a, st: st, view: view, live: live, drag: ui.NewSignal(uint64(0)), slide: move, tabs: map[int]ui.Element{}, heads: map[string]ui.Element{}}
	st.shows = func(k AgentKey) bool {
		return k.Machine == st.at.Machine && k.Session == st.at.Session && slices.Contains(view.Peek().panes(), k.Window)
	}
	a.term.page = func(r Route) menuPage { return p.panePage(r.Window, false) }
	loud := func() bool { return !a.tightTyping() && !a.shortInput() }
	empty := func() bool {
		a.on()
		return st.loaded && view.Get().pane == ""
	}
	p.slide.draw(func() bool { return a.wide() && !a.keyBarShown() }, func() {
		ui.Show(loud, func() {
			p.bar(root)
		})
		ui.Show(func() bool { a.on(); return len(st.saved) > 0 }, func() {
			row(s.PaddingX(12), s.Gap(8)).Children(func() {
				txt("The app kept your typing.", font.Small, tone.Text2).Style(s.Grow(1))
				button("Discard", lookQuiet, func() { a.change(func() { st.saved = st.saved[1:] }) })
				button("Open and send", lookPlain, func() {
					if !a.may(st.at.Machine, "open") {
						return
					}
					input := st.saved[0]
					st.saved = st.saved[1:]
					a.addPane(st.at, "new-window", map[string]any{}, "The pane did not open", input)
				})
			})
		})
		ui.Show(empty, p.empty, func() {
			ui.Show(func() bool {
				a.on()
				return !st.loaded && view.Get().pane == ""
			}, func() {
				ui.DynamicOn(func() [2]string {
					a.on()
					if m := a.machineOf(st.at.Machine); m != nil && !m.Up() {
						return [2]string{awayWords(*m), "The panes show again when it answers."}
					} else if st.err != "" {
						return [2]string{"The panes do not show", st.err}
					}
					return [2]string{}
				}, func(words [2]string) {
					if words[0] == "" {
						column(s.Width(s.Fill), s.Padding(12, margin)).Children(func() { waits("Loading the panes", true) })
						return
					}
					column(s.Padding(0, margin), s.MaxWidth(440+2*margin)).Children(func() {
						a.emptyPage(words[0], words[1], func() {
							button("Try again", lookMain, func() {
								a.B.Retry(st.at.Machine)
								a.change(func() { a.readStage(st) })
							})
						})
					})
				})
			})
			column(s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				body := ui.Box().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Margin(func() s.Edges {
					fold := a.underFold(p.slide)
					if a.lay.Get().Panes == 1 || a.tightTyping() {
						return s.Edges{Bottom: fold}
					}
					return s.Edges{Left: appui.StageGap, Right: appui.StageGap, Bottom: appui.StageGap + fold}
				}))
				p.body = body
				body.Children(p.stage)
				ui.Watch(body.Size().Get, func(v, _ ui.Size) { size.Set(v) })
				if !a.agentsOn(st.at.Machine) {
					return
				}
				a.askOver(func() Route { return st.route(view.Get().pane) }, nil, &askStage{low: p.underStrips, bare: func() bool {
					a.on()
					return !st.loaded && view.Get().pane == "" && (st.err != "" || !a.isUp(st.at.Machine))
				}, waits: func() bool {
					a.on()
					return !st.loaded && view.Get().pane == "" && st.err == "" && a.isUp(st.at.Machine)
				}, at: func(k AgentKey) (askSpot, bool) {
					v := view.Get()
					gap := float32(0)
					if a.lay.Get().Panes != 1 && !a.tightTyping() {
						gap = appui.StageGap
					}
					r, ok := v.tree.Frames(v.box)[k.Window]
					return askSpot{Rect: arrange.Rect{X: r.X + gap, Y: r.Y, W: r.W, H: r.H}, under: v.box.H - r.Y - r.H + gap, whole: v.box.H + gap}, ok && k.Machine == st.at.Machine && k.Session == st.at.Session
				}})
			})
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
	ui.Watch(func() string { return strings.Join(view.Get().panes(), " ") }, func(string, string) { a.look() })
	ui.Watch(func() string { return view.Get().pane }, func(now, was string) {
		if len(st.pending) == 0 && was != "" && !provisional(was) && now != was && !has(a.panes(st), was) && !a.known.gone[st.route(was).key()] {
			a.say("The pane "+st.titles[was]+" closed.", nil)
		}
		a.look()
	})
}
