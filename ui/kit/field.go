package kit

import (
	"strings"
	"sync"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
)

var (
	fieldLabel    = ui.DefineSlot("field.label", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	fieldRequired = ui.DefineSlot("field.required", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Danger})
	fieldOptional = ui.DefineSlot("field.optional", ui.Spec{Bg: ui.Fill, Fg: ui.Faint})
	fieldHelp     = ui.DefineSlot("field.help", ui.Spec{Bg: ui.Fill, Fg: ui.Muted})
	fieldError    = ui.DefineSlot("field.error", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Danger})
)

// Field lays out one control of a form: a label, the control, and a help
// text under it. An error takes the place of the help text, with a mark
// in the danger tone. Both wrap to the width of the field and never cut. Field draws no control: Draw returns the rect to
// draw it in.
type Field struct {
	Label string
	// Required marks the label with a star. Optional marks it with the
	// word "optional".
	Required, Optional bool
	// Help is muted text under the control.
	Help string
	// Error replaces Help when it is not empty. For an Input, pass its
	// Message and set its Quiet, so the message draws once.
	Error string
}

// Height is the rows Field uses in w cells around a control of h rows: the
// label, a row for the top lip of the control, the control, a row for its
// bottom lip, and the lines of the error or the help text, at least one.
func (fl Field) Height(w, h int) int {
	var one [1]string
	return 3 + h + max(len(fl.note(w, &one)), 1)
}

type wrapKey struct {
	text string
	w    int
}

var (
	wrapMu    sync.Mutex
	wrapCache = make(map[wrapKey][]string, 32)
)

func wrapCached(s string, w int, one *[1]string) []string {
	if s == "" {
		return nil
	}
	w = max(w, 1)
	if strings.IndexByte(s, '\n') < 0 && ui.Width(s) <= w {
		one[0] = s
		return one[:]
	}
	k := wrapKey{text: s, w: w}
	wrapMu.Lock()
	if lines, ok := wrapCache[k]; ok {
		wrapMu.Unlock()
		return lines
	}
	wrapMu.Unlock()
	lines := cellstr.Wrap(s, w, cellstr.WrapOptions{})
	wrapMu.Lock()
	if len(wrapCache) > 256 {
		clear(wrapCache)
	}
	wrapCache[k] = lines
	wrapMu.Unlock()
	return lines
}

func (fl Field) note(w int, one *[1]string) []string {
	switch {
	case fl.Error != "":
		return wrapCached(fl.Error, w-2, one)
	case fl.Help != "":
		return wrapCached(fl.Help, w, one)
	}
	return nil
}

// Draw draws the label and the help text in r and returns the rect for a
// control of h rows, as wide as r.
func (fl Field) Draw(f *ui.Frame, r cell.Rect, h int) cell.Rect {
	n := f.TextCut(r.X, r.Y, fl.Label, f.Style(fieldLabel, 0), r.W)
	switch {
	case fl.Required:
		f.TextCut(r.X+n+1, r.Y, "*", f.Style(fieldRequired, 0), r.W-n-1)
	case fl.Optional:
		f.TextCut(r.X+n+1, r.Y, "optional", f.Style(fieldOptional, 0), r.W-n-1)
	}
	ctl := cell.Rect{X: r.X, Y: r.Y + 2, W: r.W, H: h}
	y := ctl.Y + h + 1
	var one [1]string
	lines := fl.note(r.W, &one)
	if fl.Error == "" {
		hs := f.Style(fieldHelp, 0)
		for i, s := range lines {
			f.TextCut(r.X, y+i, s, hs, r.W)
		}
		return ctl
	}
	mark := '!'
	if f.Glyph == &ui.NerdGlyphs {
		mark = '\uf06a'
	}
	es := f.Style(fieldError, 0)
	f.Set(r.X, y, mark, es)
	for i, s := range lines {
		f.TextCut(r.X+2, y+i, s, es, r.W-2)
	}
	return ctl
}

// Check validates every input, as enter does on each, and reports whether
// all of them are valid. Each invalid one shows its message and shakes.
func Check(inputs ...*Input) bool {
	ok := true
	for _, in := range inputs {
		if !in.Reject() {
			ok = false
		}
	}
	return ok
}
