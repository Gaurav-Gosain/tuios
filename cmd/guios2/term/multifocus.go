package term

import (
	"maps"

	"github.com/Gaurav-Gosain/mygo/v2/transfer"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
)

// Multifocused tells whether the pane id is in the multifocus set: the
// panes of a session that all take what is typed in the one with the
// focus.
func (ps *Panes) Multifocused(id string) bool {
	_, ok := ps.multi.Get()[id]
	return ok
}

// ToggleMultifocus puts the pane id of session in the multifocus set, or
// takes it out.
func (ps *Panes) ToggleMultifocus(session, id string) {
	m := maps.Clone(ps.multi.Peek())
	if _, ok := m[id]; ok {
		delete(m, id)
		ps.multi.Set(m)
		ps.notify(locales.MultifocusRemoved())
		return
	}
	if m == nil {
		m = map[string]string{}
	}
	m[id] = session
	ps.multi.Set(m)
	ps.notify(locales.MultifocusCount(members(m, session)))
}

// MultifocusAll puts the panes ids of session in the multifocus set. When
// all of them are in it already, it takes them out.
func (ps *Panes) MultifocusAll(session string, ids []string) {
	if len(ids) == 0 {
		return
	}
	m := maps.Clone(ps.multi.Peek())
	all := true
	for _, id := range ids {
		_, in := m[id]
		all = all && in
	}
	if all {
		for _, id := range ids {
			delete(m, id)
		}
		ps.multi.Set(m)
		ps.notify(locales.MultifocusCleared())
		return
	}
	if m == nil {
		m = map[string]string{}
	}
	for _, id := range ids {
		m[id] = session
	}
	ps.multi.Set(m)
	ps.notify(locales.MultifocusCount(members(m, session)))
}

// ClearMultifocus empties the multifocus set.
func (ps *Panes) ClearMultifocus() {
	ps.multi.Set(nil)
	ps.notify(locales.MultifocusCleared())
}

func members(m map[string]string, session string) int {
	n := 0
	for _, s := range m {
		if s == session {
			n++
		}
	}
	return n
}

func (ps *Panes) notify(text string) {
	if ps.Hooks.Notify != nil {
		ps.Hooks.Notify(text)
	}
}

func (ps *Panes) peers(id string) []*Pane {
	m := ps.multi.Peek()
	session, ok := m[id]
	if !ok || len(m) < 2 {
		return nil
	}
	var out []*Pane
	for pid, s := range m {
		if p := ps.m[pid]; pid != id && s == session && p != nil && p.term.Peek() != nil {
			out = append(out, p)
		}
	}
	return out
}

func (ps *Panes) mirrorKey(id string, mods ui.Modifiers, key ui.Key) {
	if keys.TypesText(mods, key) {
		return
	}
	peers := ps.peers(id)
	if len(peers) == 0 {
		return
	}
	b := keys.Input(mods, key)
	if len(b) == 0 {
		return
	}
	for _, p := range peers {
		p.term.Peek().Send(b)
	}
}

func (ps *Panes) mirrorText(id, text string) {
	if text == "" {
		return
	}
	for _, p := range ps.peers(id) {
		p.term.Peek().Send([]byte(text))
	}
}

func (ps *Panes) mirrorPaste(id string, d transfer.Data) {
	peers := ps.peers(id)
	if len(peers) == 0 {
		return
	}
	text, _ := d.Read(transfer.Text)
	if len(text) == 0 {
		return
	}
	for _, p := range peers {
		p.term.Peek().Paste(string(text))
	}
}
