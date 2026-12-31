package phone

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type stageEdit struct {
	apply func()
	start func(finish func(bool))
}

type edits struct {
	label   string
	pending []stageEdit
	restore func()
	bound   map[string]string
	serial  int
	saved   [][]byte
}

func (st *stage) real(id string) string { return cmp.Or(st.bound[id], id) }

func (st *stage) slot(id string) string {
	for local, real := range st.bound {
		if real == id {
			return local
		}
	}
	return id
}

func provisional(id string) bool { return strings.HasPrefix(id, "opening:") }

func (st *stage) checkpoint() {
	ws, tree, space, save := st.ws, st.tree, st.treeSpace, st.save
	titles, names, label := st.titles, st.names, st.label
	st.restore = func() {
		st.ws, st.tree, st.treeSpace, st.save = ws, tree, space, save
		st.titles, st.names, st.label = titles, names, label
	}
}

func (a *App) edit(st *stage, e stageEdit) {
	a.change(func() {
		st.rev++
		if len(st.pending) == 0 {
			st.checkpoint()
		}
		st.pending = append(st.pending, e)
		e.apply()
	})
	if len(st.pending) == 1 {
		a.dispatch(st)
	}
}

func (a *App) dispatch(st *stage) {
	e := st.pending[0]
	e.start(func(ok bool) {
		st.rev++
		st.restore()
		if ok {
			e.apply()
		}
		st.pending = slices.Delete(st.pending, 0, 1)
		if len(st.pending) > 0 {
			st.checkpoint()
			for _, next := range st.pending {
				next.apply()
			}
			a.dispatch(st)
		} else {
			st.restore = nil
			a.known.rev++
		}
		if st.pull != nil {
			held := st.pull.Grip.Split
			next := layoutSplit(st.tree, held.Leaves())
			switch {
			case next == nil || next.Row != held.Row:
				st.pull = nil
			case next != held:
				st.pulledFrom = next.Ratio
				next.Ratio = held.Ratio
				st.pull.Grip.Split = next
			}
		}
		if !has(st.ws, st.pane) {
			a.choose(st, a.paneIn(st, a.panes(st)))
		}
	})
}

func (a *App) rename(st *stage, t Target, verb string, params map[string]any, fail string, apply func()) {
	a.edit(st, stageEdit{apply: apply, start: func(finish func(bool)) {
		t.Window = st.real(t.Window)
		if t.Window != "" {
			params["window"] = t.Window
		}
		go func() {
			err := errClosed
			if !provisional(t.Window) {
				_, err = a.actOn(t, verb, params)
			}
			a.later(func() { finish(err == nil) })
			if err != nil {
				a.fail(t.Machine, fail, err)
			}
		}()
	}})
}

func (st *stage) setTitle(id, title string) {
	st.titles = maps.Clone(st.titles)
	st.titles[id] = title
	if i := slices.IndexFunc(st.ws, func(w dc.WindowRow) bool { return w.ID == id }); i >= 0 {
		st.ws = slices.Clone(st.ws)
		st.ws[i].DisplayName = title
	}
}

func (st *stage) remove(id string) {
	st.ws = slices.DeleteFunc(slices.Clone(st.ws), func(w dc.WindowRow) bool { return w.ID == id })
	st.tree, st.save = st.tree.Without(id), nil
}

func cloneLayout(t *Tree) *Tree {
	if t == nil {
		return nil
	}
	c := *t
	c.A, c.B = cloneLayout(t.A), cloneLayout(t.B)
	return &c
}

func copyRatios(dst, src *Tree) {
	if dst == nil || src == nil {
		return
	}
	dst.Ratio = src.Ratio
	copyRatios(dst.A, src.A)
	copyRatios(dst.B, src.B)
}

func layoutSplit(tree *Tree, leaves []string) *Tree {
	for _, g := range tree.Grips(arrange.Rect{}) {
		if slices.Equal(g.Split.Leaves(), leaves) {
			return g.Split
		}
	}
	return nil
}

func (a *App) resize(st *stage, split *Tree, ratio float64) {
	save, machine := st.save, st.at.Machine
	leaves := split.Leaves()
	var snapshot *Tree
	a.edit(st, stageEdit{apply: func() {
		st.tree = cloneLayout(st.tree)
		if changed := layoutSplit(st.tree, leaves); changed != nil {
			changed.Ratio = ratio
		}
		snapshot = cloneLayout(st.tree)
	}, start: func(finish func(bool)) {
		tree := snapshot
		go func() {
			err := save(tree)
			a.later(func() { finish(err == nil) })
			if err != nil {
				a.fail(machine, "The size did not change", err)
			}
		}()
	}})
}
