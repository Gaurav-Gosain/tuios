package tmlview

import (
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"tuios.dev/loom"
	"tuios.dev/tml"
)

func (r *draw) selectRow(n *tml.Node, ptr string, vars map[string]any, item any) {
	r.run(r.actions(n, "on-select"), ptr, vars, map[string]any{"item": item, "value": item})
}

func (r *draw) dataNode(n *tml.Node, ptr string, vars map[string]any) {
	switch n.Type {
	case "list":
		r.list(n, ptr, vars)
	case "table":
		r.table(n, ptr, vars)
	case "tree":
		r.tree(n, ptr, vars)
	case "tabs":
		r.tabs(n, ptr, vars)
	case "modal":
		r.modal(n, ptr, vars)
	case "toast":
		r.toast(n, ptr, vars)
	case "split":
		r.split(n, ptr, vars)
	}
}

func rowLook(selected bool, selectable bool) s.Attr {
	if !selectable {
		return s.Of()
	}
	if selected {
		return s.Of(s.Background(theme.Sel), s.Cursor(s.CursorPointer))
	}
	return s.Of(s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Surface)))
}

func (r *draw) list(n *tml.Node, ptr string, vars map[string]any) {
	items := r.data(n, "items", vars)
	alias := cmpOr(n.AttrString("as"), "item")
	sel := n.AttrString("select")
	selectable := sel == "single" || sel == "multi"
	key := fieldKey(n, ptr)
	cur, _ := strconv.Atoi(r.v.lv.Cursor[key])
	ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
		for i, it := range items {
			sc := scope(vars, map[string]any{alias: it, "index": float64(i)})
			row := ui.Column().Style(s.Width(s.Fill), s.Padding(4, 8), s.Radius(6), rowLook(i == cur, selectable))
			if selectable {
				row.OnClick(func() {
					r.v.lv.Cursor[key] = strconv.Itoa(i)
					r.v.bump()
					r.selectRow(n, ptr, sc, it)
				})
			}
			row.Children(func() { r.children(n, ptr+"#"+strconv.Itoa(i), sc) })
		}
	})
}

type column struct {
	field, title, align string
	format              *tml.Expr
	sortable            bool
	width               float32
}

func (r *draw) expression(src string) *tml.Expr {
	e, ok := r.v.expr["x:"+src]
	if !ok {
		e, _ = tml.ParseExpr(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(src), "{"), "}"))
		r.v.expr["x:"+src] = e
	}
	return e
}

func (r *draw) table(n *tml.Node, ptr string, vars map[string]any) {
	key := fieldKey(n, ptr)
	var cols []column
	anySortable := false
	for _, col := range n.Children {
		if col.Type != "column" || !r.truthy(col, "if", vars) {
			continue
		}
		tc := column{field: col.AttrString("field"), title: r.str(col, "title", vars), align: col.AttrString("align")}
		tc.title = cmpOr(tc.title, tc.field)
		if f := col.AttrString("format"); f != "" {
			tc.format = r.expression(f)
		}
		if w, err := strconv.ParseFloat(col.AttrString("w"), 64); err == nil {
			tc.width = float32(w) * cellW
		}
		a, _ := col.Attr("sort")
		tc.sortable = a.Kind == tml.KindBool && a.Bool
		anySortable = anySortable || tc.sortable
		cols = append(cols, tc)
	}
	if !anySortable {
		for i := range cols {
			cols[i].sortable = true
		}
	}
	rows := r.data(n, "rows", vars)
	if filter, ok := r.v.lv.Filter[key]; ok {
		rows = loom.FilterRows(rows, filter)
	} else if raw := n.AttrString("filter"); raw != "" {
		expr, err := tml.ParseBinding(raw)
		if err != nil {
			expr = nil
		}
		rows = loom.FilterBoundRows(rows, expr, &tml.Env{Vars: vars})
	}
	spec, ok := r.v.lv.Sort[key]
	if !ok {
		spec, _ = loom.ParseSort(n.AttrString("sort"))
	}
	if spec.Field != "" {
		rows = loom.SortRows(rows, spec)
	}
	sel := n.AttrString("select")
	selectable := sel == "single" || sel == "multi"
	keyField := n.AttrString("key")
	rowKey := func(i int) string {
		if m, ok := rows[i].(map[string]any); ok && keyField != "" {
			if x, ok := m[keyField]; ok {
				return "k:" + tml.Stringify(x)
			}
		}
		return "i:" + strconv.Itoa(i)
	}
	cur := r.v.lv.Cursor[key]
	cell := func(col column, row any) string {
		m, _ := row.(map[string]any)
		x := m[col.field]
		if col.format == nil {
			return tml.Stringify(x)
		}
		out, err := col.format.Eval(&tml.Env{Vars: scope(vars, map[string]any{"row": row, "index": float64(0), "value": x})})
		if err != nil {
			return "!"
		}
		return tml.Stringify(out)
	}
	cellLook := func(col column) s.Attr {
		a := s.Of(s.SingleLine(true), s.FontFeatures("tnum"))
		if col.width > 0 {
			a = s.Of(a, s.Width(col.width), s.NoShrink(true))
		} else {
			a = s.Of(a, s.Grow(1), s.Basis(0), s.MinWidth(0))
		}
		if col.align == "end" || col.align == "right" {
			a = s.Of(a, s.TextAlign(s.End))
		}
		return a
	}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Gap(cellW*2), s.Padding(4, 8), s.Width(s.Fill)).Children(func() {
			for _, col := range cols {
				title := col.title
				if spec.Field == col.field {
					title += map[bool]string{false: " ↑", true: " ↓"}[spec.Desc]
				}
				h := ui.Text(title).Style(s.FontSize(fsSmall), s.FontWeight(s.Semibold), s.TextColor(theme.Text3), cellLook(col))
				if col.sortable {
					h.Style(s.Cursor(s.CursorPointer)).Label("Sort by " + col.title).OnClick(func() {
						next := loom.SortSpec{Field: col.field}
						if spec.Field == col.field && !spec.Desc {
							next.Desc = true
						}
						r.v.lv.Sort[key] = next
						r.v.bump()
					})
				}
			}
		})
		ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(theme.Line))
		for i, row := range rows {
			k := rowKey(i)
			line := ui.Row().Style(s.Gap(cellW*2), s.Padding(4, 8), s.Radius(6), s.Width(s.Fill), rowLook(k == cur, selectable))
			if selectable {
				line.OnClick(func() {
					r.v.lv.Cursor[key] = k
					r.v.bump()
					r.selectRow(n, ptr, vars, row)
				})
			}
			line.Children(func() {
				for _, col := range cols {
					ui.Text(cell(col, row)).Style(s.FontSize(fsBody), s.TextColor(theme.Text), cellLook(col))
				}
			})
		}
	})
}

func (r *draw) tree(n *tml.Node, ptr string, vars map[string]any) {
	key := fieldKey(n, ptr)
	labelF := cmpOr(n.AttrString("label"), "label")
	kidsF := cmpOr(n.AttrString("children"), "children")
	open := int(r.num(n, "open", vars, 1))
	selectable := n.AttrString("select") == "single" || n.AttrString("select") == "multi"
	cur := r.v.lv.Cursor[key]
	var walk func(items []any, depth int, path string)
	walk = func(items []any, depth int, path string) {
		for i, it := range items {
			m, _ := it.(map[string]any)
			p := path + "/" + strconv.Itoa(i)
			kids, _ := m[kidsF].([]any)
			fk := key + p
			isOpen, set := r.v.lv.Fold[fk]
			if !set {
				isOpen = depth < open
			}
			row := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Width(s.Fill), s.Padding(3, 8, 3, float32(8+depth*14)), s.Radius(6),
				rowLook(selectable && cur == p, true))
			row.OnClick(func() {
				if len(kids) > 0 {
					r.v.lv.Fold[fk] = !isOpen
				}
				if selectable {
					r.v.lv.Cursor[key] = p
					r.selectRow(n, ptr, vars, it)
				}
				r.v.bump()
			})
			row.Children(func() {
				mark := " "
				if len(kids) > 0 {
					mark = map[bool]string{false: "▸", true: "▾"}[isOpen]
				}
				ui.Text(mark).Style(s.FontSize(fsSmall), s.TextColor(theme.Text4), s.Width(10))
				ui.Text(tml.Stringify(m[labelF])).Style(s.FontSize(fsBody), s.TextColor(theme.Text))
			})
			if len(kids) > 0 && isOpen {
				walk(kids, depth+1, p)
			}
		}
	}
	ui.Column().Style(s.Width(s.Fill)).Children(func() { walk(r.data(n, "items", vars), 0, "") })
}

func (r *draw) tabs(n *tml.Node, ptr string, vars map[string]any) {
	key := fieldKey(n, ptr)
	var ids, titles, ptrs []string
	var tabs []*tml.Node
	for i, t := range n.Children {
		if t.Type != "tab" || !r.truthy(t, "if", vars) {
			continue
		}
		tabs, ptrs = append(tabs, t), append(ptrs, ptr+"/children/"+strconv.Itoa(i))
		ids, titles = append(ids, t.ID()), append(titles, r.str(t, "title", vars))
	}
	if len(tabs) == 0 {
		return
	}
	statePath := n.AttrString("value")
	open := r.v.lv.Tabs[key]
	if statePath != "" {
		if p, err := tml.PathPointer(statePath); err == nil {
			open = tml.Stringify(r.v.store.Get(p))
		}
	}
	at := 0
	for i, id := range ids {
		if id == open {
			at = i
		}
	}
	ui.Column().Style(s.Gap(cellH/2), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Gap(4)).Children(func() {
			for i, title := range titles {
				look := s.Of(s.TextColor(theme.Text3), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Surface)))
				if i == at {
					look = s.Of(s.TextColor(theme.Text), s.FontWeight(s.Semibold), s.Background(theme.Sel))
				}
				t := ui.Text(title).Style(s.FontSize(fsBody), s.Padding(4, 10), s.Radius(6), look).Role(ui.RoleTab)
				if i == at {
					continue
				}
				t.OnClick(func() {
					res := loom.Result{View: true}
					if statePath != "" {
						if ch, err := r.v.store.Set(statePath, ids[i]); err == nil {
							res.Changed = ch
						}
					} else {
						r.v.lv.Tabs[key] = ids[i]
						r.v.bump()
					}
					if acts := r.actions(n, "on-change"); len(acts) > 0 {
						r2, _ := loom.RunActions(r.v.doc, r.v.store, r.v.lv, ptr, acts, &tml.Env{Vars: scope(vars, map[string]any{"event": map[string]any{"value": ids[i]}})})
						res.Changed = append(res.Changed, r2.Changed...)
						res.Effects = append(res.Effects, r2.Effects...)
					}
					r.v.result(res)
				})
			}
		})
		ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(theme.Line))
		r.children(tabs[at], ptrs[at], vars)
	})
}

func (r *draw) modal(n *tml.Node, ptr string, vars map[string]any) {
	if x, ok := r.value(n, "open", vars); ok && !tml.Truthy(x) {
		return
	}
	ui.Column().Style(s.Gap(cellH/2), s.Padding(14, 16), s.Radius(10), s.Width(s.Fill), s.Background(theme.Raised),
		s.BorderWidth(1), s.BorderColor(theme.Line2)).Children(func() {
		if t := r.str(n, "title", vars); t != "" {
			ui.Text(t).Style(s.FontSize(fsBody+2), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
		}
		r.children(n, ptr, vars)
	})
}

func (r *draw) toast(n *tml.Node, ptr string, vars map[string]any) {
	key := fieldKey(n, ptr)
	if ttl, err := time.ParseDuration(n.AttrString("ttl")); err == nil && ttl > 0 {
		first, seen := r.v.toasts[key]
		if !seen {
			first = time.Now()
			r.v.toasts[key] = first
		}
		left := ttl - time.Since(first)
		if left <= 0 {
			return
		}
		r.v.c.After(left, r.v.bump)
	}
	col := r.role(n.AttrString("role"), theme.Accent)
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(8, 12), s.Radius(8), s.Width(s.Fill),
		s.Background(func() s.Color { return col().Alpha(0.14) })).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true), s.Background(col))
		ui.Spans(r.inline(n, vars, s.Of(s.TextColor(theme.Text())))).Style(s.FontSize(fsBody), s.Grow(1), s.MinWidth(0))
	})
}

func (r *draw) split(n *tml.Node, ptr string, vars map[string]any) {
	ratio := float32(min(max(r.num(n, "ratio", vars, 0.5), 0.1), 0.9))
	var kids []*tml.Node
	var ptrs []string
	for i, k := range n.Children {
		if !k.IsText() {
			kids, ptrs = append(kids, k), append(ptrs, ptr+"/children/"+strconv.Itoa(i))
		}
	}
	if len(kids) < 2 {
		return
	}
	vertical := n.AttrString("dir") == "v"
	box := ui.Row()
	rule := s.Of(s.Width(1), s.Background(theme.Line))
	if vertical {
		box = ui.Column()
		rule = s.Of(s.Height(1), s.Width(s.Fill), s.Background(theme.Line))
	}
	box.Style(s.Gap(cellW), s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Grow(ratio), s.Basis(0), s.MinWidth(0)).Children(func() { r.node(kids[0], ptrs[0], vars) })
		ui.Box().Style(rule)
		ui.Column().Style(s.Grow(1-ratio), s.Basis(0), s.MinWidth(0)).Children(func() { r.node(kids[1], ptrs[1], vars) })
	})
}
