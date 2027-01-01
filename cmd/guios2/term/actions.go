package term

import (
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

var copyNative = map[string]string{
	config.ActionCopyModeExit:         "q",
	config.ActionCopyModeWordForward:  "w",
	config.ActionCopyModeWordBackward: "b",
}

// Actions has r run the pane actions: copy mode (the leader and [), hints
// (the leader and F), the copy mode search, the find bar, and pasting a
// paste buffer or the clipboard's image. Each runs on the pane the action
// names, or on focused() when it names none. Copy mode keys also map
// through r.
func (ps *Panes) Actions(r *keys.Router, focused func() string) {
	ps.Hooks.Translate = func(k string) (string, bool) { return r.ViewKey(config.TableCopyMode, k, copyNative) }
	on := func(fn func(p *Pane)) func(keys.Action) {
		return func(a keys.Action) {
			id := a.Pane
			if id == "" {
				id = focused()
			}
			if p := ps.m[id]; p != nil {
				fn(p)
			}
		}
	}
	copyOn := func(kind string) func(keys.Action) { return on(func(p *Pane) { p.Copy(kind) }) }
	r.Handle(copyOn(CopyMode), "prefix_selection", "gui_copy_mode")
	r.Handle(func(a keys.Action) {
		id := a.Pane
		if id == "" {
			id = focused()
		}
		entered := false
		for pid, p := range ps.m {
			if p != nil && (pid == id || ps.Multifocused(pid)) {
				p.Copy(CopyMode)
				entered = true
			}
		}
		if !entered {
			if p := ps.m[id]; p != nil {
				p.Copy(CopyMode)
			}
		}
	}, "multi_copy_mode")
	r.Handle(copyOn(CopyHints), config.ActionHints)
	r.Handle(copyOn(CopyHintsAll), "hints_all_panes")
	r.Handle(copyOn(CopyPaths), "open_path_here")
	r.Handle(copyOn(CopySearch), config.ActionCopyModeSearchForward)
	r.Handle(copyOn(CopySearchBack), config.ActionCopyModeSearchBackward)
	r.Handle(on((*Pane).Scrollback), "prefix_scrollback")
	r.Handle(on((*Pane).Find), "gui_find")
	r.Handle(on(func(p *Pane) { p.FindStep(false) }), "gui_find_next")
	r.Handle(on(func(p *Pane) { p.FindStep(true) }), "gui_find_prev")
	r.Handle(on(func(p *Pane) {
		if !p.PasteImage() {
			p.notify(locales.KeysNoImage())
		}
	}), "paste_image")
	r.Handle(on(func(p *Pane) {
		if ps.Hooks.PasteBuffer != nil {
			ps.Hooks.PasteBuffer(p.ID)
		}
	}), "paste_buffer")
}
