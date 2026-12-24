//go:build mygo0

package phone

import (
	"cmp"
	"path"
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type readyAgent struct {
	Harness    string `json:"harness"`
	Name       string `json:"name"`
	Command    string `json:"command"`
	Installed  bool   `json:"installed"`
	SignedIn   string `json:"signed_in"`
	UsageLimit bool   `json:"usage_limit"`
}

func (g readyAgent) label() string { return cmp.Or(g.Name, g.Command, g.Harness) }

func (g readyAgent) note() string {
	switch {
	case g.UsageLimit:
		return "Usage limit"
	case g.SignedIn == "no":
		return "Not signed in"
	}
	return ""
}

type starts struct {
	at, asked   time.Time
	busy, known bool
	agents      []readyAgent
	folders     []string
}

const (
	startsAgain   = time.Minute
	startsRetry   = 5 * time.Second
	startsRecheck = 15 * time.Second
	startsShown   = 6
	foldersShown  = 5
	noPanesWidth  = 440
)

func (a *App) startsOf(c *ui.Context, machine string) *starts {
	st := a.starts[machine]
	if st == nil {
		st = &starts{}
		a.starts[machine] = st
	}
	if !a.mayOpen(machine) {
		st.at, st.known = time.Time{}, false
		left := startsRecheck - a.now().Sub(st.asked)
		if left <= 0 {
			st.asked, left = a.now(), startsRecheck
			go a.B.AskRights(machine)
		}
		c.After(left)
		return st
	}
	every := startsAgain
	if !st.known {
		every = startsRetry
	}
	switch left := every - a.now().Sub(st.at); {
	case st.busy || !a.connected(machine):
	case left <= 0:
		a.readStarts(machine, st)
	case !st.known:
		c.After(left)
	}
	return st
}

func (a *App) mayOpen(machine string) bool { return len(a.grantOf(machine, "open").Missing) == 0 }

func (a *App) readStarts(machine string, st *starts) {
	st.busy, st.at = true, a.now()
	go func() {
		defer a.redraw()
		err := a.B.Call(machine, "agent-readiness", map[string]any{"harnesses": []string{"none"}}, &struct{}{})
		if err != nil && dc.VerbErrCode(err) == "" {
			a.pending <- func() { st.busy = false }
			return
		}
		a.pending <- func() { st.known = true }
		a.redraw()
		var ready struct {
			Agents []readyAgent `json:"agents"`
		}
		var past struct {
			Conversations []struct {
				Harness string `json:"harness"`
				Cwd     string `json:"cwd"`
				EndedAt int64  `json:"ended_at"`
			} `json:"conversations"`
		}
		var wg sync.WaitGroup
		wg.Go(func() { _ = a.B.Call(machine, "agent-readiness", map[string]any{}, &ready) })
		wg.Go(func() { _ = a.B.Call(machine, "list-conversations", map[string]any{}, &past) })
		wg.Wait()
		slices.SortStableFunc(past.Conversations, func(x, y struct {
			Harness string `json:"harness"`
			Cwd     string `json:"cwd"`
			EndedAt int64  `json:"ended_at"`
		}) int {
			return cmp.Compare(y.EndedAt, x.EndedAt)
		})
		used := map[string]int{}
		var folders []string
		for _, p := range past.Conversations {
			used[p.Harness]++
			folders = append(folders, p.Cwd)
		}
		agents := slices.DeleteFunc(ready.Agents, func(g readyAgent) bool { return !g.Installed || g.Command == "" })
		a.pending <- func() {
			if m := a.machineOf(machine); m != nil {
				for _, ag := range m.State.Agents {
					used[ag.Harness]++
				}
			}
			slices.SortStableFunc(agents, func(x, y readyAgent) int { return used[y.Harness] - used[x.Harness] })
			st.busy, st.agents, st.folders = false, agents, folders
		}
	}()
}

func (a *App) foldersOf(r Route, st *starts, home string) []string {
	var out []string
	add := func(dir string) {
		if dir = path.Clean(dir); path.IsAbs(dir) && len(out) < foldersShown && !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	add(home)
	if m := a.machineOf(r.Machine); m != nil {
		agents := slices.Clone(m.State.Agents)
		slices.SortStableFunc(agents, func(x, y dc.Agent) int { return cmp.Compare(y.StateAt, x.StateAt) })
		for _, ag := range agents {
			add(ag.Cwd)
		}
	}
	for _, dir := range st.folders {
		add(dir)
	}
	return out
}

func (a *App) readHome(r Route, v *noPanesState) {
	if v.asked || !a.connected(r.Machine) {
		return
	}
	v.asked = true
	go func() {
		var info struct {
			StartDir string `json:"start_dir"`
		}
		_ = a.B.Call(r.Machine, "session-info", map[string]any{"session": r.Session}, &info)
		a.pending <- func() { v.home = info.StartDir }
		a.redraw()
	}()
}

type noPanesState struct {
	dir, home, busy string
	done            time.Time
	all, asked      bool
}

func (v *noPanesState) starting(a *App, c *ui.Context) string {
	if v.busy == "" || v.done.IsZero() {
		return v.busy
	}
	left := 2*time.Second - a.now().Sub(v.done)
	if left <= 0 {
		v.busy, v.done = "", time.Time{}
		return ""
	}
	c.After(left)
	return v.busy
}

func (a *App) startIn(r Route, v *noPanesState, what, verb string, params map[string]any, fail string) {
	if v.busy != "" {
		return
	}
	v.busy, v.done = what, time.Time{}
	params["session"], params["focus"] = r.Session, false
	if v.dir != "" {
		params["cwd"] = v.dir
	}
	go func() {
		out, ok := a.do(r.Machine, verb, params, fail)
		id, _ := out["window_id"].(string)
		name, _ := out["name"].(string)
		plain := what
		if verb == "new-window" {
			plain = "Shell"
		}
		a.pending <- func() {
			if !ok || id == "" {
				v.busy = ""
				if st := a.starts[r.Machine]; st != nil {
					st.at = time.Time{}
				}
				return
			}
			v.done = a.now()
			a.showStarted(r, id, a.newName(Route{Machine: r.Machine, Session: r.Session, Window: id}, name, plain))
		}
		a.redraw()
	}()
}

func (a *App) showStarted(r Route, id, title string) {
	top := a.top()
	if top == nil || top.Kind != routeSession || top.Machine != r.Machine || top.Session != r.Session {
		return
	}
	if a.lay.Panes == 1 {
		a.openPane(r.Machine, r.Session, id, title, "")
		return
	}
	a.selectPane(r, id, title)
}

func (a *App) noPanes(c *ui.Context, s *Style, r Route, lead func()) {
	a.bare = true
	a.typing, a.typeNext, a.lastTerm = "", "", ""
	page := ui.Column(c.Key("no-panes")).Grow(1).Basis(0).
		Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Enter: &ui.Motion{Y: 8}})
	v := ui.Local(page, "no-panes", func() noPanesState { return noPanesState{} })
	st := a.startsOf(c, r.Machine)
	up := a.connected(r.Machine)
	a.readHome(r, v)
	folders := a.foldersOf(r, st, v.home)
	dir := cmp.Or(v.dir, v.home)
	busy := v.starting(a, c)
	_, h := c.Size()
	above := float32(28)
	if a.lay.Regions > 1 {
		above = max(12, h*0.1)
	}
	page.Children(func() {
		ui.Row(c.Key("bar")).Height(56).Padding(4, 8, 4, 8).AlignItems(ui.Center).Shrink(0).Children(func() {
			lead()
			ui.Box(c).Grow(1)
			switch {
			case !up:
			case !a.mayOpen(r.Machine) && a.viewOnly(r.Machine):
				if a.canPreview() {
					a.sessionMenu(c, s, r, false)
				}
			default:
				a.sessionMenu(c, s, r, true)
			}
		})
		ui.Scroll(c.Key("scroll")).Grow(1).Basis(0).Children(func() {
			ui.Row(c).Justify(ui.Center).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MaxWidth(noPanesWidth+2*appui.PhoneMargin).Padding(above, appui.PhoneMargin, 40, appui.PhoneMargin).Children(func() {
					s.Txt(c, r.Session, s.Type.Title, s.Text).LetterSpacing(-0.6).Wrap()
					where := r.Machine
					if dir != "" {
						where += " · " + shortPath(dir)
					}
					s.Txt(c, where, s.Type.RowLine, s.Text2).SingleLine().Ellipsis("...").Margin(4, 0, 0, 0)
					switch {
					case !up:
						s.Txt(c, a.awayWords(r.Machine), s.Type.RowLine, s.Text2).Wrap().Margin(24, 0, 0, 0)
					case !a.mayOpen(r.Machine):
						a.lookOnly(c.Key("look-only"), s, r.Machine, deniedTitle(r.Machine, []string{"open"})+" A pane that opens there shows here.", a.grantOf(r.Machine, "open")).Margin(24, 0, 0, 0)
					case st.known:
						a.startChoices(c, s, r, v, st, folders, dir, busy)
					}
				})
			})
		})
	})
}

func (a *App) awayWords(machine string) string {
	if a.reconnects(machine) {
		return reconnecting + " to " + machine + "."
	}
	return machine + " is not connected. You can open a pane when it connects again."
}

func (a *App) startChoices(c *ui.Context, s *Style, r Route, v *noPanesState, st *starts, folders []string, dir, busy string) {
	arrive := ui.ElementTransition{Duration: 160 * time.Millisecond, Enter: &ui.Motion{}}
	ui.Column(c.Key("choices")).Padding(24, 0, 0, 0).Transition(arrive).Children(func() {
		const pane = "New pane"
		b := ui.ButtonBase(c.Key("new")).Height(52).Radius(26).Gap(8).Center().Background(s.PrimBg).Label(pane).Children(func() {
			if busy == pane {
				ui.Spinner(c).Size(18, 18).TextColor(s.PrimFg)
			} else {
				Icon(c, "plus", 18, s.PrimFg)
			}
			s.Txt(c, pane, s.Type.Button, s.PrimFg).SingleLine()
		})
		s.press(b)
		if b.Clicked() {
			a.startIn(r, v, pane, "new-window", map[string]any{}, "The pane did not open")
		}
		if len(st.agents) > 0 {
			ui.Column(c.Key("agents")).Transition(arrive).Children(func() { a.startAgents(c, s, r, v, st.agents, busy) })
		}
		if len(folders) > 1 || len(folders) == 1 && folders[0] != dir {
			ui.Column(c.Key("folders")).Transition(arrive).Children(func() {
				s.Section(c, "Open in", 0)
				for _, f := range folders {
					if s.folderRow(c, f, f == dir) {
						v.dir = f
						c.Invalidate()
					}
				}
			})
		}
	})
}

func (a *App) startAgents(c *ui.Context, s *Style, r Route, v *noPanesState, agents []readyAgent, busy string) {
	s.Section(c, "Start an agent", 0)
	shown := agents
	if !v.all && len(agents) > startsShown {
		shown = agents[:startsShown]
	}
	ui.Column(c).Gap(8).Children(func() {
		for i := 0; i < len(shown); i += 2 {
			ui.Row(c.Key("agents-" + itoa(i))).Gap(8).AlignItems(ui.Stretch).Children(func() {
				for _, g := range shown[i:min(i+2, len(shown))] {
					if s.agentTile(c, g, busy == g.label()) {
						a.startIn(r, v, g.label(), "start-agent", map[string]any{"agent": g.Command, "no_wait": true}, g.label()+" did not start")
					}
				}
				if i+1 == len(shown) {
					ui.Box(c.Key("fill")).Grow(1).Basis(0)
				}
			})
		}
		if len(shown) < len(agents) {
			if s.Pill(c.Key("all-agents"), "Show all "+itoa(len(agents)), btnGhost, 48).Clicked() {
				v.all = true
				c.Invalidate()
			}
		}
	})
}

func (s *Style) agentTile(c *ui.Context, g readyAgent, busy bool) bool {
	b := ui.ButtonBase(c.Key("start-"+g.Harness)).Grow(1).Basis(0).MinHeight(60).Padding(10, 12).Gap(12).Radius(appui.PhoneSelRadius).
		AlignItems(ui.Center).Background(s.Fill).Label("Start " + g.label())
	if b.Pressed() {
		b.Background(s.Fill2)
	}
	b.Children(func() {
		s.Tile(c, g.Harness, appui.PhoneTile, nil, s.Fill)
		ui.Column(c).Grow(1).Basis(0).Children(func() {
			s.Txt(c, g.label(), fontNav, s.Text).SingleLine().Ellipsis("...")
			if note := g.note(); note != "" {
				s.Txt(c, note, s.Type.Meta, s.Text2).SingleLine().Ellipsis("...")
			}
		})
		if busy {
			ui.Spinner(c).Size(16, 16)
		}
	})
	return b.Clicked()
}

func (s *Style) folderRow(c *ui.Context, dir string, on bool) bool {
	b := ui.ButtonBase(c.Key("in-"+dir)).Height(48).Margin(0, -12).Padding(0, 12).Gap(12).Radius(appui.PopoverRadius).
		AlignItems(ui.Center).Label("Open in " + dir).AccessSelected(on)
	if b.Pressed() {
		b.Background(s.Fill)
	}
	b.Children(func() {
		Icon(c, "folder", 18, s.Text2)
		s.Txt(c, cmp.Or(path.Base(dir), dir), s.Type.RowLine, s.Text).SingleLine().Ellipsis("...").Shrink(0).MaxWidth(200)
		s.Txt(c, shortPath(path.Dir(dir)), s.Type.Meta, s.Text3).SingleLine().Ellipsis("...").Grow(1).Basis(0)
		if on {
			Icon(c, "check", 18, s.Text)
		}
	})
	return b.Clicked()
}
