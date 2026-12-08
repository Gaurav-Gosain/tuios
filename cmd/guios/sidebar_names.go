package main

import (
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

func (a *App) sessionLabels() map[string]string {
	if a.sbSeen == nil {
		a.sbSeen = map[[2]string]int{}
	}
	clear(a.sbSeen)
	out := a.sbLabels
	clear(out)
	for i := range a.st.Sessions {
		s := &a.st.Sessions[i]
		if s.Name != "" {
			continue
		}
		name := s.DisplayName(a.set.SessionName)
		key := [2]string{a.hostOf(s.ID).name, name}
		a.sbSeen[key]++
		if n := a.sbSeen[key]; n > 1 {
			if out == nil {
				out = map[string]string{}
			}
			out[s.ID] = strconv.Itoa(n)
		}
	}
	return out
}

func (a *App) railName(s *proto.Session) string {
	return s.DisplayName(a.set.SessionName)
}

func (a *App) railLabel(s *proto.Session) string {
	if m := a.railMark(s); m != "" {
		return a.railName(s) + " · " + m
	}
	return a.railName(s)
}

func (a *App) railTitle(s *proto.Session, nested bool) string {
	if k := s.Checkout; nested && k != nil && k.Branch != "" {
		return k.Branch
	}
	return a.railName(s)
}

func (a *App) railLetter(s *proto.Session) string {
	if s.Name == "" || a.hostOf(s.ID).remote() {
		return ""
	}
	return a.ck.letters[s.Name]
}

func (a *App) railMark(s *proto.Session) string {
	return a.sbLabels[s.ID]
}

func (a *App) sessionMarked(s *proto.Session) bool {
	if s.Status != proto.Idle || s.Unread || s.Progress >= 0 {
		return true
	}
	for i := range s.Panes {
		if s.Panes[i].Agent != "" || s.Panes[i].Status != proto.Idle {
			return true
		}
	}
	return len(a.sessionAgents(s, a.sbNeeds)) > 0
}

func (a *App) sessionLines(s *proto.Session, g *proto.GitInfo, nested bool) (verb, line2 string, msg bool, line3 string) {
	if g != nil {
		line3 = gitShort(g)
	} else if d := a.hostOf(s.ID).shortDir(s.WorkDir()); d != a.railName(s) {
		line3 = d
	}
	if k := s.Checkout; k != nil && k.Locked {
		lock := locales.RailLocked()
		if k.LockStale {
			lock = locales.RailStaleLock()
		}
		line3 = strings.TrimSuffix(lock+" · "+line3, " · ")
	}
	if s.Message != "" && !nested {
		m := strings.Join(strings.Fields(s.Message), " ")
		if v, _, _ := strings.Cut(m, " "); strings.EqualFold(v, "approve") || strings.EqualFold(v, "allow") {
			if tool, target, ok := ckAsk(m); ok {
				return locales.CockpitAllowTool(tool), ckShortTarget(tool, target, s.WorkDir()), true, line3
			}
		}
		return "", m, true, line3
	}
	var parts []string
	if nested {
		parts = append(parts, a.railName(s))
	}
	if f := s.FocusPane(); f != nil && !nested {
		switch {
		case f.Agent != "":
			parts = append(parts, harnessName(f.Agent))
		case f.Process != "":
			parts = append(parts, f.Process)
		case f.Shell != "":
			parts = append(parts, f.Shell)
		}
	}
	if n := len(s.Panes) + len(s.Others); n > 1 {
		parts = append(parts, locales.SidebarPanes(n))
	}
	return "", strings.Join(parts, " · "), false, line3
}
