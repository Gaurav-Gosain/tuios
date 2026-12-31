package actions

import (
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

func (sh *Handlers) stepRecentPane(delta int) func() {
	return func() {
		s := sh.d.Store.Active()
		if s == nil {
			return
		}
		if len(sh.focusHist) < 2 {
			sh.cyclePane(delta)()
			return
		}
		n := len(sh.focusHist)
		pos := sh.focusPos
		for range n {
			pos = (pos + delta + n) % n
			cand := sh.focusHist[pos]
			if slices.Contains(s.Panes.Peek(), cand) && cand != s.Focus.Peek() {
				sh.focusPos = pos
				sh.d.Store.ShowPane(s.ID, cand)
				return
			}
		}
		sh.cyclePane(delta)()
	}
}

func (sh *Handlers) renameFocusedPane() {
	s := sh.d.Store.Active()
	if s == nil {
		return
	}
	focus := s.Focus.Peek()
	if focus == "" {
		return
	}
	old := ""
	if p := sh.d.Store.Pane(focus); p != nil {
		old = p.Title.Peek()
	}
	sh.d.Ask(dialog.Ask{
		Title:       "Rename window",
		Subtitle:    s.Name.Peek(),
		Action:      "Rename",
		Value:       old,
		Placeholder: old,
		RunText: func(name string) {
			name = strings.TrimSpace(name)
			if name == "" || name == old {
				return
			}
			sh.d.Store.Verb(s.ID, "set-window", map[string]any{"window": focus, "name": name}, sh.after("Rename window"))
		},
	})
}

func (sh *Handlers) openProjectFolder() {
	curDir := proto.Home()
	if s := sh.cur(); s != nil {
		sd := s.Data.Peek()
		if d := sd.WorkDir(); d != "" {
			curDir = d
		}
	}
	sh.d.Ask(dialog.Ask{
		Icon:        dialog.IconPlus,
		Title:       TitleOf("project.open"),
		Detail:      "Choose a folder to open a session there.",
		Action:      "Open",
		Value:       curDir,
		Placeholder: curDir,
		PickFolder:  true,
		RunText: func(dir string) {
			dir = strings.TrimSpace(dir)
			if dir == "" {
				return
			}
			sh.d.Store.CreateSession(proto.CreateParams{Dir: dir}, sh.after(TitleOf("project.open")))
		},
	})
}

func (sh *Handlers) moveSessionSpace() {
	s := sh.cur()
	if s == nil {
		return
	}
	cur := s.Project.Peek()
	sh.d.Ask(dialog.Ask{
		Title:       "Move the session to a project",
		Subtitle:    s.Name.Peek(),
		Detail:      "Type the name of the project.",
		Action:      "Move",
		Value:       cur,
		Placeholder: "project",
		RunText: func(proj string) {
			proj = strings.TrimSpace(proj)
			if proj == "" || proj == cur {
				return
			}
			sh.d.Store.MoveSessionProject(s.ID, proj, sh.after("Move session"))
		},
	})
}

func (sh *Handlers) renameSessionSpace() {
	s := sh.cur()
	if s == nil {
		return
	}
	cur := s.Project.Peek()
	if cur == "" {
		sh.d.Notify(locales.SpaceRenameNone())
		return
	}
	sh.d.Ask(dialog.Ask{
		Title:       "Rename project",
		Subtitle:    cur,
		Action:      "Rename",
		Value:       cur,
		Placeholder: cur,
		RunText: func(name string) {
			name = strings.TrimSpace(name)
			if name == "" || name == cur {
				return
			}
			sh.d.Store.RenameProject(cur, name, sh.after("Rename project"))
		},
	})
}

func (sh *Handlers) chooseSessionAccent() {
	s := sh.cur()
	if s == nil {
		return
	}
	cur := s.Accent.Peek()
	sh.d.Ask(dialog.Ask{
		Title:       locales.AccentSessionLabel(),
		Subtitle:    s.Name.Peek(),
		Detail:      "Choose one of: " + strings.Join(settings.Accents, ", ") + ", or leave blank to clear.",
		Action:      "Apply",
		Value:       cur,
		Placeholder: "violet",
		Swatches:    settings.Accents,
		RunText: func(val string) {
			sh.d.Store.SetSessionAccent(s.ID, strings.TrimSpace(val))
		},
	})
}

func (sh *Handlers) choosePaneAccent() {
	s := sh.d.Store.Active()
	if s == nil {
		return
	}
	focus := s.Focus.Peek()
	if focus == "" {
		return
	}
	sh.d.Ask(dialog.Ask{
		Title:       "Choose a color for the window",
		Subtitle:    s.Name.Peek(),
		Detail:      "Choose one of: " + strings.Join(settings.Accents, ", ") + ", or leave blank to clear.",
		Action:      "Apply",
		Placeholder: "violet",
		Swatches:    settings.Accents,
		RunText: func(val string) {
			if sh.d.SetPaneAccent != nil {
				sh.d.SetPaneAccent(focus, strings.TrimSpace(val))
			}
		},
	})
}

func (sh *Handlers) stackWithNeighbor() {
	s := sh.d.Store.Active()
	if s == nil {
		return
	}
	f := s.Focus.Peek()
	if f == "" {
		return
	}
	target := ""
	if l := s.Layout.Peek(); l != nil {
		for _, dir := range []string{"right", "down", "left", "up"} {
			if n := l.Neighbor(f, dir); n != "" && n != f {
				target = n
				break
			}
		}
	}
	if target == "" {
		for _, id := range s.Panes.Peek() {
			if id != f {
				target = id
				break
			}
		}
	}
	if target == "" {
		sh.d.Notify(locales.StackNoOther())
		return
	}
	sh.d.Store.Arrange(proto.ArrangeParams{Session: s.ID, Op: "stack", Pane: f, Target: target})
}

func (sh *Handlers) stepStack(delta int) func() {
	return func() {
		s := sh.d.Store.Active()
		if s == nil {
			return
		}
		f := s.Focus.Peek()
		if f == "" {
			return
		}
		d := s.Data.Peek()
		var stackID string
		for _, p := range d.Panes {
			if p.ID == f {
				stackID = p.Stack
				break
			}
		}
		if stackID == "" {
			sh.d.Notify(locales.StackNotIn())
			return
		}
		var members []string
		panes := slices.Concat(d.Panes, d.Stacked)
		slices.SortStableFunc(panes, func(x, y proto.Pane) int { return x.StackIndex - y.StackIndex })
		for _, p := range panes {
			if p.Stack == stackID {
				members = append(members, p.ID)
			}
		}
		if len(members) < 2 {
			return
		}
		at := max(slices.Index(members, f), 0)
		next := members[(at+delta+len(members))%len(members)]
		sh.d.Store.Arrange(proto.ArrangeParams{Session: s.ID, Op: "stack.open", Pane: next})
	}
}
