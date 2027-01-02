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
	own   []string
	rows  string
}

func formatPath(path []int) string {
	if len(path) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(path) * 12)
	for _, idx := range path {
		b.WriteString("/children/")
		b.WriteString(strconv.Itoa(idx))
	}
	return b.String()
}

func buildDeps(doc *tml.Node) *depGraph {
	d := &depGraph{}
	var pathBuf [36]int
	d.walk(doc, pathBuf[:0], map[string]string{})
	return d
}

func (d *depGraph) walk(n *tml.Node, path []int, scope map[string]string) {
	if n.IsText() {
		return
	}
	var paths, own []string
	rows := ""
	clock := false
	add := func(p, root string, scope map[string]string) {
		paths = appendUnique(paths, p)
		owner := scope[rowsKey+root]
		if owner == "" || rows != "" && rows != owner {
			own = appendUnique(own, p)
			return
		}
		rows = owner
	}
	if n.Type == "form" {
		scope = withFormPaths(scope, formPaths(n, scope))
	}
	addExpr := func(e *tml.Expr) {
		for _, dep := range e.Deps() {
			if dep.Root == "form" {
				for _, p := range splitFormPaths(scope) {
					add(p, "", nil)
				}
				continue
			}
			if p, ok := resolveDep(dep, scope); ok {
				add(p, dep.Root, scope)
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
			inner = withRows(scope, aliasOf(n), base, each.Str, formatPath(path))
			add(base, aliasOf(n), inner)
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
				p, ok := dataPointer(a.Value.Str, inner)
				switch {
				case !ok:
				case n.Type == "list" && a.Name == "items":
					add(p, aliasOf(n), withRows(inner, aliasOf(n), p, a.Value.Str, listOwner(n, path)))
				default:
					add(p, rootOf(a.Value.Str), inner)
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
				childScope = withRows(inner, aliasOf(n), base, items.Str, listOwner(n, path))
			}
		}
	case "table":
		if rows, ok := n.Attr("rows"); ok && rows.Kind == tml.KindString {
			if base, ok := dataPointer(rows.Str, inner); ok {
				childScope = withRows(withRows(inner, "row", base, rows.Str, ""), "value", base, rows.Str, "")
			}
		}
	}
	for _, c := range n.Children {
		if c.IsText() && tml.ContentOf(n.Type) != tml.ContentRaw {
			addTemplate(c.Text)
		}
	}
	if len(paths) > 0 || clock {
		ptr := formatPath(path)
		if len(paths) > 0 {
			sort.Strings(paths)
			d.nodes = append(d.nodes, nodeDeps{ptr, paths, own, rows})
		}
		if clock {
			d.clock = append(d.clock, ptr)
		}
	}
	for i, c := range n.Children {
		d.walk(c, append(path, i), childScope)
	}
}

func aliasOf(n *tml.Node) string {
	if a := n.AttrString("as"); a != "" {
		return a
	}
	return "item"
}

const rowsKey = "\nrows:"

func withRows(scope map[string]string, alias, base, source, owner string) map[string]string {
	out := make(map[string]string, len(scope)+2)
	maps.Copy(out, scope)
	out[alias] = base
	if root := rootOf(source); root != "state" {
		owner = scope[rowsKey+root]
	}
	out[rowsKey+alias] = owner
	return out
}

func listOwner(n *tml.Node, path []int) string {
	if _, each := n.Attr("each"); each {
		return ""
	}
	return formatPath(path)
}

func rootOf(path string) string {
	root, _, _ := tml.SplitPath(path)
	return root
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
		if readsAny(n.paths, changed) {
			out = append(out, n.ptr)
		}
	}
	return out
}

func readsAny(paths, changed []string) bool {
	for _, p := range paths {
		for _, c := range changed {
			if overlaps(p, c) {
				return true
			}
		}
	}
	return false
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

func (d *depGraph) affectedRows(changed []string) (ptrs, rows []string) {
	for _, n := range d.nodes {
		switch {
		case !readsAny(n.paths, changed):
		case n.rows == "" || readsAny(n.own, changed):
			ptrs = append(ptrs, n.ptr)
		default:
			rows = appendUnique(rows, n.rows)
		}
	}
	return ptrs, rows
}
