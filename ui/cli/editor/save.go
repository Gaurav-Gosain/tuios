package editor

import (
	"errors"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// SaveError is an error of Options.Save that the person can do something
// about. The editor shows a button for each fix.
type SaveError struct {
	Words string
	Fixes []Fix
}

func (s *SaveError) Error() string { return s.Words }

// Fix is one way out of a SaveError. Do saves src and returns a line for the
// person. When it returns a document, the editor opens it as one more change,
// so undo gives the old page back.
type Fix struct {
	Name string
	Do   func(title string, src []byte) (open []byte, said string, err error)
}

func (e *Editor) saveFailed(err error) {
	e.saved, e.fixes = false, nil
	var s *SaveError
	if errors.As(err, &s) {
		e.fixes = s.Fixes
	}
	e.trouble = plainError(err)
	e.fail(err)
}

func (e *Editor) mend(i int) {
	if i >= len(e.fixes) || e.doc == nil {
		return
	}
	open, said, err := e.fixes[i].Do(e.title(), e.doc.Source())
	if err != nil {
		e.saveFailed(err)
		return
	}
	if open != nil {
		if err := e.doc.Rewrite(open); err != nil {
			e.fail(plainSentence("The other version is not a page that Toffee can show."))
			return
		}
		e.sel = ""
		e.refresh()
	}
	e.saved, e.fixes, e.trouble = true, nil, ""
	e.note, e.bad = said, false
}

// Leave ends what the person is doing and saves it.
func (e *Editor) Leave() {
	e.dropWish()
	if e.typing != nil {
		e.endTyping(e.typing.bad == "")
	}
	e.closeSide()
}

// Saved reports whether the last change is saved.
func (e *Editor) Saved() bool { return e.saved || e.doc == nil || e.opt.Save == nil }

// Trouble says why the last change is not saved.
func (e *Editor) Trouble() string { return e.trouble }

// Rescue tries each way to save the last change that the host gave, until one
// works.
func (e *Editor) Rescue() bool {
	for i := 0; !e.Saved() && i < len(e.fixes); i++ {
		if open, _, err := e.fixes[i].Do(e.title(), e.doc.Source()); err == nil && open == nil {
			e.saved = true
		}
	}
	return e.Saved()
}

func (e *Editor) drawTrouble() bool {
	if e.Saved() || len(e.fixes) == 0 || e.typing != nil {
		return false
	}
	p, h, g := &e.p, e.p.h, e.geo
	x, end := g.pad+2, g.w-g.pad
	for i := len(e.fixes) - 1; i >= 0; i-- {
		name := e.fixes[i].Name
		if i == 0 && g.w >= 100 {
			name += "  Ctrl+S"
		}
		w := ui.Width(name) + 4
		if end-w < x+20 {
			continue
		}
		end -= w
		bg, fg := token.Mix(h.bg, h.dim, 0.5), h.ink
		if i == 0 {
			bg, fg = h.green, h.on
		}
		p.pill(end, g.hint, " "+name+" ", bg, fg)
		e.hit(cell.Rect{X: end, Y: g.hint, W: w, H: 1}, "mend", -1, func() { e.mend(i) })
		end--
	}
	words := e.trouble
	if e.note != "" {
		words = e.note
	}
	p.text(x, g.hint, cut(words, end-x-1), h.coral, true)
	return true
}
