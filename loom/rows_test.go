package loom

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"tuios.dev/tml"
)

const rowState = `<state>{"more": true, "pick": 1, "y": "hello", "rows": [
  {"x": "a", "on": true, "n": [1, 2], "subs": [{"t": "one", "z": ["p"]}, {"t": "two", "z": []}]},
  {"x": "b", "on": false, "n": [3], "subs": []},
  {"x": "c", "on": true, "n": [], "subs": [{"t": "three", "z": ["q", "r"]}]},
  {"x": "d", "on": false, "n": [4, 5], "subs": []}], "cols": [{"v": 1}, {"v": 2}, {"v": 3}]}</state>`

var rowDocs = []string{
	`<col>
  <text>{len(state.rows)} rows</text>
  <row each="state.rows" as="r" key="r.x" gap="1">
    <text>{r.x}</text>
    <text if="r.on">on {state.y}</text>
    <badge show="r.on">{r.x}</badge>
    <text each="r.n" as="k">-{k}</text>
    <button key="d" on-press="set('pick', len(r.x))">Flip</button>
  </row>
  <text>{state.rows[0].x} end</text>
</col>`,
	`<col gap="1">
  <card each="state.rows" as="r" title="{r.x}" fold="false">
    <row each="r.subs" as="u"><text>{r.x} {u.t}</text><text each="u.z" as="q">{q}{u.t}</text></row>
    <list items="r.subs" as="u" select="single"><text>{u.t} {state.pick}</text></list>
  </card>
  <grid cols="2"><text each="state.cols" as="c">{c.v} {state.rows[c.v].x}</text></grid>
</col>`,
	`<col>
  <scroll h="6"><text each="state.rows" as="r" if="r.on">{r.x}</text><row each="state.rows" as="r"><text>{r.x}</text><table rows="r.subs"><column field="t" title="T"/></table></row></scroll>
  <list items="state.rows" as="r" select="single" id="l" h="5">
    <text>{r.x}</text>
    <text each="state.cols" as="c">{c.v}{r.x}</text>
    <text if="r.on">{r.x} is on</text>
  </list>
  <list items="state.rows"><text>{item.x}</text><row each="item.subs" as="u"><text>{u.t} of {item.x}</text></row></list>
</col>`,
	`<col>
  <row><col each="state.rows" as="r"><text>{r.x}</text><text each="state.cols" as="r">{r.v}</text></col></row>
  <form id="f"><input name="x" label="X" bind="state.y"/><text each="state.rows" as="r">{r.x} {form.x}</text></form>
  <tabs id="t"><tab id="a" title="A"><text each="state.rows" as="r">{r.x}</text></tab><tab id="b" title="B"><text>{state.y}</text></tab></tabs>
  <list each="state.cols" as="c" items="state.rows"><text>{c.x}</text></list>
  <split><text>left</text><list items="state.cols"><text>{item.v}</text></list></split>
  <stack><text each="state.rows" as="r">{r.x}</text></stack>
</col>`,
	`<col>
  <col h="7"><text each="state.rows" as="r">{r.x}</text></col>
  <col each="state.cols" as="c"><list items="state.rows" as="r"><text>{c.v}{r.x}</text></list></col>
  <list items="state.rows" as="r"><col><text each="r.subs" as="u">{u.t}</text></col><text>{r.x}</text></list>
</col>`,
	`<col>
  <form each="state.rows" as="r"><text>{r.x}</text><input name="q" label="Q" value="{r.x}"/><text each="r.n" as="k">{k}{form.q}</text></form>
  <text each="state.cols" as="c" if="c.v > 1">{c.v}</text>
  <card each="state.rows" as="r" title="{r.x}"><list each="r.subs" as="u" items="u.z"><text>{u}</text></list></card>
</col>`,
	`<col>
  <scroll h="5" id="s"><text>{state.y} one two three four five six seven eight nine ten eleven twelve</text><row each="state.rows" as="r"><button on-press="emit('a')">{r.x}</button></row><text>end</text></scroll>
  <scroll h="4" follow="end"><text each="state.rows" as="r">{r.x} {r.n[0]}</text></scroll>
  <list items="state.rows" as="r" select="single" h="4"><text>{r.x}</text><scroll h="2"><text each="r.subs" as="u">{u.t}</text></scroll></list>
  <list items="state.cols" as="c" select="single"><text>{c.v}</text></list>
</col>`,
	`<col>
  <text each="state.rows" as="r">{r.x}</text>
  <modal each="state.rows" as="r" title="{r.x}" open="{r.on}"><text>{r.x}</text></modal>
</col>`,
}

// FuzzIncrementalRows applies random patches, keys and clicks to documents
// that repeat a node for each row. After each step the picture and the tree
// of boxes must match a full redraw of the same state.
func FuzzIncrementalRows(f *testing.F) {
	for doc := range rowDocs {
		for seed := range 32 {
			data := []byte{byte(doc)}
			x := uint32(seed*977 + 13)
			for range 63 {
				x = x*1664525 + 1013904223
				data = append(data, byte(x>>16))
			}
			f.Add(data)
		}
	}
	f.Fuzz(func(t *testing.T, data []byte) { rowSteps(t, data[:min(len(data), 96)]) })
}

func rowSteps(t *testing.T, data []byte) {
	r := &reader{b: data}
	s := mustSurface(t, `<tml version="1">`+rowState+rowDocs[r.pick(len(rowDocs))]+`</tml>`)
	w, h := 50, 40
	s.Render(w, h)
	for r.i < len(r.b) {
		for range 1 + r.pick(2) {
			rowStep(s, r, &w, &h)
		}
		sameAsFresh(t, s, w, h)
		assertReachable(t, s)
		sameTree(t, s)
	}
}

func rowStep(s *Surface, r *reader, w, h *int) {
	list := []string{"/rows", "/rows", "/rows", "/cols"}[r.pick(4)]
	n := len(s.store.Get(list).([]any))
	at := list + "/" + strconv.Itoa(r.pick(max(n, 1)))
	row := fmt.Sprintf(`{"x": "r%d", "v": %d, "on": %t, "n": [%d], "subs": [{"t": "s%d", "z": ["w"]}]}`, r.pick(9), r.pick(4), r.pick(2) == 0, r.pick(9), r.pick(9))
	op := func(op, path, value string) {
		_ = s.Patch([]tml.Op{{Op: op, Path: path, Value: []byte(value)}})
	}
	switch r.pick(20) {
	case 0, 1, 2:
		op("replace", at+"/x", strconv.Quote("z"+strings.Repeat("y", r.pick(9))))
	case 3:
		op("replace", at+"/on", strconv.FormatBool(r.pick(2) == 0))
	case 4:
		op("add", at+"/n/-", strconv.Itoa(r.pick(99)))
	case 5:
		op("add", at+"/subs/0", `{"t": "new", "z": ["k"]}`)
	case 6:
		op("remove", at+"/subs/0", "")
	case 7:
		op("replace", at+"/subs/0/t", strconv.Quote("t"+strconv.Itoa(r.pick(99))))
	case 8:
		op("add", list+"/-", row)
	case 9:
		op("remove", list+"/"+strconv.Itoa(max(n-1, 0)), "")
	case 10:
		op("remove", at, "")
	case 11:
		_ = s.Patch([]tml.Op{{Op: "move", From: at, Path: list + "/0"}})
	case 12:
		op([]string{"replace", "add"}[r.pick(2)], at, row)
	case 13:
		op("replace", []string{"/y", "/pick"}[r.pick(2)], strconv.Itoa(r.pick(9)))
	case 14:
		_, _ = s.Key([]string{"up", "down", "enter", "tab", "d", "space", "right"}[r.pick(7)])
	case 16, 17:
		_, _ = s.Mouse(Mouse{X: r.pick(*w), Y: r.pick(*h), Button: []MouseButton{WheelUp, WheelDown}[r.pick(2)]})
	case 18, 19:
		_, _ = s.Key([]string{"tab", "down", "pgdown", "end", "home", "up", "shift+tab"}[r.pick(7)])
	case 15:
		if r.pick(4) == 0 {
			*w, *h = 20+r.pick(40), 8+r.pick(40)
			return
		}
		_, _ = s.Mouse(Mouse{X: r.pick(*w), Y: r.pick(*h), Button: MouseLeft})
	}
}

func sameTree(t testing.TB, s *Surface) {
	t.Helper()
	f, err := New(s.doc, &s.opts)
	if err != nil {
		t.Fatal(err)
	}
	f.SetPalette(s.pal)
	f.store, f.view = s.store, cloneView(s.view)
	f.Render(s.w, s.h)
	var walk func(a, b *box)
	walk = func(a, b *box) {
		if a.kind != b.kind || a.key != b.key || a.ptr != b.ptr || a.rect != b.rect || a.ground != b.ground || a.hidden != b.hidden || len(a.kids) != len(b.kids) {
			t.Fatalf("box %s %s %v with %d children, fresh %s %s %v with %d", a.kind, a.key, a.rect, len(a.kids), b.kind, b.key, b.rect, len(b.kids))
		}
		x, y := a.scope, b.scope
		for ; x != nil && y != nil; x, y = x.parent, y.parent {
			if x.name != y.name || x.at != y.at || x.index != y.index || x.ident != y.ident || !reflect.DeepEqual(x.value, y.value) {
				t.Fatalf("box %s: row %s %s %v, fresh %s %s %v", a.key, x.name, x.at, x.value, y.name, y.at, y.value)
			}
		}
		for i := range a.kids {
			if a.kids[i].parent != a {
				t.Fatalf("box %s has the wrong parent", a.kids[i].key)
			}
			walk(a.kids[i], b.kids[i])
		}
	}
	walk(s.root, f.root)
}

// TestRowPatchBuildsOneRow checks that a change to one row of a long list
// builds the boxes of that row only.
func TestRowPatchBuildsOneRow(t *testing.T) {
	var rows []string
	for i := range 300 {
		rows = append(rows, fmt.Sprintf(`{"x": "row %d"}`, i))
	}
	for name, body := range map[string]string{
		"each": `<col><row each="state.rows" as="r" key="r.x"><text>{r.x}</text></row></col>`,
		"list": `<list items="state.rows" as="r" select="single"><row><text>{r.x}</text></row></list>`,
	} {
		t.Run(name, func(t *testing.T) {
			s := mustSurface(t, `<tml version="1"><state>{"rows": [`+strings.Join(rows, ",")+`]}</state>`+body+`</tml>`)
			s.Render(40, 20)
			for _, op := range []tml.Op{
				{Op: "replace", Path: "/rows/3/x", Value: []byte(`"new"`)},
				{Op: "add", Path: "/rows/-", Value: []byte(`{"x": "last"}`)},
				{Op: "remove", Path: "/rows/300"},
			} {
				if err := s.Patch([]tml.Op{op}); err != nil {
					t.Fatal(err)
				}
				s.Render(40, 20)
				if op.Op == "replace" && s.stats.cells > 160 {
					t.Errorf("%s %s wrote %d cells of 800", op.Op, op.Path, s.stats.cells)
				}
				if s.stats.built > 2 {
					t.Errorf("%s %s built %d boxes, want the 2 of one row", op.Op, op.Path, s.stats.built)
				}
				sameAsFresh(t, s, 40, 20)
				sameTree(t, s)
			}
		})
	}
}

// TestRowPatchAtTheLimit checks that many changes to the rows of a document
// that is near its limit of repeated nodes still draw every row.
func TestRowPatchAtTheLimit(t *testing.T) {
	for _, body := range []string{
		`<col><row each="state.rows" as="r"><text each="r.n" as="k">{k}{r.x}</text></row></col>`,
		`<list items="state.rows" as="r"><text each="r.n" as="k">{k}{r.x}</text></list>`,
	} {
		doc, _, err := tml.Check([]byte(`<tml version="1">`+rowState+body+`</tml>`), nil)
		if err != nil {
			t.Fatal(err)
		}
		lim := tml.DefaultLimits()
		lim.Each = 12
		s, err := New(doc, &Options{Limits: &lim})
		if err != nil {
			t.Fatal(err)
		}
		s.Render(40, 20)
		for i := range 30 {
			if err := s.Patch([]tml.Op{{Op: "replace", Path: "/rows/" + strconv.Itoa(i%4) + "/x", Value: []byte(strconv.Quote("v" + strconv.Itoa(i)))}}); err != nil {
				t.Fatal(err)
			}
			sameAsFresh(t, s, 40, 20)
			sameTree(t, s)
		}
	}
}

// TestRowsShrinkInPlace checks that a row that goes away leaves no cells
// behind when nothing else on the screen moves.
func TestRowsShrinkInPlace(t *testing.T) {
	for _, body := range []string{
		`<col h="7"><text each="state.rows" as="r">{r.x}</text></col>`,
		`<list h="7" items="state.rows" as="r"><text>{r.x}</text></list>`,
	} {
		s := mustSurface(t, `<tml version="1">`+rowState+body+`</tml>`)
		s.Render(40, 20)
		for range 3 {
			if err := s.Patch([]tml.Op{{Op: "remove", Path: "/rows/" + strconv.Itoa(len(s.store.Get("/rows").([]any))-1)}}); err != nil {
				t.Fatal(err)
			}
			sameAsFresh(t, s, 40, 20)
		}
	}
}

// TestScrollBuildsNothing checks that the wheel over a scroll and the cursor
// keys of a list keep the boxes inside them.
func TestScrollBuildsNothing(t *testing.T) {
	text := ""
	for i := range 300 {
		text += fmt.Sprintf("line %d of a long log\\n", i)
	}
	s := mustSurface(t, `<tml version="1"><state>{"log": "`+text+`", "rows": [{"x": "a"}, {"x": "b"}, {"x": "c"}]}</state><col>
  <scroll h="6"><text>{state.log}</text></scroll>
  <list items="state.rows" as="r" select="single" id="l"><text>{r.x}</text></list>
</col></tml>`)
	s.Render(40, 20)
	step := func(name string, f func() (Result, error)) {
		t.Helper()
		before := rows(s.Render(40, 20))
		if _, err := f(); err != nil {
			t.Fatal(err)
		}
		after := rows(s.Render(40, 20))
		if s.stats.built != 0 {
			t.Errorf("%s built %d boxes, want none", name, s.stats.built)
		}
		if reflect.DeepEqual(before, after) {
			t.Errorf("%s changed nothing on the screen", name)
		}
		sameAsFresh(t, s, 40, 20)
		sameTree(t, s)
	}
	step("the wheel", func() (Result, error) { return s.Mouse(Mouse{X: 3, Y: 3, Button: WheelDown}) })
	step("a cursor key", func() (Result, error) { return s.Key("down") })
}

// TestDefaultFocusLeavesAField folds a card with a click. The card then takes
// the default focus, and the field that had it must be drawn again.
func TestDefaultFocusLeavesAField(t *testing.T) {
	s := mustSurface(t, `<tml version="1"><col><input name="q" label="Q" value="a"/><card id="c" title="c"><text if="false">x</text></card></col></tml>`)
	s.Render(40, 20)
	card, ok := s.Rect("c")
	if !ok {
		t.Fatal("no card on the screen")
	}
	if _, err := s.Mouse(Mouse{X: card.Min.X, Y: card.Min.Y, Button: MouseLeft}); err != nil {
		t.Fatal(err)
	}
	sameAsFresh(t, s, 40, 20)
}
