package loom

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"tuios.dev/tml"
)

func (s *Surface) put(b *box, bind, key string, v any, change bool) (Result, error) {
	res := Result{View: true}
	if bind != "" {
		ch, err := s.store.SetAt(bind, v)
		if err != nil {
			return res, err
		}
		s.pending = append(s.pending, ch...)
		res.Changed = ch
	} else {
		s.view.Text[key] = viewText(v)
	}
	s.full = true
	if acts := s.actionsOf(b.src, "on-change"); change && len(acts) > 0 {
		r2, err := s.run(b, acts, map[string]any{"value": v})
		res.Changed = append(res.Changed, r2.Changed...)
		res.Effects = append(res.Effects, r2.Effects...)
		return res, err
	}
	return res, nil
}

func viewText(v any) string {
	switch x := v.(type) {
	case []any:
		out := make([]string, len(x))
		for i, e := range x {
			out[i] = tml.Stringify(e)
		}
		return strings.Join(out, "\n")
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return tml.Stringify(v)
}

func (s *Surface) setValue(b *box, w *fieldWidget, v any) (Result, error) {
	return s.put(b, w.vbind, w.vkey, v, true)
}

func arrow(key string) int {
	switch key {
	case "left", "h", "up", "k", "-":
		return -1
	case "right", "l", "down", "j", "+", "=":
		return 1
	}
	return 0
}

func (s *Surface) pickKey(b *box, key string) (Result, bool, error) {
	press := key == "enter" || key == "space" || key == " "
	d := arrow(key)
	switch w := b.w.(type) {
	case *fieldWidget:
		if w.disabled {
			return Result{}, false, nil
		}
		var v any
		switch w.kind {
		case "toggle", "checkbox":
			if press {
				v = !w.on
			}
		case "select", "radio", "toggle-group", "combobox":
			if d != 0 && len(w.options) > 0 {
				i := slices.Index(w.options, w.choice)
				if i < 0 && d < 0 {
					i = len(w.options)
				}
				v = w.options[clampInt(i+d, 0, len(w.options)-1)]
			}
		case "slider", "number":
			if d != 0 {
				v = w.stepped(d * vertical(key))
			}
		case "date":
			if d != 0 {
				day := w.day()
				if day.IsZero() {
					day = s.timeNow()
				}
				if vertical(key) < 0 {
					d *= 7
				}
				v = day.AddDate(0, 0, d).Format(time.DateOnly)
			}
		}
		if v == nil {
			return Result{}, false, nil
		}
		res, err := s.setValue(b, w, v)
		return res, true, err
	case *navWidget:
		switch {
		case w.kind == "pagination" && d != 0:
			page := float64(clampInt(w.at+d, 0, w.n-1) + 1)
			res, err := s.put(b, w.bind, b.base, page, true)
			return res, true, err
		case w.kind == "breadcrumb" && d != 0:
			s.view.Cursor[b.key] = strconv.Itoa(clampInt(w.at+d, 0, w.n-1))
			s.markView(b.key)
			return Result{View: true}, true, nil
		case w.kind == "breadcrumb" && press && w.at < len(w.items):
			res, err := s.run(b, s.actionsOf(b.src, "on-select"), map[string]any{"index": float64(w.at), "item": w.items[w.at], "value": w.items[w.at]})
			return res, true, err
		}
	case *accordionWidget:
		switch {
		case d != 0:
			s.view.Cursor[b.key] = strconv.Itoa(clampInt(w.a.Cursor+d, 0, len(w.a.Items)-1))
			s.markView(b.key)
			return Result{View: true}, true, nil
		case press:
			return s.fold(b, w, w.a.Cursor), true, nil
		}
	}
	return Result{}, false, nil
}

func vertical(key string) int {
	switch key {
	case "up", "k", "down", "j":
		return -1
	}
	return 1
}

func (w *fieldWidget) stepped(d int) float64 {
	st := w.step
	if st <= 0 {
		st = 1
		if w.kind == "slider" && w.hi > w.lo {
			st = (w.hi - w.lo) / 100
		}
	}
	v := w.num + float64(d)*st
	if w.hi > w.lo {
		v = max(w.lo, min(w.hi, v))
	}
	return v
}

func (s *Surface) fold(b *box, w *accordionWidget, i int) Result {
	if i < 0 || i >= len(w.a.Items) {
		return Result{}
	}
	open := !w.a.IsOpen(i)
	if open && !w.a.Multiple {
		for k := range w.a.Items {
			s.view.Fold[b.key+"#"+strconv.Itoa(k)] = false
		}
	}
	s.view.Fold[b.key+"#"+strconv.Itoa(i)] = open
	s.view.Cursor[b.key] = strconv.Itoa(i)
	s.markView(b.key)
	s.relayout = true
	return Result{View: true}
}

func (s *Surface) commitText(b *box, w *fieldWidget) (Result, error) {
	text := strings.TrimSpace(w.value)
	var v any
	switch w.kind {
	case "tags":
		if text == "" || slices.Contains(w.tags, text) || w.most > 0 && len(w.tags) >= w.most {
			return Result{}, nil
		}
		v = tagList(append(w.tags, text))
	case "combobox":
		i := slices.IndexFunc(w.options, func(o string) bool { return strings.Contains(strings.ToLower(o), strings.ToLower(text)) })
		if i < 0 {
			return Result{}, nil
		}
		v = w.options[i]
	}
	res, err := s.setValue(b, w, v)
	w.value, w.caret = "", 0
	s.view.Text[w.key], s.view.Caret[w.key] = "", 0
	return res, err
}

func tagList(tags []string) []any {
	out := make([]any, len(tags))
	for i, t := range tags {
		out[i] = t
	}
	return out
}
