package main

import (
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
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
