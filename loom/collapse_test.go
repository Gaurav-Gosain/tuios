package loom

import (
	"strings"
	"testing"
)

const collapseDoc = `<tml version="1">
  <col>
    <row id="bar" gap="2">
      <text id="branch">main</text>
      <text id="files" collapse="3">3 files changed</text>
      <text id="age" collapse="1">updated 2m ago</text>
      <text id="build" collapse="2">build 412</text>
      <spacer/>
      <text id="state">ready</text>
    </row>
    <row gap="1">
      <text id="t1" collapse="1">aaaa</text>
      <text id="t2" collapse="1">bbbb</text>
      <text id="t3">cccc</text>
    </row>
  </col>
</tml>`

// TestCollapse checks the order a row drops its collapse children in: the
// lowest number first, the rightmost of equal numbers first, and only as many
// as the width needs. A dropped child takes no cells and no gap.
func TestCollapse(t *testing.T) {
	const ties = `<tml version="1"><row gap="1"><text id="t1" collapse="1">aaaa</text><text id="t2" collapse="1">bbbb</text><text id="t3">cccc</text></row></tml>`
	cases := []struct {
		doc     string
		w       int
		shown   map[string]Rect
		dropped []string
	}{
		{collapseDoc, 60, map[string]Rect{"branch": rect(0, 0, 4, 1), "files": rect(6, 0, 15, 1), "age": rect(23, 0, 14, 1), "build": rect(39, 0, 9, 1), "state": rect(55, 0, 5, 1)}, nil},
		{collapseDoc, 40, map[string]Rect{"branch": rect(0, 0, 4, 1), "files": rect(6, 0, 15, 1), "state": rect(35, 0, 5, 1)}, []string{"age", "build"}},
		{collapseDoc, 24, map[string]Rect{"branch": rect(0, 0, 4, 1), "state": rect(19, 0, 5, 1)}, []string{"files", "age", "build"}},
		{ties, 14, map[string]Rect{"t1": rect(0, 0, 4, 1), "t2": rect(5, 0, 4, 1), "t3": rect(10, 0, 4, 1)}, nil},
		{ties, 9, map[string]Rect{"t1": rect(0, 0, 4, 1), "t3": rect(5, 0, 4, 1)}, []string{"t2"}},
		{ties, 5, map[string]Rect{"t3": rect(0, 0, 4, 1)}, []string{"t1", "t2"}},
	}
	for _, c := range cases {
		s := mustSurface(t, c.doc)
		s.Render(c.w, strings.Count(c.doc, "<row"))
		for id, want := range c.shown {
			got, ok := s.Rect(id)
			if !ok || got != want {
				t.Errorf("width %d: Rect(%q) = %v %v, want %v\n%s", c.w, id, got, ok, want, s.Debug())
			}
		}
		for _, id := range c.dropped {
			got, ok := s.Rect(id)
			if !ok || !got.Empty() {
				t.Errorf("width %d: Rect(%q) = %v %v, want an empty rect for a dropped node\n%s", c.w, id, got, ok, s.Debug())
			}
		}
	}
}

// TestCollapseGrowsBack checks that a dropped child comes back when the
// surface gets wider again, and that a dropped button leaves the focus order.
func TestCollapseGrowsBack(t *testing.T) {
	s := mustSurface(t, `<tml version="1"><row gap="1"><button id="a">first</button><button id="b" collapse="1">second</button></row></tml>`)
	s.Render(40, 1)
	if r, _ := s.Rect("b"); r.Empty() {
		t.Fatalf("at 40 cells b is dropped:\n%s", s.Debug())
	}
	s.Render(12, 1)
	if r, _ := s.Rect("b"); !r.Empty() {
		t.Fatalf("at 12 cells b is shown at %v:\n%s", r, s.Debug())
	}
	for _, f := range s.focus {
		if f.src.ID() == "b" {
			t.Fatalf("a dropped button is in the focus order")
		}
	}
	s.Render(40, 1)
	if r, _ := s.Rect("b"); r.Empty() {
		t.Fatalf("at 40 cells again b stays dropped:\n%s", s.Debug())
	}
}

func TestRectUnknown(t *testing.T) {
	s := mustSurface(t, collapseDoc)
	if _, ok := s.Rect("bar"); ok {
		t.Fatalf("Rect before the first Render reports a rect")
	}
	s.Render(60, 2)
	if _, ok := s.Rect("nope"); ok {
		t.Fatalf("Rect of an id no node has reports a rect")
	}
	if r, ok := s.Rect("bar"); !ok || r != rect(0, 0, 60, 1) {
		t.Fatalf("Rect(bar) = %v %v", r, ok)
	}
}

// TestDebug pins the format of the layout dump: one line per box, indented
// by depth, with its kind, id, place and size, and its state.
func TestDebug(t *testing.T) {
	s := mustSurface(t, collapseDoc)
	if got := s.Debug(); got != "" {
		t.Fatalf("Debug before the first Render = %q, want empty", got)
	}
	s.Render(24, 2)
	want := strings.Join([]string{
		"tml 0,0 24x2",
		"  col 0,0 24x2",
		"    row#bar 0,0 24x1",
		"      text#branch 0,0 4x1",
		"      text#files 0,0 0x0 collapsed",
		"      text#age 0,0 0x0 collapsed",
		"      text#build 0,0 0x0 collapsed",
		"      spacer 6,0 11x1",
		"      text#state 19,0 5x1",
		"    row 0,1 24x1",
		"      text#t1 0,1 4x1",
		"      text#t2 5,1 4x1",
		"      text#t3 10,1 4x1",
		"",
	}, "\n")
	if got := s.Debug(); got != want {
		t.Fatalf("Debug at 24x2:\n%s\nwant:\n%s", got, want)
	}
}
