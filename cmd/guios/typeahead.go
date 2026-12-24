package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

var attachDelay time.Duration

const typeaheadMax = 64 << 10

func (a *App) pendingInput(c *ui.Context, id string) {
	box := ui.Box(c.Key("typeahead")).Fill().Focusable().FocusRing(false).Bind(a.paneRef(id))
	box.HandleInput(func(ev ui.InputEvent) bool {
		if a.viewerBlocks(id) {
			return true
		}
		var b []byte
		switch ev.Kind {
		case ui.InputKeyDown:
			if typesText(ev.Mods, ev.Key) {
				return false
			}
			b = keyInput(ev.Mods, ev.Key)
		case ui.InputText:
			b = []byte(ev.Text)
		default:
			return false
		}
		if len(b) == 0 {
			return false
		}
		if a.early == nil {
			a.early = map[string][]byte{}
		}
		if len(a.early[id])+len(b) <= typeaheadMax {
			a.early[id] = append(a.early[id], b...)
		}
		return true
	})
	box.TextCaret(ui.Rect{})
}

func (a *App) flushTypeahead(id string, e *termEntry) {
	b := a.early[id]
	delete(a.early, id)
	switch {
	case len(b) == 0:
	case e.term != nil && e.gate != nil:
		e.gate.sendPast(e.term, b)
	case e.stream != nil:
		go func() {
			if _, err := e.stream.Write(b); err != nil {
				a.update(func() { a.toast(locales.ToastTypeaheadLost(err.Error())) })
			}
		}()
	}
	if s := a.session(a.selected); len(b) > 0 || s != nil && a.focusOf(s) == id {
		a.wantFocus = id
	}
}

func keyInput(mods ui.Modifiers, key ui.Key) []byte {
	if mods&ui.Super != 0 {
		return nil
	}
	plain := map[ui.Key]string{
		ui.KeyEnter: "\r", ui.KeyTab: "\t", ui.KeyBackspace: "\x7f", ui.KeyEscape: "\x1b",
		ui.KeyUp: "\x1b[A", ui.KeyDown: "\x1b[B", ui.KeyRight: "\x1b[C", ui.KeyLeft: "\x1b[D",
		ui.KeyHome: "\x1b[H", ui.KeyEnd: "\x1b[F", ui.KeyDelete: "\x1b[3~", ui.KeyInsert: "\x1b[2~",
		ui.KeyPageUp: "\x1b[5~", ui.KeyPageDown: "\x1b[6~",
	}
	if mods == 0 {
		return []byte(plain[key])
	}
	if mods == ui.Shift && key == ui.KeyTab {
		return []byte("\x1b[Z")
	}
	if k, ok := keyString(mods, key); ok {
		return keyBytes(k)
	}
	return nil
}

func (a *App) keepKeyboard(root ui.Element) {
	findTook := a.find.focused
	a.find.focused = false
	if !a.focused || a.pal.open || a.nav.open || a.go2.open || a.fw.open || a.help.open || a.xp.open || a.sbr.open || a.sb.on || a.prompt != nil || a.picker.open || a.confirm != nil || a.pluginDialogOpen() || a.wtAsk != nil || a.ck.open || a.tk.live() {
		return
	}
	if root.FocusWithin() || findTook {
		a.refocused = ""
		return
	}
	s := a.session(a.selected)
	if s == nil {
		return
	}
	id := a.focusOf(s)
	if e := a.terms[id]; id == "" || a.refocused == id || e == nil || e.term == nil {
		return
	}
	a.refocused = id
	a.defer_(a.focusTerminal)
}
