package loom

import (
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"tuios.dev/tml"
)

type depGraph struct {
	nodes []nodeDeps
	clock []string
}

type nodeDeps struct {
	ptr   string
	paths []string
}

type depPath struct {
	parent *depPath
	idx    int
}

func (p *depPath) str() string {
	if p == nil {
		return ""
	}
	var idxs [36]int
	n := 0
	for cur := p; cur != nil; cur = cur.parent {
		idxs[n] = cur.idx
		n++
	}
	var b strings.Builder
	b.Grow(n * 12)
	for i := n - 1; i >= 0; i-- {
		b.WriteString("/children/")
		b.WriteString(strconv.Itoa(idxs[i]))
	}
	return b.String()
}

func buildDeps(doc *tml.Node) *depGraph {
	d := &depGraph{}
	d.walk(doc, nil, map[string]string{})
	return d
}

func (d *depGraph) walk(n *tml.Node, path *depPath, scope map[string]string) {
	if n.IsText() {
		return
	}
	var paths []string
	clock := false
	if n.Type == "form" {
		scope = withFormPaths(scope, formPaths(n, scope))
	}
	addExpr := func(e *tml.Expr) {
		for _, dep := range e.Deps() {
			if dep.Root == "form" {
				for _, p := range splitFormPaths(scope) {
					paths = appendUnique(paths, p)
				}
				continue
			}
			if p, ok := resolveDep(dep, scope); ok {
				paths = appendUnique(paths, p)
			}
		}
		if slices.Contains(e.Funcs(), "ago") {
			clock = true
		}
	}
	addTemplate := func(s string) {
		if !strings.ContainsAny(s, "{}") {
			return
		}
		if t, err := tml.ParseTemplate(s); err == nil {
			for _, e := range t.Exprs() {
				addExpr(e)
			}
		}
	}

	inner := scope
	if each, ok := n.Attr("each"); ok && each.Kind == tml.KindString {
		if base, ok := dataPointer(each.Str, scope); ok {
			paths = appendUnique(paths, base)
			inner = withAlias(scope, aliasOf(n), base)
		}
	}
	for _, a := range n.Attrs {
		if a.Name == "each" || a.Name == "state" {
			continue
		}
		typ, _ := tml.AttrTypeOf(n.Type, a.Name)
		switch typ {
		case tml.TAction, tml.TIdent, tml.TEnum, tml.TKey, tml.TPattern, tml.TField, tml.TSort, tml.THref, tml.TSrc, tml.TDuration, tml.TObject:
		case tml.TExpr:
			if e, err := tml.ParseBinding(a.Value.Text()); err == nil {
				addExpr(e)
			}
		case tml.TData, tml.TPath:
			if a.Value.Kind == tml.KindString {
				if p, ok := dataPointer(a.Value.Str, inner); ok {
					paths = appendUnique(paths, p)
				}
			}
		default:
			if a.Value.Kind == tml.KindString {
				addTemplate(a.Value.Str)
			}
		}
	}
	childScope := inner
	switch n.Type {
	case "list":
		if items, ok := n.Attr("items"); ok && items.Kind == tml.KindString {
			if base, ok := dataPointer(items.Str, inner); ok {
				childScope = withAlias(inner, n.AttrString("as"), base)
			}
		}
	case "table":
		if rows, ok := n.Attr("rows"); ok && rows.Kind == tml.KindString {
			if base, ok := dataPointer(rows.Str, inner); ok {
				childScope = withAlias(withAlias(inner, "row", base), "value", base)
			}
		}
	}
	for _, c := range n.Children {
		if c.IsText() && tml.ContentOf(n.Type) != tml.ContentRaw {
			addTemplate(c.Text)
		}
	}
	if len(paths) > 0 || clock {
		ptr := path.str()
		if len(paths) > 0 {
			sort.Strings(paths)
			d.nodes = append(d.nodes, nodeDeps{ptr, paths})
		}
		if clock {
			d.clock = append(d.clock, ptr)
		}
	}
	for i, c := range n.Children {
		cpath := depPath{parent: path, idx: i}
		d.walk(c, &cpath, childScope)
	}
}

func aliasOf(n *tml.Node) string {
	if a := n.AttrString("as"); a != "" {
		return a
	}
	return "item"
}

func withAlias(scope map[string]string, alias, base string) map[string]string {
	if alias == "" {
		alias = "item"
	}
	out := make(map[string]string, len(scope)+1)
	maps.Copy(out, scope)
	out[alias] = base
	return out
}

func dataPointer(s string, scope map[string]string) (string, bool) {
	root, ptr, err := tml.SplitPath(s)
	if err != nil {
		return "", false
	}
	return resolveDep(tml.Dep{Root: root, Path: ptr}, scope)
}

func resolveDep(dep tml.Dep, scope map[string]string) (string, bool) {
	if dep.Root == "state" {
		return dep.Path, true
	}
	if base, ok := scope[dep.Root]; ok {
		return base, true
	}
	return "", false
}

func appendUnique(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

func (d *depGraph) Of(ptr string) []string {
	for _, n := range d.nodes {
		if n.ptr == ptr {
			return n.paths
		}
	}
	return nil
}

func (d *depGraph) Nodes() []string {
	out := make([]string, len(d.nodes))
	for i, n := range d.nodes {
		out[i] = n.ptr
	}
	return out
}

func (d *depGraph) Clock() []string { return d.clock }

func (d *depGraph) Affected(changed []string) []string {
	var out []string
	for _, n := range d.nodes {
	match:
		for _, p := range n.paths {
			for _, c := range changed {
				if overlaps(p, c) {
					out = append(out, n.ptr)
					break match
				}
			}
		}
	}
	return out
}

func overlaps(a, b string) bool {
	if a == b || a == "" || b == "" {
		return true
	}
	return strings.HasPrefix(b, a+"/") || strings.HasPrefix(a, b+"/")
}

const formKey = "\nform"

func withFormPaths(scope map[string]string, paths []string) map[string]string {
	out := make(map[string]string, len(scope)+1)
	maps.Copy(out, scope)
	out[formKey] = strings.Join(paths, "\n")
	return out
}

func splitFormPaths(scope map[string]string) []string {
	if v := scope[formKey]; v != "" {
		return strings.Split(v, "\n")
	}
	return nil
}

func formPaths(form *tml.Node, scope map[string]string) []string {
	var out []string
	form.Walk(func(c *tml.Node, _ string) bool {
		if c.IsText() || c.AttrString("name") == "" {
			return true
		}
		if b := c.AttrString("bind"); b != "" {
			if p, ok := dataPointer(b, scope); ok {
				out = appendUnique(out, p)
			}
		}
		if v, ok := c.Attr("value"); ok && v.Kind == tml.KindString {
			if t, err := tml.ParseTemplate(v.Str); err == nil {
				for _, e := range t.Exprs() {
					for _, dep := range e.Deps() {
						if p, ok := resolveDep(dep, scope); ok {
							out = appendUnique(out, p)
						}
					}
				}
			}
		}
		return true
	})
	return out
}
