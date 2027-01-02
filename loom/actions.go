package loom

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"tuios.dev/tml"
)

// SortSpec is the sort of a table: a field, ascending unless Desc.
type SortSpec struct {
	Field string
	Desc  bool
}

func parseSort(s string) (SortSpec, bool) {
	f, dir, has := strings.Cut(s, ":")
	if f == "" || (has && dir != "asc" && dir != "desc") {
		return SortSpec{}, false
	}
	return SortSpec{Field: f, Desc: dir == "desc"}, true
}

// View is the view state of one client: the open tabs, table sorts,
// filters, folded cards, focus, cursor rows, scroll offsets and split
// ratios. Each client keeps its own, so a person and their phone can look at
// different tabs of one surface. Keys are node ids, or node JSON Pointers
// for nodes without one.
type View struct {
	Tabs   map[string]string
	Sort   map[string]SortSpec
	Filter map[string]string
	Fold   map[string]bool
	Focus  string
	// Cursor holds the cursor row of a table or list: the row's key field,
	// or its index when the node names no key.
	Cursor map[string]string
	Scroll map[string]int
	Split  map[string]float64
	// Text holds what was typed into a text field that binds no state
	// path, and Caret the caret of each text field, in runes.
	Text  map[string]string
	Caret map[string]int
	// Page is how many rows a document taller than its surface is
	// scrolled down. PageAnchor is the key of the box at the top of the
	// page and PageRow the row of it there, so the place stays on the same
	// content when a new width reflows the page.
	Page       int
	PageAnchor string
	PageRow    int
}

func newView() *View {
	return &View{Tabs: map[string]string{}, Sort: map[string]SortSpec{}, Filter: map[string]string{},
		Fold: map[string]bool{}, Cursor: map[string]string{}, Scroll: map[string]int{}, Split: map[string]float64{},
		Text: map[string]string{}, Caret: map[string]int{}}
}

// Effect is an action that leaves the document: the host carries it out.
type Effect struct {
	Action string // emit, close, copy, open, pane, say (a Surface shows it itself), or link (a click on a link, or an open action with a web address, for the host to confirm)
	Name   string // emit: the event name; open: the path; pane: the verb; run and refresh: the state path
	Value  any
	// HasValue tells close(null) from close().
	HasValue bool
	Source   string // the JSON Pointer of the node that the person used
}

// Result is what running actions did.
type Result struct {
	Changed []string // JSON Pointers of the state that changed
	View    bool     // the view changed
	Effects []Effect
	Redraw  bool // the look changed, such as the element under the pointer
}

// NewView returns an empty view state, for a host that draws a document
// itself and keeps each client's view as loom does.
func NewView() *View { return newView() }

// RunActions runs the actions of one attribute, as a click or a key on the
// node at JSON Pointer source runs them in a Surface: set, sort, tab, fold
// and the other local actions change store and view, and emit, close, copy,
// open and pane come back in Result as Effects. It is for a host that draws
// a document with widgets of its own (guios) and keeps loom's semantics:
// the same document does the same thing in both. env supplies event, form
// and the other roots; RunActions adds state.
func RunActions(doc *tml.Node, store *tml.Store, view *View, source string, actions []tml.Action, env *tml.Env) (Result, error) {
	return runActions(doc, store, view, source, actions, env)
}

// ParseSort parses a table's sort attribute: field, field:asc or
// field:desc. ok is false for any other text.
func ParseSort(s string) (spec SortSpec, ok bool) { return parseSort(s) }

// SortRows returns a table's rows sorted by spec, as a Surface sorts them:
// stably, numbers by value, strings without regard to case, and rows that
// lack the field last.
func SortRows(rows []any, spec SortSpec) []any { return sortRows(rows, spec) }

// FilterRows returns the rows that hold text in any field, without regard
// to case, as a Surface filters a table.
func FilterRows(rows []any, text string) []any { return filterRows(rows, text) }

func runActions(doc *tml.Node, store *tml.Store, view *View, source string, actions []tml.Action, env *tml.Env) (Result, error) {
	var res Result
	if env == nil {
		env = &tml.Env{}
	}
	if env.Budget == nil {
		e := *env
		e.Budget = tml.NewBudget()
		env = &e
	}
	vars := map[string]any{}
	maps.Copy(vars, env.Vars)
	evalArg := func(a tml.Action, i int) (any, error) {
		vars["state"] = store.State()
		e := *env
		e.Vars = vars
		return a.Args[i].Eval(&e)
	}
	for _, a := range actions {
		switch a.Name {
		case "set":
			v, err := evalArg(a, 1)
			if err != nil {
				return res, err
			}
			ch, err := store.Set(a.Literal(0), v)
			if err != nil {
				return res, err
			}
			res.Changed = append(res.Changed, ch...)
		case "add":
			v, err := evalArg(a, 2)
			if err != nil {
				return res, err
			}
			ch, err := addRow(store, a.Literal(0), a.Literal(1), v)
			if err != nil {
				return res, err
			}
			res.Changed = append(res.Changed, ch...)
		case "remove":
			ch, err := removeRows(store, a.Literal(0), a.Literal(1))
			if err != nil {
				return res, err
			}
			res.Changed = append(res.Changed, ch...)
		case "tally":
			ch, err := tally(store, a, env.Now, func(i int) (any, error) { return evalArg(a, i) })
			if err != nil {
				return res, err
			}
			res.Changed = append(res.Changed, ch...)
		case "toggle":
			ptr, _ := tml.PathPointer(a.Literal(0))
			ch, err := store.Set(a.Literal(0), !tml.Truthy(store.Get(ptr)))
			if err != nil {
				return res, err
			}
			res.Changed = append(res.Changed, ch...)
		case "tab":
			id := a.Literal(0)
			tab, ptr := doc.Find(id)
			if tab == nil || tab.Type != "tab" {
				return res, fmt.Errorf("tab(%q): no tab has that id", id)
			}
			tabs := doc.At(parentPointer(ptr))
			if tabs == nil {
				return res, fmt.Errorf("tab(%q): the tab is not in tabs", id)
			}
			if p := tabs.AttrString("value"); p != "" {
				ch, err := store.Set(p, id)
				if err != nil {
					return res, err
				}
				res.Changed = append(res.Changed, ch...)
			} else {
				view.Tabs[nodeKey(tabs, parentPointer(ptr))] = id
				res.View = true
			}
		case "sort":
			field := a.Literal(0)
			var table *tml.Node
			var tptr string
			if len(a.Args) == 2 {
				table, tptr = doc.Find(field)
				field = a.Literal(1)
			} else {
				table, tptr = nearest(doc, source, "table")
			}
			if table == nil || table.Type != "table" {
				return res, fmt.Errorf("sort(%q): no table to sort", field)
			}
			key := nodeKey(table, tptr)
			cur, ok := view.Sort[key]
			if !ok {
				cur, _ = parseSort(table.AttrString("sort"))
			}
			if cur.Field == field {
				cur.Desc = !cur.Desc
			} else {
				cur = SortSpec{Field: field}
			}
			view.Sort[key] = cur
			res.View = true
		case "filter":
			v, err := evalArg(a, 1)
			if err != nil {
				return res, err
			}
			view.Filter[a.Literal(0)] = tml.Stringify(v)
			res.View = true
		case "fold":
			id := a.Literal(0)
			cur, ok := view.Fold[id]
			if !ok {
				if n, _ := doc.Find(id); n != nil {
					v, _ := n.Attr("fold")
					cur = v.Kind == tml.KindBool && v.Bool
				}
			}
			view.Fold[id] = !cur
			res.View = true
		case "focus":
			view.Focus = a.Literal(0)
			res.View = true
		default:
			eff := Effect{Action: a.Name, Source: source}
			valueArg := 0
			switch a.Name {
			case "emit", "open", "pane", "refresh", "run":
				eff.Name = a.Literal(0)
				valueArg = 1
			}
			if a.Name == "open" {
				if strings.HasPrefix(eff.Name, "https://") || strings.HasPrefix(eff.Name, "http://") {
					eff.Action, eff.Value, eff.HasValue = "link", eff.Name, true
				}
				eff.Name = strings.TrimPrefix(eff.Name, "file:")
			}
			if valueArg < len(a.Args) {
				v, err := evalArg(a, valueArg)
				if err != nil {
					return res, err
				}
				eff.Value, eff.HasValue = v, true
			}
			res.Effects = append(res.Effects, eff)
		}
	}
	return res, nil
}

func rowsAt(store *tml.Store, path string) (string, []any, error) {
	ptr, err := tml.PathPointer(path)
	if err != nil {
		return "", nil, err
	}
	rows, _ := store.Get(ptr).([]any)
	return ptr, rows, nil
}

func addRow(store *tml.Store, path, field string, v any) ([]string, error) {
	if s, ok := v.(string); ok {
		v = strings.TrimSpace(s)
	}
	if v == nil || v == "" {
		return nil, nil
	}
	ptr, rows, err := rowsAt(store, path)
	if err != nil {
		return nil, err
	}
	row := map[string]any{field: v}
	if rows == nil {
		return store.SetAt(ptr, []any{row})
	}
	return store.SetAt(ptr+"/-", row)
}

func removeRows(store *tml.Store, path, field string) ([]string, error) {
	ptr, rows, err := rowsAt(store, path)
	if err != nil {
		return nil, err
	}
	left := slices.DeleteFunc(slices.Clone(rows), func(r any) bool {
		m, _ := r.(map[string]any)
		return tml.Truthy(m[field])
	})
	if len(left) == len(rows) {
		return nil, nil
	}
	return store.SetAt(ptr, left)
}

func tally(store *tml.Store, a tml.Action, clock func() time.Time, arg func(int) (any, error)) ([]string, error) {
	by, err := arg(3)
	if err != nil {
		return nil, err
	}
	n, ok := by.(float64)
	if !ok {
		return nil, fmt.Errorf("tally: the fourth value must be a number")
	}
	at := ""
	if len(a.Args) > 4 {
		v, err := arg(4)
		if err != nil {
			return nil, err
		}
		if at = tml.Stringify(v); at == "" {
			return nil, fmt.Errorf("tally: the label is empty")
		}
	}
	if clock == nil {
		clock = time.Now
	}
	ptr, err := tml.PathPointer(a.Literal(0))
	if err != nil {
		return nil, err
	}
	rows, _ := store.Get(ptr).([]any)
	i, row, found, ok := tml.Tally(rows, a.Literal(1), a.Literal(2), at, n, clock())
	if !ok {
		return nil, fmt.Errorf("tally(%q): the labels are not times, so there is no row for now", a.Literal(0))
	}
	v, err := json.Marshal(row)
	if err != nil {
		return nil, err
	}
	op := tml.Op{Op: "add", Path: ptr + "/" + strconv.Itoa(i), Value: v}
	switch {
	case found:
		op.Op = "replace"
	case rows == nil:
		op.Path, op.Value = ptr, append(append([]byte{'['}, v...), ']')
	}
	return store.Apply([]tml.Op{op})
}

func parentPointer(ptr string) string {
	i := strings.LastIndex(ptr, "/children/")
	if i < 0 {
		return ""
	}
	return ptr[:i]
}

func nearest(doc *tml.Node, ptr, typ string) (*tml.Node, string) {
	for p := ptr; ; p = parentPointer(p) {
		if n := doc.At(p); n != nil && n.Type == typ {
			return n, p
		}
		if p == "" {
			break
		}
	}
	var found *tml.Node
	var at string
	count := 0
	doc.Walk(func(n *tml.Node, p string) bool {
		if n.Type == typ {
			found, at = n, p
			count++
		}
		return true
	})
	if count == 1 {
		return found, at
	}
	return nil, ""
}

func nodeKey(n *tml.Node, ptr string) string {
	if id := n.ID(); id != "" {
		return id
	}
	return ptr
}

type sortKey struct {
	num    float64
	text   string
	none   bool
	number bool
}

func sortRows(rows []any, spec SortSpec) []any {
	keys := make([]sortKey, len(rows))
	order := make([]int32, len(rows))
	numbers := true
	field := func(i int) any {
		m, _ := rows[i].(map[string]any)
		return m[spec.Field]
	}
	for i := range rows {
		order[i] = int32(i)
		switch x := field(i).(type) {
		case nil:
			keys[i].none = true
		case float64:
			keys[i].num, keys[i].number = x, true
		default:
			numbers = false
		}
	}
	if !numbers {
		for i := range rows {
			v := field(i)
			if str, ok := v.(string); ok {
				v = strings.ToLower(str)
			}
			keys[i].text = tml.Stringify(v)
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := &keys[order[i]], &keys[order[j]]
		if a.none || b.none {
			return !a.none && b.none
		}
		c := 0
		if a.number && b.number {
			c = cmp.Compare(a.num, b.num)
		} else {
			c = strings.Compare(a.text, b.text)
		}
		if spec.Desc {
			return c > 0
		}
		return c < 0
	})
	out := append([]any(nil), rows...)
	for i, at := range order {
		out[i] = rows[at]
	}
	return out
}

func filterRows(rows []any, text string) []any {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return rows
	}
	var out []any
	for _, r := range rows {
		if rowContains(r, text) {
			out = append(out, r)
		}
	}
	return out
}

func rowContains(v any, text string) bool {
	switch x := v.(type) {
	case map[string]any:
		for _, e := range x {
			if rowContains(e, text) {
				return true
			}
		}
		return false
	case []any:
		for _, e := range x {
			if rowContains(e, text) {
				return true
			}
		}
		return false
	}
	return strings.Contains(strings.ToLower(tml.Stringify(v)), text)
}
