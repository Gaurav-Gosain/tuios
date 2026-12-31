package loom

import (
	"strconv"
	"strings"

	"tuios.dev/tml"
)

func (s *Surface) buildChildren(n *tml.Node, ptr string, sc *scope, parent *box) []*box {
	var out []*box
	for i, c := range n.Children {
		if c.IsText() {
			continue
		}
		out = append(out, s.build(c, ptr+"/children/"+strconv.Itoa(i), sc, parent)...)
	}
	s.staggerChildren(n, out)
	return out
}

func (s *Surface) build(n *tml.Node, ptr string, sc *scope, parent *box) []*box {
	if n.Type == "data" {
		return nil
	}
	if _, ok := n.Attr("each"); !ok {
		if b := s.buildOne(n, ptr, sc, parent); b != nil {
			return []*box{b}
		}
		return nil
	}
	elems := s.data(n, "each", s.vars(sc))
	alias := n.AttrString("as")
	if alias == "" {
		alias = "item"
	}
	rows := sc.place(n.AttrString("each"))
	var out []*box
	for i, el := range elems {
		if !s.exp.Take(1) {
			break
		}
		copyScope := sc.row(alias, el, i, rows)
		if n.Type != "table" {
			if k := s.str(n, "key", s.vars(copyScope)); k != "" {
				copyScope.ident = "k" + k
			}
		}
		if b := s.buildOne(n, ptr, copyScope, parent); b != nil {
			out = append(out, b)
		}
	}
	return out
}

func (s *Surface) pushBoxBudget() (*tml.Budget, *tml.Budget) {
	frame := s.budget
	var b *tml.Budget
	if s.budgetDepth < len(s.boxBudgets) {
		b = &s.boxBudgets[s.budgetDepth]
		b.Steps = s.boxSteps
		s.budgetDepth++
	} else {
		b = &tml.Budget{Steps: s.boxSteps}
	}
	s.budget = b
	return frame, b
}

func (s *Surface) popBoxBudget(frame, b *tml.Budget) {
	s.stats.steps += s.boxSteps - max(b.Steps, 0)
	s.budget = frame
	if s.budgetDepth > 0 && b == &s.boxBudgets[s.budgetDepth-1] {
		s.budgetDepth--
	}
}

func (s *Surface) buildOne(n *tml.Node, ptr string, sc *scope, parent *box) *box {
	frame, curBudget := s.pushBoxBudget()
	vars := s.vars(sc)
	if len(n.Attrs) > 0 && !s.truthy(n, "if", vars) {
		s.popBoxBudget(frame, curBudget)
		return nil
	}
	b := &box{kind: n.Type, src: n, ptr: ptr, scope: sc, parent: parent, dirty: true}
	s.stats.built++
	hasGap := false
	for i := range n.Attrs {
		a := &n.Attrs[i]
		switch a.Name {
		case "id":
			b.base = a.Value.Text()
		case "show":
			b.hidden = !s.truthy(n, "show", vars)
		case "w":
			b.width = parseSize(s.str(n, "w", vars))
		case "h":
			b.height = parseSize(s.str(n, "h", vars))
		case "min-w":
			b.minW = parseSize(a.Value.Text())
		case "max-w":
			b.maxW = parseSize(a.Value.Text())
		case "min-h":
			b.minH = parseSize(a.Value.Text())
		case "max-h":
			b.maxH = parseSize(a.Value.Text())
		case "pad":
			b.pad = parsePad(a.Value.Text())
			if n.Type == "row" && s.app() && s.h < lowPage {
				b.pad[2] = 0
			}
			if n.Type == "col" && s.app() && s.h < lowPage && b.parent != nil && b.parent.kind == "card" {
				b.pad[0], b.pad[2] = 0, 0
			}
		case "gap":
			b.gap = s.count(n, "gap", vars, 0, 0, 100)
			hasGap = true
		case "grow":
			b.grow = s.count(n, "grow", vars, 0, 0, 100)
		case "collapse":
			b.collapse = s.count(n, "collapse", vars, 0, 0, 100)
		case "align":
			b.align = a.Value.Text()
		case "justify":
			b.justify = a.Value.Text()
		}
	}
	if b.base == "" {
		b.base = ptr
	}
	if sc == nil {
		b.key = b.base
	} else {
		b.key = b.base + sc.idents()
	}
	if len(s.motions) > 0 && s.expiredToast(n, b.key, vars) {
		s.popBoxBudget(frame, curBudget)
		return nil
	}
	if !hasGap && n.Type == "form" {
		b.gap, b.formGap = 1, true
	}

	if n.Type == "form" {
		sc = sc.with("form", s.formValues(n, ptr, vars), 0)
		sc.ident = ""
		b.scope = sc
	}
	switch n.Type {
	case "row", "col", "grid", "stack", "scroll", "split", "form", "tab":
		b.kids = s.buildChildren(n, ptr, sc, b)
		if n.Type == "scroll" {
			b.w = &scrollWidget{}
		}
	case "list":
		b.w = s.buildList(b, vars)
	case "card":
		b.w = s.buildCard(b, vars)
	case "field":
		b.w = s.buildFieldBox(b, vars)
	case "tabs":
		b.w = s.buildTabs(b, vars)
	case "modal":
		if !s.flag(n, "open", vars, false) {
			s.popBoxBudget(frame, curBudget)
			return nil
		}
		b.w = s.buildCard(b, vars)
	default:
		b.w = s.buildLeaf(b, vars)
	}
	s.track(b, n, vars)
	s.byPtr[ptr] = append(s.byPtr[ptr], b)
	s.popBoxBudget(frame, curBudget)
	return b
}

func clampInt(v, lo, hi int) int { return max(lo, min(hi, v)) }

func (s *Surface) formValues(form *tml.Node, formPtr string, vars map[string]any) map[string]any {
	out := map[string]any{}
	form.Walk(func(n *tml.Node, rel string) bool {
		name := n.AttrString("name")
		if name == "" || n.IsText() {
			return true
		}
		var v any
		if p := n.AttrString("bind"); p != "" {
			if ptr, err := tml.PathPointer(p); err == nil {
				v = s.store.Get(ptr)
			}
		} else {
			key := n.ID()
			if key == "" {
				key = formPtr + rel
			}
			if t, ok := s.view.Text[key]; ok {
				v = t
			}
		}
		if v == nil {
			v, _ = s.value(n, "value", vars)
		}
		if v == nil && (n.Type == "select" || n.Type == "toggle-group") {
			if options := s.data(n, "options", vars); len(options) > 0 {
				v = tml.Stringify(options[0])
			}
		}
		if str, ok := v.(string); ok {
			switch n.Type {
			case "toggle", "checkbox":
				v = str == "true"
			case "slider", "number":
				v = numberOf(str, 0)
			case "tags":
				v = tagList(strings.FieldsFunc(str, func(r rune) bool { return r == '\n' }))
			}
		}
		out[name] = v
		return true
	})
	return out
}

const (
	frameSteps  = 1_000_000
	minBoxSteps = 100
)

func shareFor(n int) int {
	return max(minBoxSteps, frameSteps/max(n, 1))
}

func maxBoxes(doc *tml.Node, lim *tml.Limits) int {
	n, repeats := countDocNodes(doc)
	if repeats {
		each := tml.DefaultLimits().Each
		if lim != nil && lim.Each > 0 {
			each = lim.Each
		}
		n += each
	}
	return n
}

func countDocNodes(x *tml.Node) (int, bool) {
	if x.IsText() {
		return 0, false
	}
	n := 1
	_, repeats := x.Attr("each")
	if x.Type == "list" {
		repeats = true
	}
	for _, c := range x.Children {
		cn, cr := countDocNodes(c)
		n += cn
		repeats = repeats || cr
	}
	return n, repeats
}
