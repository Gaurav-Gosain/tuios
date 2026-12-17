package behavior

import (
	"slices"
	"strings"
	"testing"
)

type pathTree map[string][]string

func (p pathTree) Roots(out []string) []string              { return append(out, p[""]...) }
func (p pathTree) Children(k string, out []string) []string { return append(out, p[k]...) }
func (p pathTree) Branch(k string) bool                     { _, ok := p[k]; return ok }

var sample = pathTree{
	"":         {"ui", "cell", "go.mod"},
	"ui":       {"ui/kit", "ui/token"},
	"ui/kit":   {"ui/kit/list.go", "ui/kit/tree.go"},
	"ui/token": {"ui/token/fit.go"},
	"cell":     {"cell/cell.go"},
}

func treeKeys(t *Tree[string]) string {
	var b strings.Builder
	for _, r := range t.Rows() {
		b.WriteString(strings.Repeat(".", r.Depth))
		b.WriteString(r.Key[strings.LastIndexByte(r.Key, '/')+1:])
		if r.Open {
			b.WriteString("-")
		} else if r.Branch {
			b.WriteString("+")
		}
		b.WriteByte(' ')
	}
	return strings.TrimSpace(b.String())
}

func TestTreeFold(t *testing.T) {
	var tr Tree[string]
	tr.Build(sample)
	if got := treeKeys(&tr); got != "ui+ cell+ go.mod" {
		t.Fatalf("closed: %q", got)
	}
	if !tr.Right() || !tr.Stale() {
		t.Fatal("right on a closed branch did not open it")
	}
	tr.Build(sample)
	if got := treeKeys(&tr); got != "ui- .kit+ .token+ cell+ go.mod" {
		t.Fatalf("open ui: %q", got)
	}
	tr.Right()
	if r, _ := tr.Current(); r.Key != "ui/kit" {
		t.Fatalf("right on an open branch: cursor on %q", r.Key)
	}
	tr.Right()
	tr.Build(sample)
	tr.Right()
	if r, _ := tr.Current(); r.Key != "ui/kit/list.go" || r.Depth != 2 {
		t.Fatalf("cursor on %+v", r)
	}
	tr.Left()
	if r, _ := tr.Current(); r.Key != "ui/kit" {
		t.Fatalf("left on a leaf: cursor on %q", r.Key)
	}
	tr.Move(1)
	tr.Select("ui")
	tr.Left()
	tr.Build(sample)
	if got := treeKeys(&tr); got != "ui+ cell+ go.mod" {
		t.Fatalf("closed again: %q", got)
	}
	if !tr.IsOpen("ui/kit") {
		t.Fatal("closing a parent forgot the open child")
	}
}

func TestTreeCursorKeepsKey(t *testing.T) {
	var tr Tree[string]
	tr.SetOpen("cell", true)
	tr.Build(sample)
	tr.Select("cell/cell.go")
	tr.SetOpen("ui", true)
	tr.Build(sample)
	if r, _ := tr.Current(); r.Key != "cell/cell.go" {
		t.Fatalf("cursor moved to %q", r.Key)
	}
	tr.SetOpen("cell", false)
	tr.Build(sample)
	if tr.Cursor >= tr.Len() {
		t.Fatalf("cursor %d past %d rows", tr.Cursor, tr.Len())
	}
}

func TestTreeShape(t *testing.T) {
	var tr Tree[string]
	for _, k := range []string{"ui", "ui/kit", "cell"} {
		tr.SetOpen(k, true)
	}
	tr.SetOpen("go.mod", true)
	tr.Build(sample)
	var last []string
	for _, r := range tr.Rows() {
		if r.Last {
			last = append(last, r.Key)
		}
		if r.Key == "go.mod" && r.Open {
			t.Fatal("a leaf shows open")
		}
	}
	want := []string{"ui/kit/tree.go", "ui/token", "cell/cell.go", "go.mod"}
	if !slices.Equal(last, want) {
		t.Fatalf("last rows %v, want %v", last, want)
	}
	i := slices.IndexFunc(tr.Rows(), func(r TreeRow[string]) bool { return r.Key == "ui/kit/list.go" })
	if !tr.Under(i, 0) || tr.Under(i, 5) {
		t.Fatal("Under is wrong")
	}
}

func BenchmarkTreeBuild(b *testing.B) {
	var tr Tree[string]
	for k := range sample {
		tr.SetOpen(k, true)
	}
	tr.Build(sample)
	b.ReportAllocs()
	for b.Loop() {
		tr.Build(sample)
	}
}
