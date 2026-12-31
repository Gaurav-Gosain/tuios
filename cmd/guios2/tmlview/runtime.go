package tmlview

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"tuios.dev/plot"
	"tuios.dev/tml"
)

type sortSpec struct {
	Field string
	Desc  bool
}

type viewState struct {
	Text   map[string]string
	Cursor map[string]string
	Filter map[string]string
	Sort   map[string]sortSpec
	Fold   map[string]bool
	Tabs   map[string]string
}

func newViewState() *viewState {
	return &viewState{
		Text:   map[string]string{},
		Cursor: map[string]string{},
		Filter: map[string]string{},
		Sort:   map[string]sortSpec{},
		Fold:   map[string]bool{},
		Tabs:   map[string]string{},
	}
}

type actionEffect struct {
	Action   string
	Name     string
	Value    any
	HasValue bool
}

type actionResult struct {
	View    bool
	Changed []string
	Effects []actionEffect
}

func runActions(_ *tml.Node, store *tml.Store, lv *viewState, _ string, acts []tml.Action, env *tml.Env) (actionResult, error) {
	var res actionResult
	for _, a := range acts {
		vars := map[string]any{}
		if env != nil {
			maps.Copy(vars, env.Vars)
		}
		if store != nil {
			vars["state"] = store.State()
		}
		e := &tml.Env{Vars: vars}
		evalArg := func(i int) (any, error) {
			if i >= len(a.Args) {
				return nil, nil
			}
			return a.Args[i].Eval(e)
		}
		switch a.Name {
		case "set":
			pathVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			val, err := evalArg(1)
			if err != nil {
				return res, err
			}
			ch, err := store.Set(tml.Stringify(pathVal), val)
			if err != nil {
				return res, err
			}
			res.Changed = append(res.Changed, ch...)
		case "toggle":
			pathVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			p := tml.Stringify(pathVal)
			cur := false
			if pp, perr := tml.PathPointer(p); perr == nil {
				cur = tml.Truthy(store.Get(pp))
			}
			ch, err := store.Set(p, !cur)
			if err != nil {
				return res, err
			}
			res.Changed = append(res.Changed, ch...)
		case "append":
			pathVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			val, err := evalArg(1)
			if err != nil {
				return res, err
			}
			p := tml.Stringify(pathVal)
			var list []any
			if pp, perr := tml.PathPointer(p); perr == nil {
				if existing, ok := store.Get(pp).([]any); ok {
					list = append(list, existing...)
				}
			}
			list = append(list, val)
			ch, err := store.Set(p, list)
			if err != nil {
				return res, err
			}
			res.Changed = append(res.Changed, ch...)
		case "remove":
			pathVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			idxVal, err := evalArg(1)
			if err != nil {
				return res, err
			}
			p := tml.Stringify(pathVal)
			idx := int(toFloat(idxVal))
			if pp, perr := tml.PathPointer(p); perr == nil {
				if existing, ok := store.Get(pp).([]any); ok && idx >= 0 && idx < len(existing) {
					next := make([]any, 0, len(existing)-1)
					next = append(next, existing[:idx]...)
					next = append(next, existing[idx+1:]...)
					ch, err := store.Set(p, next)
					if err != nil {
						return res, err
					}
					res.Changed = append(res.Changed, ch...)
				}
			}
		case "tab":
			tVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			idVal, err := evalArg(1)
			if err != nil {
				return res, err
			}
			lv.Tabs[tml.Stringify(tVal)] = tml.Stringify(idVal)
			res.View = true
		case "sort":
			tVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			sVal, err := evalArg(1)
			if err != nil {
				return res, err
			}
			sp, _ := parseSort(tml.Stringify(sVal))
			lv.Sort[tml.Stringify(tVal)] = sp
			res.View = true
		case "filter":
			tVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			qVal, err := evalArg(1)
			if err != nil {
				return res, err
			}
			lv.Filter[tml.Stringify(tVal)] = tml.Stringify(qVal)
			res.View = true
		case "fold":
			kVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			k := tml.Stringify(kVal)
			lv.Fold[k] = !lv.Fold[k]
			res.View = true
		case "emit":
			nameVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			var val any
			hasVal := len(a.Args) > 1
			if hasVal {
				val, err = evalArg(1)
				if err != nil {
					return res, err
				}
			}
			res.Effects = append(res.Effects, actionEffect{
				Action:   "emit",
				Name:     tml.Stringify(nameVal),
				Value:    val,
				HasValue: hasVal,
			})
		case "close":
			var val any
			hasVal := len(a.Args) > 0
			if hasVal {
				val, err := evalArg(0)
				if err != nil {
					return res, err
				}
				res.Effects = append(res.Effects, actionEffect{Action: "close", Value: val, HasValue: true})
			} else {
				res.Effects = append(res.Effects, actionEffect{Action: "close", Value: val, HasValue: false})
			}
		case "copy":
			val, err := evalArg(0)
			if err != nil {
				return res, err
			}
			res.Effects = append(res.Effects, actionEffect{Action: "copy", Value: val, HasValue: true})
		case "pane":
			verbVal, err := evalArg(0)
			if err != nil {
				return res, err
			}
			var params any
			if len(a.Args) > 1 {
				params, err = evalArg(1)
				if err != nil {
					return res, err
				}
			}
			res.Effects = append(res.Effects, actionEffect{
				Action: "pane",
				Name:   tml.Stringify(verbVal),
				Value:  params,
			})
		default:
			return res, fmt.Errorf("unknown action %q", a.Name)
		}
	}
	return res, nil
}

func filterRows(rows []any, query string) []any {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return rows
	}
	var out []any
	for _, r := range rows {
		if rowMatches(r, q) {
			out = append(out, r)
		}
	}
	return out
}

func filterBoundRows(rows []any, expr *tml.Expr, env *tml.Env) []any {
	if expr == nil {
		return nil
	}
	v, err := expr.Eval(env)
	if err != nil {
		return nil
	}
	return filterRows(rows, tml.Stringify(v))
}

func rowMatches(v any, q string) bool {
	switch x := v.(type) {
	case map[string]any:
		for _, val := range x {
			if rowMatches(val, q) {
				return true
			}
		}
		return false
	case []any:
		for _, val := range x {
			if rowMatches(val, q) {
				return true
			}
		}
		return false
	default:
		return strings.Contains(strings.ToLower(tml.Stringify(x)), q)
	}
}

func parseSort(s string) (sortSpec, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return sortSpec{}, false
	}
	if strings.HasPrefix(s, "-") {
		return sortSpec{Field: strings.TrimPrefix(s, "-"), Desc: true}, true
	}
	parts := strings.Fields(s)
	if len(parts) >= 2 && strings.EqualFold(parts[1], "desc") {
		return sortSpec{Field: parts[0], Desc: true}, true
	}
	return sortSpec{Field: parts[0]}, true
}

func sortRows(rows []any, spec sortSpec) []any {
	if spec.Field == "" || len(rows) < 2 {
		return rows
	}
	out := slices.Clone(rows)
	slices.SortStableFunc(out, func(a, b any) int {
		ma, _ := a.(map[string]any)
		mb, _ := b.(map[string]any)
		c := cmpAny(ma[spec.Field], mb[spec.Field])
		if spec.Desc {
			return -c
		}
		return c
	})
	return out
}

func cmpAny(a, b any) int {
	fa, oka := asFloat(a)
	fb, okb := asFloat(b)
	if oka && okb {
		return cmp.Compare(fa, fb)
	}
	return cmp.Compare(strings.ToLower(tml.Stringify(a)), strings.ToLower(tml.Stringify(b)))
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x)
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func toFloat(v any) float64 {
	f, _ := asFloat(v)
	return f
}

func chartValues(rows []any, field string) []float64 {
	out := make([]float64, 0, len(rows))
	for _, r := range rows {
		if field == "" {
			if f, ok := asFloat(r); ok {
				out = append(out, f)
			} else {
				out = append(out, math.NaN())
			}
			continue
		}
		if m, ok := r.(map[string]any); ok {
			if f, ok := asFloat(m[field]); ok {
				out = append(out, f)
				continue
			}
		}
		out = append(out, math.NaN())
	}
	return out
}

func chartLabels(rows []any, field string) []string {
	if field == "" {
		return nil
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		if m, ok := r.(map[string]any); ok {
			out[i] = tml.Stringify(m[field])
		}
	}
	return out
}

func chartRowRoles(rows []any) ([]plot.Role, []plot.LegendItem) {
	roles := make([]plot.Role, len(rows))
	seen := map[string]bool{}
	var legend []plot.LegendItem
	for i, r := range rows {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		rs := strings.TrimSpace(tml.Stringify(m["role"]))
		if rs == "" {
			continue
		}
		role := plot.Role(rs)
		roles[i] = role
		series := strings.TrimSpace(tml.Stringify(m["series"]))
		if series != "" && !seen[series] {
			seen[series] = true
			legend = append(legend, plot.LegendItem{Label: series, Role: role})
		}
	}
	return roles, legend
}

func chartGrid(rows []any, xf, yf, vf string) ([][]float64, []string, []string) {
	var rowL, colL []string
	rowIdx := map[string]int{}
	colIdx := map[string]int{}
	type cell struct {
		r, c int
		v    float64
	}
	var cells []cell
	for _, item := range rows {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		xk := tml.Stringify(m[xf])
		yk := tml.Stringify(m[yf])
		ci, ok := colIdx[xk]
		if !ok {
			ci = len(colL)
			colIdx[xk] = ci
			colL = append(colL, xk)
		}
		ri, ok := rowIdx[yk]
		if !ok {
			ri = len(rowL)
			rowIdx[yk] = ri
			rowL = append(rowL, yk)
		}
		v := math.NaN()
		if f, ok := asFloat(m[vf]); ok {
			v = f
		}
		cells = append(cells, cell{r: ri, c: ci, v: v})
	}
	grid := make([][]float64, len(rowL))
	for i := range grid {
		grid[i] = make([]float64, len(colL))
		for j := range grid[i] {
			grid[i][j] = math.NaN()
		}
	}
	for _, c := range cells {
		grid[c.r][c.c] = c.v
	}
	return grid, rowL, colL
}
