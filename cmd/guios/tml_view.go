package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/markdown"
	"tuios.dev/loom"
	"tuios.dev/tml"
)

type tmlView struct {
	surface   string
	doc       *tml.Node
	store     *tml.Store
	view      *loom.View
	version   uint64
	title     string
	loading   bool
	err       string
	tmpl      map[string]*tml.Template
	expr      map[string]*tml.Expr
	acts      map[string][]tml.Action
	text      map[string]*string
	ask       *tmlAsk
	confirmed map[string]bool
	toasts    map[string]time.Time
	maps      map[string]tmlMap
	medias    map[string]*tmlMedia
	scale     float32
	readOnly  bool
}

const (
	tmlCellW = fsCode * 0.6
	tmlCellH = fsCode * 1.5
)

func (a *App) tmlFor(surface string) *tmlView {
	if a.tmls == nil {
		a.tmls = map[string]*tmlView{}
	}
	v := a.tmls[surface]
	if v == nil {
		v = &tmlView{surface: surface, view: loom.NewView(), tmpl: map[string]*tml.Template{}}
		a.tmls[surface] = v
		a.fetchTML(v)
	}
	return v
}

func (a *App) fetchTML(v *tmlView) {
	cl := a.cockpitClient()
	if cl == nil || v.loading {
		return
	}
	v.loading = true
	go func() {
		var out struct {
			Doc     json.RawMessage `json:"doc"`
			State   map[string]any  `json:"state"`
			Version uint64          `json:"version"`
			Title   string          `json:"title"`
		}
		err := cl.VerbInto("tml-get", map[string]any{"surface": v.surface}, false, &out)
		var doc *tml.Node
		var store *tml.Store
		if err == nil {
			doc, err = tml.ParseJSON(out.Doc, nil)
		}
		if err == nil {
			store, err = tml.NewStore(out.State, nil)
		}
		a.update(func() {
			v.loading = false
			if err != nil {
				v.err = err.Error()
				return
			}
			v.err, v.doc, v.store, v.version, v.title = "", doc, store, out.Version, out.Title
			v.tmpl, v.expr = map[string]*tml.Template{}, nil
		})
	}()
}

func (a *App) tmlEvent(ev *proto.DaemonEvent) {
	if ev == nil || ev.TML == nil {
		return
	}
	ch := ev.TML
	v := a.tmls[ch.Surface]
	if v == nil {
		return
	}
	if ch.Closed {
		delete(a.tmls, ch.Surface)
		return
	}
	if v.store != nil && len(ch.Ops) > 0 && ch.Version == v.version+1 {
		ops, err := tml.DecodePatch(ch.Ops, nil)
		if err == nil {
			if _, err = v.store.Apply(ops); err == nil {
				v.version = ch.Version
				return
			}
		}
	}
	if ch.Version != v.version {
		a.fetchTML(v)
	}
}

func (a *App) paneTML(c *ui.Context, pal *palette, p *proto.Pane) {
	a.drawTML(c, pal, a.tmlFor(p.Surface), "pane")
}

func (a *App) drawTML(c *ui.Context, pal *palette, v *tmlView, placement string) {
	body := ui.Scroll(c.Key("tml")).Grow(1).MinHeight(0).Padding(10, 14, 14, 14)
	switch {
	case v.doc == nil && v.err != "":
		body.Children(func() {
			ui.Text(c, v.err).FontSize(fsSmall).TextColor(pal.dangerText)
		})
		return
	case v.doc == nil:
		body.Children(func() { ui.Spinner(c) })
		return
	}
	cols := float64(body.Bounds().W / tmlCellW)
	r := &tmlDraw{a: a, c: c, pal: pal, v: v, mono: a.termFamily()}
	r.vars = map[string]any{
		"state": v.store.State(),
		"view":  map[string]any{"width": cols, "height": float64(body.Bounds().H / tmlCellH), "band": tmlBand(cols), "placement": placement},
	}
	body.Children(func() {
		ui.Column(c).Gap(tmlCellH / 2).AlignItems(ui.Stretch).Children(func() {
			if v.ask != nil {
				r.a.tmlAskBar(c, pal, v)
			}
			r.children(v.doc, "", r.vars)
		})
	})
}

func tmlBand(cols float64) string {
	switch {
	case cols < 72:
		return "narrow"
	case cols < 120:
		return "medium"
	}
	return "wide"
}

type tmlDraw struct {
	a    *App
	c    *ui.Context
	pal  *palette
	v    *tmlView
	mono string
	vars map[string]any
	form *tmlForm
}

func (r *tmlDraw) template(s string) *tml.Template {
	t, ok := r.v.tmpl[s]
	if !ok {
		t, _ = tml.ParseTemplate(s)
		r.v.tmpl[s] = t
	}
	return t
}

func (r *tmlDraw) value(n *tml.Node, attr string, vars map[string]any) (any, bool) {
	v, ok := n.Attr(attr)
	if !ok {
		return nil, false
	}
	switch v.Kind {
	case tml.KindBool:
		return v.Bool, true
	case tml.KindNumber:
		f, _ := v.Float()
		return f, true
	case tml.KindArray, tml.KindObject:
		d, err := v.Decode()
		return tml.SanitizeValue(d), err == nil
	}
	t := r.template(v.Str)
	if t == nil {
		return v.Str, true
	}
	out, err := t.Eval(&tml.Env{Vars: vars})
	if err != nil {
		return nil, true
	}
	return out, true
}

func (r *tmlDraw) str(n *tml.Node, attr string, vars map[string]any) string {
	v, ok := r.value(n, attr, vars)
	if !ok || v == nil {
		return ""
	}
	return tml.Stringify(v)
}

func (r *tmlDraw) num(n *tml.Node, attr string, vars map[string]any, def float64) float64 {
	v, ok := r.value(n, attr, vars)
	if !ok {
		return def
	}
	switch x := v.(type) {
	case float64:
		return x
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f
		}
	}
	return def
}

func (r *tmlDraw) truthy(n *tml.Node, attr string, vars map[string]any) bool {
	v, ok := r.value(n, attr, vars)
	if !ok {
		return true
	}
	return tml.Truthy(v)
}

func (r *tmlDraw) children(n *tml.Node, ptr string, vars map[string]any) {
	for i, ch := range n.Children {
		if ch.IsText() || ch.Type == "state" {
			continue
		}
		cp := ptr + "/children/" + strconv.Itoa(i)
		if _, ok := ch.Attr("each"); !ok {
			r.node(ch, cp, vars)
			continue
		}
		arr := r.data(ch, "each", vars)
		alias := ch.AttrString("as")
		if alias == "" {
			alias = "item"
		}
		for j, el := range arr {
			scope := make(map[string]any, len(vars)+2)
			for k, x := range vars {
				scope[k] = x
			}
			scope[alias], scope["index"] = el, float64(j)
			r.node(ch, cp+"#"+strconv.Itoa(j), scope)
		}
	}
}

func (r *tmlDraw) node(n *tml.Node, ptr string, vars map[string]any) {
	if !r.truthy(n, "if", vars) {
		return
	}
	c, pal := r.c, r.pal
	gap := float32(r.num(n, "gap", vars, 0)) * tmlCellW
	switch n.Type {
	case "col", "stack":
		align := ui.Stretch
		if a := n.AttrString("align"); a != "" {
			align = tmlAlign(a)
		}
		r.box(ui.Column(c.Key(ptr)).Gap(gap*tmlCellH/tmlCellW).AlignItems(align), n, vars).Children(func() {
			r.children(n, ptr, vars)
		})
	case "row":
		r.box(ui.Row(c.Key(ptr)).Gap(gap).AlignItems(tmlAlign(n.AttrString("align"))), n, vars).Children(func() {
			r.children(n, ptr, vars)
		})
	case "grid":
		cols := int(r.num(n, "cols", vars, 2))
		r.box(ui.Grid(c.Key(ptr)).Columns(max(cols, 1)).Gap(gap), n, vars).Children(func() {
			r.children(n, ptr, vars)
		})
	case "scroll":
		r.box(ui.Scroll(c.Key(ptr)).MinHeight(0), n, vars).Children(func() {
			ui.Column(c).Children(func() { r.children(n, ptr, vars) })
		})
	case "spacer":
		ui.Spacer(c)
	case "card":
		r.box(ui.Column(c.Key(ptr)).Gap(tmlCellH/2).Padding(10, 12).Radius(rControl).Background(ckCodeBg(pal)), n, vars).Children(func() {
			if t := r.str(n, "title", vars); t != "" {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, t).FontSize(fsBody).FontWeight(wSemibold).TextColor(r.role(n.AttrString("role"), pal.text)).Grow(1).MinWidth(0)
					if m := r.str(n, "meta", vars); m != "" {
						ui.Text(c, m).FontSize(fsSmall).TextColor(pal.textFaint)
					}
				})
			}
			r.children(n, ptr, vars)
		})
	case "text":
		ui.RichText(c, r.inline(n, vars, ui.Span{Color: r.role(n.AttrString("role"), pal.text)})...).FontSize(fsBody)
	case "heading":
		size := float32(fsBody + 4)
		if r.num(n, "level", vars, 1) > 1 {
			size = fsBody + 1
		}
		ui.RichText(c, r.inline(n, vars, ui.Span{Color: r.role(n.AttrString("role"), pal.text), Weight: wSemibold})...).FontSize(size)
	case "code":
		ui.Text(c, strings.TrimRight(r.raw(n, vars), "\n")).Font(r.mono).FontSize(fsCode).LineHeight(1.5).TextColor(pal.text).
			Padding(8, 10).Radius(rControl).Background(ckCodeBg(pal))
	case "markdown":
		blocks, _ := markdown.Parse(r.raw(n, vars))
		ui.Column(c.Key(ptr)).Children(func() { r.a.markdownView(c, pal, blocks, r.mono) })
	case "badge":
		col := r.role(n.AttrString("role"), pal.accent)
		ui.Row(c).Children(func() {
			ui.RichText(c, r.inline(n, vars, ui.Span{Color: col})...).FontSize(fsSmall).FontWeight(wMedium).
				Padding(2, 8).Radius(99).Background(col.Alpha(0.16))
		})
	case "status":
		st, unread := tmlStatus(r.str(n, "state", vars))
		label := r.str(n, "label", vars)
		if label == "" {
			label = strings.ReplaceAll(r.str(n, "state", vars), "_", " ")
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			statusIconP(c, pal, st, unread, -1, 12)
			ui.Text(c, label).FontSize(fsBody).TextColor(pal.text)
		})
	case "progress":
		frac := min(max(r.num(n, "value", vars, 0), 0), 1)
		col := r.role(n.AttrString("role"), pal.accent)
		ui.Column(c.Key(ptr)).Gap(4).AlignItems(ui.Stretch).Children(func() {
			if l := r.str(n, "label", vars); l != "" {
				ui.Text(c, l).FontSize(fsSmall).TextColor(pal.textMuted)
			}
			ui.Box(c).Height(6).Radius(3).Background(pal.control).Clip().Children(func() {
				ui.Box(c).Height(6).Radius(3).Background(col).WidthPercent(float32(frac * 100))
			})
		})
	case "spinner":
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c)
			if l := r.str(n, "label", vars); l != "" {
				ui.Text(c, l).FontSize(fsBody).TextColor(pal.textMuted)
			}
		})
	case "stat":
		col := r.role(n.AttrString("role"), pal.text)
		ui.Column(c.Key(ptr)).Gap(2).Children(func() {
			ui.Text(c, r.str(n, "value", vars)).FontSize(fsBody + 8).FontWeight(wSemibold).TextColor(col).FontFeatures("tnum")
			ui.Row(c).Gap(6).Children(func() {
				ui.Text(c, r.str(n, "label", vars)).FontSize(fsSmall).TextColor(pal.textMuted)
				if d := r.str(n, "delta", vars); d != "" {
					ui.Text(c, d).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum")
				}
			})
		})
	case "kv":
		keyW := float32(0)
		for _, it := range n.Children {
			if it.Type == "item" {
				keyW = max(keyW, float32(len([]rune(r.str(it, "k", vars)))))
			}
		}
		ui.Column(c.Key(ptr)).Gap(4).AlignItems(ui.Stretch).Children(func() {
			for i, it := range n.Children {
				if it.Type != "item" {
					continue
				}
				ui.Row(c.Key(i)).Gap(tmlCellW * 2).AlignItems(ui.Start).Children(func() {
					ui.Text(c, r.str(it, "k", vars)).FontSize(fsBody).TextColor(pal.textMuted).Width(keyW * fsBody * 0.62).Shrink(0)
					ui.Text(c, r.str(it, "v", vars)).FontSize(fsBody).TextColor(r.role(it.AttrString("role"), pal.text)).Grow(1).MinWidth(0)
				})
			}
		})
	case "form", "button", "checkbox", "toggle", "input", "textarea", "select", "slider":
		r.input(n, ptr, vars)
	case "list", "table", "tree", "tabs", "modal", "toast", "split":
		r.dataNode(n, ptr, vars)
	case "bar", "line", "area", "sparkline", "gauge", "histogram", "heatmap", "map", "pie":
		r.chart(n, ptr, vars)
	case "image":
		r.image(n, ptr, vars)
	case "mermaid":
		r.mermaid(n, ptr, vars)
	default:
		ui.Text(c.Key(ptr), locales.TmlNotDrawn(n.Type)).FontSize(fsSmall).TextColor(pal.textFaint)
	}
}

func (r *tmlDraw) box(e ui.Element, n *tml.Node, vars map[string]any) ui.Element {
	if pad := n.AttrString("pad"); pad != "" {
		f := strings.Fields(pad)
		px := func(i int, cell float32) float32 {
			v, _ := strconv.ParseFloat(f[i], 64)
			return float32(v) * cell
		}
		switch len(f) {
		case 1:
			e = e.Padding(px(0, tmlCellH/2), px(0, tmlCellW))
		case 2:
			e = e.Padding(px(0, tmlCellH/2), px(1, tmlCellW))
		case 4:
			e = e.Padding(px(0, tmlCellH/2), px(1, tmlCellW), px(2, tmlCellH/2), px(3, tmlCellW))
		}
	}
	size := func(s string, cell float32, set func(float32) ui.Element) {
		switch {
		case s == "":
		case s == "fill" || strings.HasPrefix(s, "fill:"):
			e = e.Grow(1)
		case strings.HasSuffix(s, "%"):
			e = e.Grow(1)
		default:
			if v, err := strconv.ParseFloat(s, 64); err == nil {
				e = set(float32(v) * cell)
			}
		}
	}
	size(r.str(n, "w", vars), tmlCellW, func(v float32) ui.Element { return e.Width(v).Shrink(0) })
	size(r.str(n, "h", vars), tmlCellH, func(v float32) ui.Element { return e.Height(v).Shrink(0) })
	if g := r.num(n, "grow", vars, 0); g > 0 {
		e = e.Grow(float32(g))
	}
	return e
}

func (r *tmlDraw) raw(n *tml.Node, _ map[string]any) string {
	var b strings.Builder
	for _, ch := range n.Children {
		if ch.IsText() {
			b.WriteString(ch.Text)
		}
	}
	return b.String()
}

func (r *tmlDraw) data(n *tml.Node, attr string, vars map[string]any) []any {
	v, ok := n.Attr(attr)
	if !ok {
		return nil
	}
	if v.Kind == tml.KindArray {
		d, err := v.Decode()
		if err != nil {
			return nil
		}
		arr, _ := tml.SanitizeValue(d).([]any)
		return arr
	}
	if v.Kind != tml.KindString {
		return nil
	}
	src := strings.TrimSpace(v.Str)
	e, ok := r.v.expr[src]
	if !ok {
		e, _ = tml.ParseExpr(strings.TrimSuffix(strings.TrimPrefix(src, "{"), "}"))
		if r.v.expr == nil {
			r.v.expr = map[string]*tml.Expr{}
		}
		r.v.expr[src] = e
	}
	if e == nil {
		return nil
	}
	out, err := e.Eval(&tml.Env{Vars: vars})
	if err != nil {
		return nil
	}
	arr, _ := out.([]any)
	return arr
}

func (r *tmlDraw) render(s string, vars map[string]any) string {
	if !strings.Contains(s, "{") {
		return s
	}
	if t := r.template(s); t != nil {
		return t.Render(&tml.Env{Vars: vars})
	}
	return s
}

func (r *tmlDraw) inline(n *tml.Node, vars map[string]any, base ui.Span) []ui.Span {
	var out []ui.Span
	var walk func(n *tml.Node, st ui.Span)
	walk = func(n *tml.Node, st ui.Span) {
		for _, ch := range n.Children {
			if ch.IsText() {
				sp := st
				sp.Text = r.render(ch.Text, vars)
				if sp.Text != "" {
					out = append(out, sp)
				}
				continue
			}
			s := st
			switch ch.Type {
			case "b":
				s.Weight = wSemibold
			case "i":
				s.Italic = true
			case "u":
				s.Underline = true
			case "s":
				s.Strikethrough = true
			case "c":
				s.Color = r.role(ch.AttrString("role"), st.Color)
			case "kbd", "code":
				s.Font, s.Background, s.Radius = r.mono, r.pal.kbd, 3
			case "a":
				s.Color, s.Underline = r.pal.accentText, true
			}
			walk(ch, s)
		}
	}
	walk(n, base)
	if len(out) == 0 {
		out = append(out, ui.Span{Text: " ", Color: base.Color})
	}
	return out
}

func (r *tmlDraw) role(name string, def ui.Color) ui.Color {
	pal := r.pal
	switch name {
	case "fg":
		return pal.text
	case "dim":
		return pal.textMuted
	case "mute":
		return pal.textFaint
	case "accent", "accent-bright", "info", "series1":
		return pal.accent
	case "series5":
		return pal.accent.Mix(pal.danger, 0.5)
	case "series6":
		return pal.done.Mix(pal.accent, 0.5)
	case "success", "series2":
		return pal.done
	case "warning", "attention", "busy", "series3":
		return pal.attention
	case "error", "series4":
		return pal.danger
	case "edge":
		return pal.divider
	}
	return def
}

func tmlAlign(s string) ui.Align {
	switch s {
	case "center":
		return ui.Center
	case "end":
		return ui.End
	case "stretch":
		return ui.Stretch
	}
	return ui.Start
}

func tmlStatus(s string) (proto.Status, bool) {
	switch s {
	case "working":
		return proto.Working, false
	case "needs_input":
		return proto.Waiting, false
	case "done":
		return proto.Idle, true
	case "errored":
		return proto.Failed, false
	}
	return proto.Idle, false
}
