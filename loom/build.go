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
	each, ok := n.Attr("each")
	if !ok {
		if b := s.buildOne(n, ptr, sc, parent); b != nil {
			return []*box{b}
		}
		return nil
	}
	_ = each
	elems := s.data(n, "each", s.vars(sc))
	alias := n.AttrString("as")
	if alias == "" {
		alias = "item"
	}
	var out []*box
	for i, el := range elems {
		if !s.exp.Take(1) {
			break
		}
		copyScope := sc.with(alias, el, i)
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

func (s *Surface) buildOne(n *tml.Node, ptr string, sc *scope, parent *box) *box {
	frame := s.budget
	s.budget = &tml.Budget{Steps: s.boxSteps}
	defer func(b *tml.Budget) {
		s.stats.steps += s.boxSteps - max(b.Steps, 0)
		s.budget = frame
	}(s.budget)
	vars := s.vars(sc)
	if !s.truthy(n, "if", vars) {
		return nil
	}
	b := &box{kind: n.Type, src: n, ptr: ptr, scope: sc, parent: parent, dirty: true}
	s.stats.built++
	b.base = n.ID()
	if b.base == "" {
		b.base = ptr
	}
	b.key = b.base + sc.idents()
	if len(s.motions) > 0 && s.expiredToast(n, b.key, vars) {
		return nil
	}
	b.hidden = !s.truthy(n, "show", vars)
	b.width = parseSize(s.str(n, "w", vars))
	b.height = parseSize(s.str(n, "h", vars))
	b.minW = parseSize(n.AttrString("min-w"))
	b.maxW = parseSize(n.AttrString("max-w"))
	b.minH = parseSize(n.AttrString("min-h"))
	b.maxH = parseSize(n.AttrString("max-h"))
	b.pad = parsePad(n.AttrString("pad"))
	b.gap = s.count(n, "gap", vars, 0, 0, 100)
	if _, set := n.Attr("gap"); !set && n.Type == "form" {
		b.gap, b.formGap = 1, true
	}
	b.grow = s.count(n, "grow", vars, 0, 0, 100)
	b.collapse = s.count(n, "collapse", vars, 0, 0, 100)
	b.align = n.AttrString("align")
	b.justify = n.AttrString("justify")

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
			return nil
		}
		b.w = s.buildCard(b, vars)
	default:
		b.w = s.buildLeaf(b, vars)
	}
	s.track(b, n, vars)
	s.byPtr[ptr] = append(s.byPtr[ptr], b)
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
	n, repeats := 0, false
	doc.Walk(func(x *tml.Node, _ string) bool {
		if x.IsText() {
			return true
		}
		n++
		if _, ok := x.Attr("each"); ok || x.Type == "list" {
			repeats = true
		}
		return true
	})
	if repeats {
		each := tml.DefaultLimits().Each
		if lim != nil && lim.Each > 0 {
			each = lim.Each
		}
		n += each
	}
	return n
}
