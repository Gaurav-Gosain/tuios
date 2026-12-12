package tmlview

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"tuios.dev/loom"
	"tuios.dev/tml"
)

type form struct {
	n    *tml.Node
	ptr  string
	vars map[string]any
}

func (r *draw) actions(n *tml.Node, attr string) []tml.Action {
	src := n.AttrString(attr)
	if src == "" {
		return nil
	}
	acts, ok := r.v.acts[src]
	if !ok {
		acts, _ = tml.ParseActions(src)
		r.v.acts[src] = acts
	}
	return acts
}

func scope(vars map[string]any, extra map[string]any) map[string]any {
	env := make(map[string]any, len(vars)+len(extra))
	maps.Copy(env, vars)
	maps.Copy(env, extra)
	return env
}

func (r *draw) run(acts []tml.Action, ptr string, vars map[string]any, event map[string]any) {
	if len(acts) == 0 {
		return
	}
	extra := map[string]any{}
	if event != nil {
		extra["event"] = event
	}
	res, err := loom.RunActions(r.v.doc, r.v.store, r.v.lv, ptr, acts, &tml.Env{Vars: scope(vars, extra)})
	if err != nil {
		r.v.o.Toast(err.Error())
	}
	r.v.result(res)
}

func fieldKey(n *tml.Node, ptr string) string {
	if id := n.ID(); id != "" {
		return id
	}
	return ptr
}

func (r *draw) fieldValue(n *tml.Node, ptr string, vars map[string]any) any {
	if p := n.AttrString("bind"); p != "" {
		if pp, err := tml.PathPointer(p); err == nil {
			if x := r.v.store.Get(pp); x != nil {
				return x
			}
		}
	} else if t, ok := r.v.lv.Text[fieldKey(n, ptr)]; ok {
		return t
	}
	x, _ := r.value(n, "value", vars)
	return x
}

func (r *draw) setField(n *tml.Node, ptr string, vars map[string]any, value any) {
	res := loom.Result{View: true}
	if p := n.AttrString("bind"); p != "" {
		ch, err := r.v.store.Set(p, value)
		if err != nil {
			r.v.o.Toast(err.Error())
			return
		}
		res.Changed = ch
	} else {
		r.v.lv.Text[fieldKey(n, ptr)] = tml.Stringify(value)
	}
	if acts := r.actions(n, "on-change"); len(acts) > 0 {
		r2, err := loom.RunActions(r.v.doc, r.v.store, r.v.lv, ptr, acts, &tml.Env{Vars: scope(vars, map[string]any{"event": map[string]any{"value": value}})})
		if err != nil {
			r.v.o.Toast(err.Error())
		}
		res.Changed = append(res.Changed, r2.Changed...)
		res.Effects = append(res.Effects, r2.Effects...)
	}
	r.v.result(res)
}

func (r *draw) submit(f *form) {
	if f == nil {
		return
	}
	values := map[string]any{}
	missing := false
	var walk func(n *tml.Node, ptr string)
	walk = func(n *tml.Node, ptr string) {
		for i, ch := range n.Children {
			if ch.IsText() {
				continue
			}
			cp := ptr + "/children/" + strconv.Itoa(i)
			if name := ch.AttrString("name"); name != "" {
				x := r.fieldValue(ch, cp, f.vars)
				if str, ok := x.(string); ok && (ch.Type == "toggle" || ch.Type == "checkbox") {
					x = str == "true"
				}
				values[name] = x
				if r.truthy(ch, "required", f.vars) && ch.AttrString("required") != "" && (x == nil || tml.Stringify(x) == "") {
					missing = true
				}
			}
			walk(ch, cp)
		}
	}
	walk(f.n, f.ptr)
	if missing {
		r.v.o.Toast("Fill in every required field.")
		return
	}
	r.run(r.actions(f.n, "on-submit"), f.ptr, scope(f.vars, map[string]any{"form": values}), map[string]any{"value": values})
}

func (r *draw) textOf(n *tml.Node, vars map[string]any) string {
	var b strings.Builder
	for _, sp := range r.inline(n, vars, s.Of()) {
		b.WriteString(sp.Text)
	}
	return strings.TrimSpace(b.String())
}

func fieldLabel(text string) {
	ui.Text(text).Style(s.FontSize(fsSmall), s.TextColor(theme.Text3))
}

func button(text string, primary, disabled bool, fn func()) {
	b := ui.Row().Style(s.Height(26), s.Padding(0, 10), s.Radius(7), s.Align(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer),
		s.Background(func() s.Color {
			switch {
			case disabled:
				return theme.Fill()
			case primary:
				return theme.Accent()
			}
			return theme.Fill2()
		}))
	b.Label(text).Role(ui.RoleButton).Disabled(disabled).OnClick(func() {
		if !disabled {
			fn()
		}
	}).Children(func() {
		ui.Text(text).Style(s.FontSize(fsBody), s.FontWeight(s.Medium), s.SingleLine(true), s.TextColor(func() s.Color {
			switch {
			case disabled:
				return theme.Text4()
			case primary:
				return theme.Base()
			}
			return theme.Text()
		}))
	})
}

func changed[T comparable](sig *ui.Signal[T], fn func(T)) {
	start := sig.Peek()
	ui.Watch(sig.Get, func(x, _ T) {
		if x != start {
			start = x
			fn(x)
		}
	})
}

func (r *draw) input(n *tml.Node, ptr string, vars map[string]any) {
	disabled := false
	if x, ok := r.value(n, "disabled", vars); ok {
		disabled = tml.Truthy(x)
	}
	text := r.str(n, "label", vars)
	switch n.Type {
	case "form":
		was := r.form
		r.form = &form{n: n, ptr: ptr, vars: vars}
		ui.Column().Style(s.Gap(cellH/2), s.Width(s.Fill)).Children(func() { r.children(n, ptr, vars) })
		r.form = was
	case "button":
		submit := n.AttrString("submit") == "true"
		primary := n.AttrString("kind") == "primary" || submit
		f := r.form
		ui.Row().Children(func() {
			button(r.textOf(n, vars), primary, disabled, func() {
				if submit {
					r.submit(f)
					return
				}
				r.run(r.actions(n, "on-press"), ptr, vars, nil)
			})
		})
	case "checkbox", "toggle":
		cur := r.fieldValue(n, ptr, vars)
		on := tml.Truthy(cur)
		if str, ok := cur.(string); ok {
			on = str == "true"
		}
		sig := ui.NewSignal(on)
		var e ui.Element
		if n.Type == "toggle" {
			e = ui.Switch(sig, text)
		} else {
			e = ui.Checkbox(sig, text)
		}
		e.Disabled(disabled)
		changed(sig, func(x bool) { r.setField(n, ptr, vars, x) })
	case "input", "textarea":
		key := fieldKey(n, ptr)
		cur := tml.Stringify(r.fieldValue(n, ptr, vars))
		sig := r.v.text[key]
		if sig == nil {
			sig = ui.NewSignal(cur)
			r.v.text[key] = sig
		} else if r.v.focusKey != key {
			sig.Set(cur)
		}
		f := r.form
		ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
			if text != "" {
				fieldLabel(text)
			}
			field := s.Of(s.FontSize(fsBody), s.Padding(6, 8), s.Radius(7), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line),
				s.Width(s.Fill), s.TextColor(theme.Text))
			var e ui.Element
			if n.Type == "textarea" {
				ta := ui.TextAreaBase(sig)
				e = ta.Element.Style(field, s.MinHeight(float32(r.num(n, "rows", vars, 3))*cellH))
			} else {
				ti := ui.TextInputBase(sig).OnSubmit(func() {
					if f != nil {
						r.submit(f)
					}
				})
				e = ti.Element.Style(field)
			}
			e.Label(cmpOr(text, r.str(n, "placeholder", vars), key)).Disabled(disabled).OnFocus(func(on bool) {
				switch {
				case on:
					r.v.focusKey = key
				case r.v.focusKey == key:
					r.v.focusKey = ""
				}
			})
			if r.v.focusKey == key {
				e.AutoFocus()
			}
		})
		changed(sig, func(x string) {
			if !disabled {
				r.setField(n, ptr, vars, x)
			}
		})
	case "select":
		ids, labels := options(r.data(n, "options", vars))
		cur := tml.Stringify(r.fieldValue(n, ptr, vars))
		sel := ui.NewSignal(max(slices.Index(ids, cur), 0))
		ui.Column().Style(s.Gap(4)).Children(func() {
			if text != "" {
				fieldLabel(text)
			}
			if len(ids) > 0 {
				ui.Row().Children(func() { ui.Segmented(sel, labels...).Disabled(disabled) })
			}
		})
		changed(sel, func(i int) {
			if i < len(ids) {
				r.setField(n, ptr, vars, ids[i])
			}
		})
	case "slider":
		lo, hi := r.num(n, "min", vars, 0), r.num(n, "max", vars, 100)
		cur := r.num(n, "value", vars, lo)
		if f, ok := r.fieldValue(n, ptr, vars).(float64); ok {
			cur = f
		}
		step := r.num(n, "step", vars, 0)
		val := ui.NewSignal(cur)
		ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				ui.Text(text).Style(s.FontSize(fsSmall), s.TextColor(theme.Text3), s.Grow(1))
				ui.Text(func() string { return strconv.FormatFloat(val.Get(), 'f', -1, 64) }).Style(s.FontSize(fsSmall), s.TextColor(theme.Text4), s.FontFeatures("tnum"))
			})
			ui.Slider(val, lo, hi).Label(cmpOr(text, "Value")).Disabled(disabled)
		})
		changed(val, func(x float64) {
			if step > 0 {
				x = lo + float64(int((x-lo)/step+0.5))*step
			}
			r.setField(n, ptr, vars, x)
		})
	}
}

func cmpOr(vals ...string) string {
	for _, x := range vals {
		if x != "" {
			return x
		}
	}
	return ""
}

func options(opts []any) (ids, labels []string) {
	for _, o := range opts {
		switch x := o.(type) {
		case map[string]any:
			id := tml.Stringify(x["value"])
			l := tml.Stringify(x["label"])
			if l == "" {
				l = id
			}
			ids, labels = append(ids, id), append(labels, l)
		default:
			str := tml.Stringify(x)
			ids, labels = append(ids, str), append(labels, str)
		}
	}
	return ids, labels
}

func (v *View) result(res loom.Result) {
	if len(res.Changed) > 0 {
		v.bump()
	}
	if v.o.ReadOnly {
		return
	}
	ops := stateOps(v.store.State(), res.Changed)
	var events, actions []map[string]any
	closing, hasValue := false, false
	var value any
	for _, e := range res.Effects {
		switch e.Action {
		case "emit":
			events = append(events, map[string]any{"name": e.Name, "value": e.Value})
		case "close":
			if !closing {
				closing, value, hasValue = true, e.Value, e.HasValue
			}
		case "copy":
			v.c.Clipboard().SetText(tml.Stringify(e.Value))
		case "pane":
			params, _ := e.Value.(map[string]any)
			if e.Name == "send-text" || e.Name == "new-window" {
				key := askKey(e.Name, params)
				if !v.confirmed[key] {
					v.ask.Set(&ask{verb: e.Name, params: params, key: key})
					continue
				}
			}
			actions = append(actions, map[string]any{"verb": e.Name, "params": params})
		}
	}
	if len(actions) > perPress {
		v.o.Toast("One press can run at most " + strconv.Itoa(perPress) + " pane actions. guios ran none.")
		actions = nil
	}
	if len(ops) == 0 && len(events) == 0 && len(actions) == 0 && !closing {
		return
	}
	p := map[string]any{"surface": v.o.Surface}
	if len(ops) > 0 {
		p["ops"] = ops
	}
	if len(events) > 0 {
		p["events"] = events
	}
	if len(actions) > 0 {
		p["actions"] = actions
	}
	if closing {
		p["close"] = true
		if hasValue {
			raw, err := jsonx.Marshal(value)
			if err != nil {
				raw = []byte("null")
			}
			p["value"] = json.RawMessage(raw)
		}
	}
	v.send(p)
}

func (v *View) send(p map[string]any) {
	verbs, c := v.o.Verbs, v.c
	go func() {
		nonce, err := verbs.HumanNonce()
		if err == nil {
			p["human_nonce"] = nonce
			_, err = verbs.Verb("tml-input", p, true)
		}
		if err != nil {
			c.Post(func() { v.o.Toast(err.Error()) })
		}
	}()
}

func askKey(verb string, params map[string]any) string {
	b, _ := jsonx.Marshal(params)
	return verb + " " + string(b)
}

func (v *View) askBar() {
	a := v.ask.Peek()
	if a == nil {
		return
	}
	ui.Column().Style(s.Gap(8), s.Padding(10, 12), s.Radius(8), s.Width(s.Fill), s.Background(func() s.Color { return theme.Need().Alpha(0.14) })).Children(func() {
		ui.Text(askText(a)).Style(s.FontSize(fsBody), s.TextColor(theme.Text))
		ui.Row().Style(s.Gap(8)).Children(func() {
			button("Allow", true, false, func() {
				v.confirmed[a.key] = true
				v.ask.Set(nil)
				v.send(map[string]any{"surface": v.o.Surface, "actions": []map[string]any{{"verb": a.verb, "params": a.params}}})
			})
			button("Do not run", false, false, func() {
				v.ask.Set(nil)
			})
		})
	})
}

func askText(a *ask) string {
	switch a.verb {
	case "send-text":
		return "The surface wants to type " + strconv.Quote(tml.Stringify(a.params["text"])) + " in its pane."
	case "new-window":
		var words []string
		if cmd, ok := a.params["command"].([]any); ok {
			for _, w := range cmd {
				str := tml.Stringify(w)
				if strings.ContainsAny(str, " \"'") {
					str = strconv.Quote(str)
				}
				words = append(words, str)
			}
		}
		if len(words) == 0 {
			return "The surface wants to open a shell in a new pane."
		}
		return "The surface wants to run " + strings.Join(words, " ") + " in a new pane."
	}
	return "The surface wants to run " + a.verb + "."
}

func stateOps(state map[string]any, changed []string) []tml.Op {
	var ops []tml.Op
	var done []string
	for _, p := range changed {
		if p == "" || slices.ContainsFunc(done, func(d string) bool { return p == d || strings.HasPrefix(p, d+"/") }) {
			continue
		}
		done = append(done, p)
		val, ok := lookup(state, p)
		if !ok {
			ops = append(ops, tml.Op{Op: "remove", Path: p})
			continue
		}
		raw, err := jsonx.Marshal(val)
		if err != nil {
			continue
		}
		op := "add"
		if i := strings.LastIndex(p, "/"); i > 0 {
			if parent, ok := lookup(state, p[:i]); ok {
				if _, inArray := parent.([]any); inArray {
					op = "replace"
				}
			}
		}
		ops = append(ops, tml.Op{Op: op, Path: p, Value: raw})
	}
	return ops
}

func lookup(state map[string]any, ptr string) (any, bool) {
	var cur any = state
	for seg := range strings.SplitSeq(strings.TrimPrefix(ptr, "/"), "/") {
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		switch x := cur.(type) {
		case map[string]any:
			y, ok := x[seg]
			if !ok {
				return nil, false
			}
			cur = y
		case []any:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= len(x) {
				return nil, false
			}
			cur = x[i]
		default:
			return nil, false
		}
	}
	return cur, true
}
