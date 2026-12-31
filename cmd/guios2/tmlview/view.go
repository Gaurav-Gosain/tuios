// Package tmlview shows a TML surface in guios2: the layout, text and
// input nodes of a document over its state, kept in step with the daemon.
package tmlview

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"tuios.dev/plot"
	"tuios.dev/tml"
)

// Verbs calls daemon verbs, as *client.Client does.
type Verbs interface {
	VerbInto(name string, params map[string]any, human bool, out any) error
	Verb(name string, params map[string]any, human bool) (json.RawMessage, error)
	HumanNonce() (string, error)
}

// Options tell a View which surface it shows.
type Options struct {
	Verbs   Verbs
	Surface string
	// Placement is where the surface shows, for the view.placement value
	// of its templates: "pane" by default.
	Placement string
	// Mono is the font of code.
	Mono string
	// ReadOnly shows the surface and sends nothing back.
	ReadOnly bool
	// Toast shows a short message.
	Toast func(text string)
}

const (
	fsSmall  = 12
	fsBody   = 13
	fsCode   = 12
	cellW    = fsCode * 0.6
	cellH    = fsCode * 1.5
	perPress = 4
)

type ask struct {
	verb   string
	params map[string]any
	key    string
}

// View is a TML surface. Make it with New, show it with View, and hand it
// the daemon's TML events with Event.
type View struct {
	o         Options
	c         *ui.Context
	doc       *tml.Node
	store     *tml.Store
	lv        *viewState
	version   uint64
	loading   bool
	rev       *ui.Signal[int]
	err       *ui.Signal[string]
	title     *ui.Signal[string]
	closed    *ui.Signal[bool]
	ask       *ui.Signal[*ask]
	confirmed map[string]bool
	tmpl      map[string]*tml.Template
	expr      map[string]*tml.Expr
	acts      map[string][]tml.Action
	text      map[string]*ui.Signal[string]
	toasts    map[string]time.Time
	maps      map[string]*plot.Grid
	medias    map[string]*media
	focusKey  string
}

// New returns the view of o.Surface.
func New(o Options) *View {
	if o.Placement == "" {
		o.Placement = "pane"
	}
	if o.Toast == nil {
		o.Toast = func(string) {}
	}
	return &View{o: o, lv: newViewState(), rev: ui.NewSignal(0), err: ui.NewSignal(""), title: ui.NewSignal(""), closed: ui.NewSignal(false),
		ask: ui.NewSignal[*ask](nil), confirmed: map[string]bool{}, tmpl: map[string]*tml.Template{}, expr: map[string]*tml.Expr{},
		acts: map[string][]tml.Action{}, text: map[string]*ui.Signal[string]{}, toasts: map[string]time.Time{}, medias: map[string]*media{}}
}

func (v *View) bump() { v.rev.Set(v.rev.Peek() + 1) }

func (v *View) fetch() {
	if v.loading || v.c == nil || v.o.Verbs == nil {
		return
	}
	v.loading = true
	verbs, c, surface := v.o.Verbs, v.c, v.o.Surface
	go func() {
		var out struct {
			Doc     json.RawMessage `json:"doc"`
			State   map[string]any  `json:"state"`
			Version uint64          `json:"version"`
			Title   string          `json:"title"`
		}
		err := verbs.VerbInto("tml-get", map[string]any{"surface": surface}, false, &out)
		var doc *tml.Node
		var store *tml.Store
		if err == nil {
			doc, err = tml.ParseJSON(out.Doc, nil)
		}
		if err == nil {
			store, err = tml.NewStore(out.State, nil)
		}
		c.Post(func() {
			v.loading = false
			if err != nil {
				v.err.Set(err.Error())
				return
			}
			v.doc, v.store, v.version = doc, store, out.Version
			v.tmpl, v.expr, v.acts = map[string]*tml.Template{}, map[string]*tml.Expr{}, map[string][]tml.Action{}
			v.err.Set("")
			v.title.Set(out.Title)
			v.bump()
		})
	}()
}

// Event applies a change of the surface. Call it on the main thread.
func (v *View) Event(ch *proto.TMLChange) {
	if ch == nil || ch.Surface != v.o.Surface {
		return
	}
	if ch.Closed {
		v.closed.Set(true)
		return
	}
	if v.store != nil && len(ch.Ops) > 0 && ch.Version == v.version+1 {
		if ops, err := tml.DecodePatch(ch.Ops, nil); err == nil {
			if _, err = v.store.Apply(ops); err == nil {
				v.version = ch.Version
				v.bump()
				return
			}
		}
	}
	if ch.Version != v.version {
		v.fetch()
	}
}

type frame struct {
	rev          int
	band         string
	err          string
	closed, dark bool
	hue          float32
	ask          *ask
}

func band(cols float64) string {
	switch {
	case cols < 72:
		return "narrow"
	case cols < 120:
		return "medium"
	}
	return "wide"
}

// View shows the surface. It fills its parent.
func (v *View) View() ui.Element {
	v.c = ui.Current()
	sc := ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	size := sc.Size()
	sc.Label("Surface").Children(func() {
		ui.DynamicOn(func() frame {
			z := size.Get()
			cols := int(z.Width / cellW)
			if cols <= 0 {
				cols = 94
			}
			return frame{v.rev.Get(), band(float64(cols)), v.err.Get(), v.closed.Get(), v.c.Theme().Dark, theme.Hue.Get(), v.ask.Get()}
		}, func(k frame) {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 14, 14, 14), s.Gap(cellH/2)).Children(func() {
				switch {
				case v.closed.Peek():
					ui.Text("The surface is closed.").Style(s.FontSize(fsSmall), s.TextColor(theme.Text3))
				case v.doc == nil && v.err.Peek() != "":
					ui.Text(v.err.Peek()).Style(s.FontSize(fsSmall), s.TextColor(theme.Err), s.MaxLines(6))
				case v.doc == nil:
					ui.Spinner()
				default:
					v.askBar()
					z := size.Peek()
					cols, rows := float64(int(z.Width/cellW)), float64(int(z.Height/cellH))
					if cols <= 0 {
						cols = 94
					}
					if rows <= 0 {
						rows = 20
					}
					r := &draw{v: v}
					r.vars = map[string]any{
						"state": v.store.State(),
						"view":  map[string]any{"width": cols, "height": rows, "band": k.band, "placement": v.o.Placement},
					}
					r.children(v.doc, "", r.vars)
				}
			})
		})
	})
	v.fetch()
	return sc
}

type draw struct {
	v    *View
	vars map[string]any
	form *form
}

func (r *draw) template(src string) *tml.Template {
	t, ok := r.v.tmpl[src]
	if !ok {
		t, _ = tml.ParseTemplate(src)
		r.v.tmpl[src] = t
	}
	return t
}

func (r *draw) value(n *tml.Node, attr string, vars map[string]any) (any, bool) {
	a, ok := n.Attr(attr)
	if !ok {
		return nil, false
	}
	switch a.Kind {
	case tml.KindBool:
		return a.Bool, true
	case tml.KindNumber:
		f, _ := a.Float()
		return f, true
	case tml.KindArray, tml.KindObject:
		d, err := a.Decode()
		return tml.SanitizeValue(d), err == nil
	}
	t := r.template(a.Str)
	if t == nil {
		return a.Str, true
	}
	out, err := t.Eval(&tml.Env{Vars: vars})
	if err != nil {
		return nil, true
	}
	return out, true
}

func (r *draw) str(n *tml.Node, attr string, vars map[string]any) string {
	x, ok := r.value(n, attr, vars)
	if !ok || x == nil {
		return ""
	}
	return tml.Stringify(x)
}

func (r *draw) num(n *tml.Node, attr string, vars map[string]any, def float64) float64 {
	x, ok := r.value(n, attr, vars)
	if !ok {
		return def
	}
	switch y := x.(type) {
	case float64:
		return y
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(y), 64); err == nil {
			return f
		}
	}
	return def
}

func (r *draw) truthy(n *tml.Node, attr string, vars map[string]any) bool {
	x, ok := r.value(n, attr, vars)
	if !ok {
		return true
	}
	return tml.Truthy(x)
}

type child struct {
	n    *tml.Node
	ptr  string
	vars map[string]any
}

func (r *draw) items(n *tml.Node, ptr string, vars map[string]any) []child {
	var out []child
	for i, ch := range n.Children {
		if ch.IsText() || ch.Type == "state" {
			continue
		}
		cp := ptr + "/children/" + strconv.Itoa(i)
		if _, ok := ch.Attr("each"); !ok {
			out = append(out, child{ch, cp, vars})
			continue
		}
		alias := ch.AttrString("as")
		if alias == "" {
			alias = "item"
		}
		for j, el := range r.data(ch, "each", vars) {
			out = append(out, child{ch, cp + "#" + strconv.Itoa(j), scope(vars, map[string]any{alias: el, "index": float64(j)})})
		}
	}
	return out
}

func (r *draw) children(n *tml.Node, ptr string, vars map[string]any) {
	for _, c := range r.items(n, ptr, vars) {
		r.node(c.n, c.ptr, c.vars)
	}
}

func align(a string) s.Alignment {
	switch a {
	case "center":
		return s.Center
	case "end":
		return s.End
	case "stretch":
		return s.Stretch
	}
	return s.Start
}

func (r *draw) node(n *tml.Node, ptr string, vars map[string]any) {
	if !r.truthy(n, "if", vars) {
		return
	}
	gap := float32(r.num(n, "gap", vars, 0)) * cellW
	switch n.Type {
	case "col", "stack":
		al := s.Stretch
		if a := n.AttrString("align"); a != "" {
			al = align(a)
		}
		r.box(ui.Column(), n, vars, s.Gap(gap*cellH/cellW), s.Align(al)).Children(func() { r.children(n, ptr, vars) })
	case "row":
		r.box(ui.Row(), n, vars, s.Gap(gap), s.Align(align(n.AttrString("align")))).Children(func() { r.children(n, ptr, vars) })
	case "grid":
		cols := max(int(r.num(n, "cols", vars, 2)), 1)
		all := r.items(n, ptr, vars)
		r.box(ui.Column(), n, vars, s.Gap(gap)).Children(func() {
			for i := 0; i < len(all); i += cols {
				ui.Row().Style(s.Gap(gap), s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
					for j := i; j < i+cols; j++ {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
							if j < len(all) {
								r.node(all[j].n, all[j].ptr, all[j].vars)
							}
						})
					}
				})
			}
		})
	case "scroll":
		r.box(ui.ScrollView(), n, vars, s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() { r.children(n, ptr, vars) })
		})
	case "spacer":
		ui.Spacer()
	case "card":
		r.box(ui.Column(), n, vars, s.Gap(cellH/2), s.Padding(10, 12), s.Radius(8), s.Background(theme.Fill)).Children(func() {
			if t := r.str(n, "title", vars); t != "" {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Text(t).Style(s.FontSize(fsBody), s.FontWeight(s.Semibold), s.TextColor(r.role(n.AttrString("role"), theme.Text)), s.Grow(1), s.MinWidth(0))
					if m := r.str(n, "meta", vars); m != "" {
						ui.Text(m).Style(s.FontSize(fsSmall), s.TextColor(theme.Text4))
					}
				})
			}
			r.children(n, ptr, vars)
		})
	case "text":
		ui.Spans(r.inline(n, vars, s.Of(s.TextColor(r.role(n.AttrString("role"), theme.Text)())))).Style(s.FontSize(fsBody))
	case "heading":
		size := float32(fsBody + 4)
		if r.num(n, "level", vars, 1) > 1 {
			size = fsBody + 1
		}
		ui.Spans(r.inline(n, vars, s.Of(s.TextColor(r.role(n.AttrString("role"), theme.Text)()), s.FontWeight(s.Semibold)))).Style(s.FontSize(size))
	case "code", "markdown":
		ui.Text(strings.TrimRight(r.raw(n), "\n")).Style(s.Font(r.v.o.Mono), s.FontSize(fsCode), s.LineHeight(1.5), s.TextColor(theme.Text),
			s.Padding(8, 10), s.Radius(8), s.Background(theme.Fill))
	case "badge":
		col := r.role(n.AttrString("role"), theme.Accent)
		ui.Row().Children(func() {
			ui.Spans(r.inline(n, vars, s.Of(s.TextColor(col())))).Style(s.FontSize(fsSmall), s.FontWeight(s.Medium), s.Padding(2, 8), s.Radius(99),
				s.Background(func() s.Color { return col().Alpha(0.16) }))
		})
	case "status":
		col := stateColor(r.str(n, "state", vars))
		label := r.str(n, "label", vars)
		if label == "" {
			label = strings.ReplaceAll(r.str(n, "state", vars), "_", " ")
		}
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(col))
			ui.Text(label).Style(s.FontSize(fsBody), s.TextColor(theme.Text))
		})
	case "progress":
		frac := min(max(r.num(n, "value", vars, 0), 0), 1)
		col := r.role(n.AttrString("role"), theme.Accent)
		ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
			if l := r.str(n, "label", vars); l != "" {
				ui.Text(l).Style(s.FontSize(fsSmall), s.TextColor(theme.Text3))
			}
			ui.Row().Style(s.Height(6), s.Radius(3), s.Width(s.Fill), s.Background(theme.Fill2), s.Overflow(s.Clip)).Children(func() {
				ui.Box().Style(s.Height(6), s.Radius(3), s.Background(col), s.Grow(float32(frac)), s.Basis(0))
				ui.Box().Style(s.Grow(float32(1-frac)), s.Basis(0))
			})
		})
	case "spinner":
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Spinner()
			if l := r.str(n, "label", vars); l != "" {
				ui.Text(l).Style(s.FontSize(fsBody), s.TextColor(theme.Text3))
			}
		})
	case "stat":
		col := r.role(n.AttrString("role"), theme.Text)
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text(r.str(n, "value", vars)).Style(s.FontSize(fsBody+8), s.FontWeight(s.Semibold), s.TextColor(col), s.FontFeatures("tnum"))
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Text(r.str(n, "label", vars)).Style(s.FontSize(fsSmall), s.TextColor(theme.Text3))
				if d := r.str(n, "delta", vars); d != "" {
					ui.Text(d).Style(s.FontSize(fsSmall), s.TextColor(theme.Text4), s.FontFeatures("tnum"))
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
		ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
			for _, it := range n.Children {
				if it.Type != "item" {
					continue
				}
				ui.Row().Style(s.Gap(cellW*2), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
					ui.Text(r.str(it, "k", vars)).Style(s.FontSize(fsBody), s.TextColor(theme.Text3), s.Width(keyW*fsBody*0.68), s.NoShrink(true), s.SingleLine(true))
					ui.Text(r.str(it, "v", vars)).Style(s.FontSize(fsBody), s.TextColor(r.role(it.AttrString("role"), theme.Text)), s.Grow(1), s.MinWidth(0))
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
		r.mermaid(n)
	default:
		ui.Text("guios cannot show "+n.Type+" here yet.").Style(s.FontSize(fsSmall), s.TextColor(theme.Text4))
	}
}

func stateColor(st string) func() s.Color {
	switch st {
	case "working":
		return theme.Accent
	case "needs_input":
		return theme.Need
	case "done":
		return theme.Ok
	case "errored":
		return theme.Err
	}
	return theme.Text4
}

func (r *draw) box(e ui.Element, n *tml.Node, vars map[string]any, base ...s.Attr) ui.Element {
	attrs := append([]s.Attr{}, base...)
	if pad := n.AttrString("pad"); pad != "" {
		f := strings.Fields(pad)
		px := func(i int, cell float32) float32 {
			x, _ := strconv.ParseFloat(f[i], 64)
			return float32(x) * cell
		}
		switch len(f) {
		case 1:
			attrs = append(attrs, s.Padding(px(0, cellH/2), px(0, cellW)))
		case 2:
			attrs = append(attrs, s.Padding(px(0, cellH/2), px(1, cellW)))
		case 4:
			attrs = append(attrs, s.Padding(px(0, cellH/2), px(1, cellW), px(2, cellH/2), px(3, cellW)))
		}
	}
	size := func(v string, cell float32, set func(float32) s.Attr) {
		switch {
		case v == "":
		case v == "fill" || strings.HasPrefix(v, "fill:") || strings.HasSuffix(v, "%"):
			attrs = append(attrs, s.Grow(1))
		default:
			if x, err := strconv.ParseFloat(v, 64); err == nil {
				attrs = append(attrs, set(float32(x)*cell), s.NoShrink(true))
			}
		}
	}
	size(r.str(n, "w", vars), cellW, func(x float32) s.Attr { return s.Width(x) })
	size(r.str(n, "h", vars), cellH, func(x float32) s.Attr { return s.Height(x) })
	if g := r.num(n, "grow", vars, 0); g > 0 {
		attrs = append(attrs, s.Grow(float32(g)))
	}
	return e.Style(attrs...)
}

func (r *draw) raw(n *tml.Node) string {
	var b strings.Builder
	for _, ch := range n.Children {
		if ch.IsText() {
			b.WriteString(ch.Text)
		}
	}
	return b.String()
}

func (r *draw) data(n *tml.Node, attr string, vars map[string]any) []any {
	a, ok := n.Attr(attr)
	if !ok {
		return nil
	}
	if a.Kind == tml.KindArray {
		d, err := a.Decode()
		if err != nil {
			return nil
		}
		arr, _ := tml.SanitizeValue(d).([]any)
		return arr
	}
	if a.Kind != tml.KindString {
		return nil
	}
	src := strings.TrimSpace(a.Str)
	e, ok := r.v.expr[src]
	if !ok {
		e, _ = tml.ParseExpr(strings.TrimSuffix(strings.TrimPrefix(src, "{"), "}"))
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

func (r *draw) render(src string, vars map[string]any) string {
	if !strings.Contains(src, "{") {
		return src
	}
	if t := r.template(src); t != nil {
		return t.Render(&tml.Env{Vars: vars})
	}
	return src
}

func (r *draw) inline(n *tml.Node, vars map[string]any, base s.Attr) []ui.Span {
	var out []ui.Span
	var walk func(n *tml.Node, st s.Attr)
	walk = func(n *tml.Node, st s.Attr) {
		for _, ch := range n.Children {
			if ch.IsText() {
				if t := r.render(ch.Text, vars); t != "" {
					out = append(out, ui.Span{Text: t, Style: st})
				}
				continue
			}
			var add s.Attr
			switch ch.Type {
			case "b":
				add = s.FontWeight(s.Semibold)
			case "i":
				add = s.Italic(true)
			case "u":
				add = s.Underline(true)
			case "s":
				add = s.Strikethrough(true)
			case "c":
				add = s.TextColor(r.role(ch.AttrString("role"), theme.Text)())
			case "kbd", "code":
				add = s.Of(s.Font(r.v.o.Mono), s.Background(theme.Fill2()), s.Radius(3))
			case "a":
				add = s.Of(s.TextColor(theme.Accent()), s.Underline(true))
			}
			walk(ch, s.Of(st, add))
		}
	}
	walk(n, base)
	if len(out) == 0 {
		out = append(out, ui.Span{Text: " ", Style: base})
	}
	return out
}

func (r *draw) role(name string, def func() s.Color) func() s.Color {
	switch name {
	case "fg":
		return theme.Text
	case "dim":
		return theme.Text3
	case "mute":
		return theme.Text4
	case "accent", "accent-bright", "info", "series1":
		return theme.Accent
	case "series5":
		return func() s.Color { return theme.Accent().Mix(theme.Err(), 0.5) }
	case "series6":
		return func() s.Color { return theme.Ok().Mix(theme.Accent(), 0.5) }
	case "success", "series2":
		return theme.Ok
	case "warning", "attention", "busy":
		return theme.AccentText
	case "series3":
		return func() s.Color { return theme.Work().Mix(theme.Text(), 0.45) }
	case "error", "series4":
		return theme.Err
	case "edge":
		return theme.Line
	}
	return def
}
