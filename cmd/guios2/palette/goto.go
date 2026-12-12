package palette

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Kinds of row in the goto picker, in the order it shows them.
const (
	GotoAgent = iota
	GotoSession
	GotoWorkspace
	GotoPane
)

// GotoWidth is the width of the goto picker, in DIPs.
const GotoWidth = 680

var sigils = map[byte]int{'@': GotoAgent, '#': GotoSession, '!': GotoWorkspace}

// GotoDeps is what the goto picker runs besides the store.
type GotoDeps struct {
	// RenameSession and RenameWorkspace ask for a new name.
	RenameSession   func(id string)
	RenameWorkspace func(session string, n int)
	// NewSession makes a session with the name.
	NewSession func(name string)
}

// NewGoto returns the goto picker: one search over the agents, the
// sessions, their workspaces and their panes. "@", "#" and "!" keep only
// the agents, the sessions or the workspaces.
func NewGoto(st *store.Store, cfg func() *config.UserConfig, d GotoDeps) *Palette {
	p := newPicker(st, nil, cfg)
	p.spec = spec{
		width: GotoWidth, label: locales.GotoLabel, hint: locales.GotoPlaceholder, none: locales.GotoNone,
		groups: []func() string{locales.GotoAgents, locales.GotoSessions, locales.GotoWorkspaces, locales.GotoPanes},
		counts: true,
		filter: gotoFilter,
		items:  func() []*Item { return gotoItems(st, d) },
		make: func(q string) (string, bool) {
			kind, only, rest := gotoFilter(q)
			return rest, only && kind == GotoSession && rest != "" && d.NewSession != nil
		},
		makeRun: func(name string) { d.NewSession(name) },
		foot:    gotoFoot,
		keys:    p.gotoKey,
	}
	return p
}

func gotoFilter(q string) (int, bool, string) {
	q = strings.TrimSpace(q)
	if q != "" {
		if k, ok := sigils[q[0]]; ok {
			return k, true, strings.TrimSpace(q[1:])
		}
	}
	return 0, false, q
}

func gotoFoot(it *Item) [][2]string {
	out := [][2]string{{"↵", locales.GotoHintGo()}, {"@ # !", locales.GotoHintFilter()}}
	if it != nil && it.rename != nil {
		out = append(out, [2]string{actions.Chord("ctrl+r"), locales.GotoHintRename()})
	}
	if it != nil && it.close != nil {
		out = append(out, [2]string{actions.Chord("ctrl+d"), locales.GotoHintClose()})
	}
	return out
}

func (p *Palette) gotoKey(ev ui.KeyEvent, it *Item) bool {
	if ev.Mods != ui.Ctrl || it == nil {
		return false
	}
	switch ev.Key {
	case ui.KeyR:
		if it.rename != nil {
			p.Open.Set(false)
			it.rename()
		}
		return true
	case ui.KeyD:
		if it.close == nil {
			return true
		}
		if p.Closing.Peek() != it.Key {
			p.Closing.Set(it.Key)
			return true
		}
		p.Closing.Set("")
		it.close()
		return true
	}
	return false
}

// IsAgent tells whether a pane runs a coding agent.
func IsAgent(p *proto.Pane) bool {
	switch p.AgentState {
	case "", "none", "unknown":
		return p.Agent != ""
	}
	return true
}

func urgency(st proto.Status) int {
	switch st {
	case proto.Waiting:
		return 0
	case proto.Failed:
		return 1
	case proto.Working:
		return 2
	}
	return 3
}

func stateWord(st proto.Status) (string, func() s.Color) {
	switch st {
	case proto.Waiting:
		return locales.StatusNeedsYou(), theme.Need
	case proto.Failed:
		return locales.StatusFailed(), theme.Err
	case proto.Working:
		return locales.StatusWorking(), theme.Text3
	}
	return "", nil
}

func gotoItems(st *store.Store, d GotoDeps) []*Item {
	var agents, sessions, workspaces, panes []*Item
	sel := st.Selected.Peek()
	for _, id := range st.Sessions.Peek() {
		ss := st.Session(id)
		if ss == nil {
			continue
		}
		data := ss.Data.Peek()
		name, here, shown := ss.Name.Peek(), id == sel, ss.Workspace.Peek()
		sessions = append(sessions, &Item{Key: "s:" + id, Kind: GotoSession, Title: name, Detail: ss.Project.Peek(),
			Trail: locales.GotoPaneCount(len(data.Panes) + len(data.Others)), Current: here, Status: ss.Status.Peek(),
			run:    func() { st.Select(id) },
			rename: renamer(d.RenameSession, id),
			close:  func() { st.CloseSession(id) }})
		wss := ss.Workspaces.Peek()
		for _, w := range wss {
			title := locales.PaletteWorkspace(strconv.Itoa(w.N))
			if w.Name != "" {
				title = w.Name
			}
			n := w.N
			it := &Item{Key: "w:" + id + ":" + strconv.Itoa(n), Kind: GotoWorkspace, Title: title, Detail: name,
				Trail: locales.GotoPaneCount(w.Panes), Current: here && n == shown, Status: w.Status,
				run: func() {
					st.Select(id)
					st.ShowWorkspace(id, n)
				}}
			if d.RenameWorkspace != nil {
				it.rename = func() { d.RenameWorkspace(id, n) }
			}
			workspaces = append(workspaces, it)
		}
		focus := ss.Focus.Peek()
		add := func(pn *proto.Pane, ws int) {
			if pn.Surface != "" {
				return
			}
			parts := []string{name}
			if len(wss) > 1 {
				parts = append(parts, locales.PaletteWorkspace(strconv.Itoa(ws)))
			}
			title := pn.PaneName()
			if dir := shortDir(pn.WorkDir()); dir != "" && dir != name && dir != title {
				parts = append(parts, dir)
			}
			pid := pn.ID
			it := &Item{Key: "p:" + pid, Kind: GotoPane, Title: title, Detail: strings.Join(parts, " · "),
				Current: here && pid == focus, Status: pn.Status, words: pn.Agent,
				run: func() {
					st.Select(id)
					if ws != shown {
						st.ShowWorkspace(id, ws)
					}
					st.FocusPane(id, pid)
				}}
			if IsAgent(pn) {
				it.Kind = GotoAgent
				it.Trail, it.TrailColor = stateWord(pn.Status)
				agents = append(agents, it)
				return
			}
			panes = append(panes, it)
		}
		for i := range data.Panes {
			add(&data.Panes[i], shown)
		}
		for i := range data.Others {
			add(&data.Others[i], data.Others[i].Workspace)
		}
	}
	slices.SortStableFunc(agents, func(a, b *Item) int { return cmp.Compare(urgency(a.Status), urgency(b.Status)) })
	slices.SortStableFunc(workspaces, func(a, b *Item) int {
		return cmp.Compare(b2i(!strings.HasPrefix(a.Key, "w:"+sel+":")), b2i(!strings.HasPrefix(b.Key, "w:"+sel+":")))
	})
	return slices.Concat(agents, sessions, workspaces, panes)
}

func renamer(fn func(string), id string) func() {
	if fn == nil {
		return nil
	}
	return func() { fn(id) }
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func shortDir(dir string) string {
	if dir == "" {
		return ""
	}
	if home := proto.Home(); home != "" {
		if dir == home {
			return "~"
		}
		if rest, ok := strings.CutPrefix(dir, home+"/"); ok {
			return "~/" + rest
		}
	}
	return dir
}
