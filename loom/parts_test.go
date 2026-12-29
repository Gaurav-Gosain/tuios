package loom

import (
	"testing"

	"tuios.dev/tml"
)

func TestPartsNameWhatIsUnderACell(t *testing.T) {
	doc, _, err := tml.Check([]byte(`<tml version="1">
  <state>{"rows": ["a", "b"]}</state>
  <data bind="state.x" cmd="true"/>
  <col gap="1">
    <row gap="2"><card title="One" w="20"><text>in</text></card><text>beside</text></row>
    <text each="state.rows">{item}</text>
    <tabs><tab id="a" title="A"><text>open</text></tab><tab id="b" title="B"><heading>closed</heading></tab></tabs>
  </col>
</tml>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(doc, &Options{App: true})
	if err != nil {
		t.Fatal(err)
	}
	if s.Parts() != nil {
		t.Error("parts before the first render")
	}
	s.Render(40, 16)
	const col = "/children/1"
	for _, tc := range []struct {
		x, y int
		ptr  string
		copy int
	}{
		{0, 0, col + "/children/0/children/0", 0},
		{3, 1, col + "/children/0/children/0/children/0", 0},
		{21, 0, col + "/children/0", 0},
		{23, 0, col + "/children/0/children/1", 0},
		{0, 4, col + "/children/1", 0},
		{0, 6, col + "/children/1", 1},
		{0, 11, col + "/children/2/children/0/children/0", 0},
	} {
		p, ok := s.PartAt(tc.x, tc.y)
		if !ok || p.Pointer != tc.ptr || p.Copy != tc.copy {
			t.Errorf("at %d,%d: %+v %v, want %s copy %d\n%s", tc.x, tc.y, p, ok, tc.ptr, tc.copy, s.Render(40, 16))
		}
	}
	if _, ok := s.PartAt(40, 0); ok {
		t.Error("a part outside the surface")
	}
	for _, p := range s.Parts() {
		if n := doc.At(p.Pointer); n == nil || n.Type != p.Kind {
			t.Errorf("%q is not a %s", p.Pointer, p.Kind)
		}
		if p.Kind == "heading" {
			t.Error("a part of a closed tab")
		}
	}
}

func TestTableCellAt(t *testing.T) {
	doc, _, err := tml.Check([]byte(`<tml version="1"><col pad="1 2"><table id="grades" sort="mark:desc" rows='[{"name":"June","mark":5},{"name":"May","mark":6},{"name":"June","mark":8}]'><column field="name" w="fill"/><column field="mark" align="right"/></table></col></tml>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := s.TableCellAt(2, 2); ok {
		t.Fatal("Found a cell before rendering.")
	}
	s.view.Filter["grades"] = "June"
	for _, w := range []int{60, 30} {
		s.Render(w, 8)
		for _, tc := range []struct {
			x, y, row int
			field     string
		}{
			{1, 2, 0, ""}, {2, 1, 0, ""}, {2, 2, 2, "name"}, {w - 3, 2, 2, "mark"}, {w - 3, 3, 0, "mark"}, {w - 3, 4, 0, ""}, {w, 2, 0, ""},
		} {
			r, f, ok := s.TableCellAt(tc.x, tc.y)
			if r != tc.row || f != tc.field || ok != (tc.field != "") {
				t.Fatalf("at (%d,%d) got %d %q %v\n%s", tc.x, tc.y, r, f, ok, s.Debug())
			}
		}
	}
}
