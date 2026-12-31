package loom

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

type fieldWidget struct {
	kind, label, value, placeholder string
	options, tags                   []string
	pick                            func(ui.Event) ui.Action
	on, disabled, row               bool
	num, lo, hi, step               float64
	decimals, rows, most            int
	unit                            string
	key, bind, vkey, vbind          string
	caret                           int
	choice                          string
	snug                            bool
	number                          *kit.NumberInput
}

const (
	fieldLabelW = 14
	minField    = 24
)

func (s *Surface) buildField(b *box, vars map[string]any) widget {
	n := b.src
	w := &fieldWidget{kind: n.Type, label: s.str(n, "label", vars), placeholder: s.str(n, "placeholder", vars),
		disabled: s.flag(n, "disabled", vars, false), rows: s.count(n, "rows", vars, 3, 1, 100)}
	w.vkey, w.vbind = b.base, b.scope.place(n.AttrString("bind"))
	w.key, w.bind = w.vkey, w.vbind
	if w.kind == "tags" || w.kind == "combobox" {
		w.key, w.bind = w.vkey+"#typed", ""
	}
	v := s.fieldValue(n, w.vkey, w.vbind, vars)
	switch n.Type {
	case "toggle", "checkbox":
		w.snug = s.app() && b.parent != nil && b.parent.kind == "row"
		if str, ok := v.(string); ok {
			w.on = str == "true"
		} else {
			w.on = tml.Truthy(v)
		}
		return w
	case "slider", "number":
		def := 100.0
		if n.Type == "number" {
			def = 0
		}
		w.lo, w.hi = s.num(n, "min", vars, 0), s.num(n, "max", vars, def)
		w.step = s.num(n, "step", vars, 0)
		w.decimals = s.count(n, "decimals", vars, 0, 0, 6)
		w.unit = s.str(n, "unit", vars)
		w.num = numberOf(v, w.lo)
		return w
	case "tags":
		w.most = s.count(n, "max", vars, 0, 0, 100)
		switch t := v.(type) {
		case string:
			w.tags = strings.FieldsFunc(t, func(r rune) bool { return r == '\n' })
		case []any:
			for _, x := range t {
				w.tags = append(w.tags, tml.Stringify(x))
			}
		}
		if v == nil {
			for _, x := range s.data(n, "value", vars) {
				w.tags = append(w.tags, tml.Stringify(x))
			}
		}
	case "select", "radio", "toggle-group", "combobox":
		for _, o := range s.data(n, "options", vars) {
			w.options = append(w.options, tml.Stringify(o))
		}
		w.row = n.AttrString("dir") == "row"
		if v != nil {
			w.choice = tml.Stringify(v)
		} else if (n.Type == "select" || n.Type == "toggle-group") && len(w.options) > 0 {
			w.choice = w.options[0]
		}
		if n.Type != "combobox" {
			return w
		}
	case "date":
		if v != nil {
			w.choice = tml.Stringify(v)
		}
		return w
	default:
		if v != nil {
			w.value = tml.Stringify(v)
		}
	}
	if w.key != w.vkey {
		w.value = s.view.Text[w.key]
	}
	w.caret = utf8.RuneCountInString(w.value)
	if c, ok := s.view.Caret[w.key]; ok {
		w.caret = clampInt(c, 0, w.caret)
	}
	return w
}

func (s *Surface) fieldValue(n *tml.Node, key, bind string, vars map[string]any) any {
	var v any
	if bind != "" {
		v = s.store.Get(bind)
	} else if t, ok := s.view.Text[key]; ok {
		v = t
	}
	if v == nil && n.Type != "tags" {
		v, _ = s.value(n, "value", vars)
	}
	return v
}

func numberOf(v any, def float64) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return f
		}
	}
	return def
}

func (w *fieldWidget) well() bool {
	switch w.kind {
	case "input", "textarea", "select", "number", "combobox", "tags", "toggle-group":
		return true
	}
	return false
}

func (w *fieldWidget) labelW(maxW int) int {
	if w.label == "" || w.kind == "checkbox" {
		return 0
	}
	if w.snug {
		return min(width(w.label)+2, maxW)
	}
	return min(fieldLabelW, maxW/2)
}

func (w *fieldWidget) labelLines(maxW int) []line {
	return wrap([]span{{text: w.label}}, max(maxW-2, 1), wrapWord)
}

func (w *fieldWidget) pickAt(x, y int) (string, bool) {
	if w.pick == nil {
		return "", false
	}
	action := w.pick(ui.Click(x, y))
	return action.Text, action.Kind == ui.Change
}

func (w *fieldWidget) radio() *kit.RadioGroup {
	g := &kit.RadioGroup{Value: slices.Index(w.options, w.choice), Disabled: w.disabled, Row: w.row}
	for _, o := range w.options {
		g.Options = append(g.Options, kit.RadioOption{Label: o})
	}
	return g
}

func (w *fieldWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	switch {
	case w.snug:
		return min(width(w.label)+7, maxW), 1
	case w.kind == "checkbox":
		return maxW, len(w.labelLines(maxW))
	case w.kind == "textarea":
		return maxW, w.rows + 2
	case w.kind == "radio":
		return maxW, max(w.radio().Height(maxW-w.labelW(maxW)), 1)
	case w.kind == "date":
		return min(maxW, w.labelW(maxW)+kit.CalendarWidth), kit.CalendarHeight
	case w.well():
		return maxW, 3
	}
	return maxW, 1
}

func (w *fieldWidget) day() time.Time {
	t, err := time.Parse(time.DateOnly, w.choice)
	if err != nil {
		return time.Time{}
	}
	return t
}

func (w *fieldWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	g, _ := s.kitGround(b)
	f, prev, ok := c.kit(r, g, 0)
	if !ok {
		return
	}
	defer f.Restore(prev)
	focused := !w.disabled && s.focused() == b
	var st token.State
	if w.disabled {
		st = token.Disabled
	}
	if focused {
		st |= token.Focused
	}
	if !w.disabled && s.hovered(b) {
		st |= token.Hover
	}
	x, y := r.Min.X, r.Min.Y
	if focused && s.view.Focus == b.key && (w.kind == "checkbox" || w.kind == "toggle") {
		bg := f.Buf.Tab.StyleOf(f.Style(ui.TextSelection, token.Selected|token.Focused)).Bg
		defer func() {
			for i := x; i < min(x+max(width(w.label), 2)+2, r.Max.X); i++ {
				at := f.Buf.At(i, r.Min.Y)
				look := f.Buf.Tab.StyleOf(at.Style)
				look.Bg = bg
				at.Style = f.Buf.Tab.Style(look)
				f.Buf.Set(i, r.Min.Y, at)
			}
		}()
	}
	if w.kind == "checkbox" {
		for i, l := range w.labelLines(r.Dx()) {
			text := ""
			if len(l) > 0 {
				text = l[0].text
			}
			if i == 0 {
				kit.Checkbox(f, x, y, text, w.on, st)
				continue
			}
			f.Text(x+2, y+i, text, f.Style(ui.TextInk, st), r.Dx()-2)
		}
		return
	}
	if w.well() {
		y++
	}
	if lw := w.labelW(r.Dx()); lw > 0 {
		label := ui.TextMuted
		if focused {
			label = ui.TextTone
		}
		f.TextCut(x, y, w.label, f.Style(label, 0), lw-1)
		x += lw
	}
	cr := cell.Rect{X: x, Y: y, W: r.Max.X - x, H: 1}
	if w.well() {
		cr.X, cr.W = cr.X+1, cr.W-2
	}
	caret := len(string([]rune(w.value)[:clampInt(w.caret, 0, utf8.RuneCountInString(w.value))]))
	switch w.kind {
	case "input":
		in := kit.Input{Placeholder: w.placeholder, Disabled: w.disabled}
		in.SetValue(strings.ReplaceAll(w.value, "\n", " "))
		in.SetCaret(caret)
		in.Draw(f, cr, st)
	case "textarea":
		ta := kit.Textarea{Placeholder: w.placeholder, Disabled: w.disabled}
		ta.SetValue(w.value)
		ta.SetCaret(caret)
		cr.H = w.rows
		ta.Draw(f, cr, st)
	case "select":
		sel := kit.Select{Options: w.options, Value: slices.Index(w.options, w.choice), Disabled: w.disabled, Focused: focused}
		sel.Draw(f, cr)
	case "combobox":
		if focused && w.value != "" {
			in := kit.Input{Disabled: w.disabled}
			in.SetValue(w.value)
			in.SetCaret(caret)
			in.Draw(f, cr, st)
			return
		}
		cb := kit.Combobox{Options: w.options, Value: slices.Index(w.options, w.choice), Placeholder: w.placeholder, Disabled: w.disabled, Focused: focused}
		cb.Draw(f, cr)
	case "tags":
		ti := kit.TagInput{Tags: w.tags, Placeholder: w.placeholder, Max: w.most, Disabled: w.disabled, Focused: focused}
		ti.SetDraft(w.value, caret)
		ti.Draw(f, cr)
	case "toggle":
		label := "off"
		if w.on {
			label = "on"
		}
		kit.Switch(f, cr.X, cr.Y, label, w.on, st)
	case "slider":
		if math.IsNaN(w.num) || math.IsInf(w.num, 0) {
			w.num = w.lo
		}
		sl := kit.Slider{Min: w.lo, Max: w.hi, Step: w.step, Value: w.num, Format: plot.Compact, Disabled: w.disabled, Focused: focused}
		sl.Draw(f, cr)
	case "number":
		nb := kit.NumberInput{Value: w.num, Min: w.lo, Max: w.hi, Step: w.step, Decimals: w.decimals, Unit: w.unit, Disabled: w.disabled, Focused: focused}
		cr.W = min(cr.W, nb.Width())
		nb.Draw(f, cr)
		w.number = &nb
	case "radio":
		rg := w.radio()
		rg.Focused = focused
		cr.H = r.Max.Y - y
		rg.Draw(f, cr)
		w.pick = rg.Update
	case "toggle-group":
		tg := kit.ToggleGroup{Value: max(slices.Index(w.options, w.choice), 0), Disabled: w.disabled, Focused: focused}
		for _, o := range w.options {
			tg.Items = append(tg.Items, kit.ToggleItem{Label: o})
		}
		cr.W = min(cr.W, tg.Width())
		tg.Draw(f, cr)
		w.pick = tg.Update
	case "date":
		cal := kit.Calendar{Value: w.day(), Focused: focused}
		cr.H = kit.CalendarHeight
		cal.Draw(f, cr)
	}
}
