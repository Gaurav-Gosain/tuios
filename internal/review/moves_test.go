package review

import "testing"

func lines(op string, start int, texts ...string) []Line {
	out := make([]Line, len(texts))
	for i, s := range texts {
		out[i] = Line{Op: op, Text: s}
		if op == OpAdd {
			out[i].New = start + i
		} else {
			out[i].Old = start + i
		}
	}
	return out
}

// TestMarkMovesFindsAMovedFunction: a function cut from the top of a file
// and pasted lower, re-indented, is marked on both ends with the line on the
// other side, and a block re-indented in place is not.
func TestMarkMovesFindsAMovedFunction(t *testing.T) {
	fn := []string{"func helper(a, b int) int {", "\tsum := a + b", "\treturn sum * 2", "}"}
	moved := []string{"\tfunc helper(a, b int) int {", "\t\tsum := a + b", "\t\treturn sum * 2", "\t}"}
	files := []File{{Path: "a.go", Hunks: []Hunk{
		{Lines: lines(OpDelete, 10, fn...)},
		{Lines: append(lines(OpAdd, 40, moved...), Line{Op: OpContext, Old: 50, New: 44, Text: "x"})},
	}}, {Path: "b.go", Hunks: []Hunk{
		{Lines: append(lines(OpDelete, 1, "\tif err != nil {", "\t\treturn err", "\t}"), lines(OpAdd, 1, "if err != nil {", "\treturn err", "}")...)},
	}}}
	MarkMoves(files)
	for i, l := range files[0].Hunks[0].Lines {
		if l.Moved != 40+i || l.MovedPath != "" {
			t.Errorf("removed line %d = moved %d %q, want moved to %d", i, l.Moved, l.MovedPath, 40+i)
		}
	}
	for i, l := range files[0].Hunks[1].Lines[:4] {
		if l.Moved != 10+i {
			t.Errorf("added line %d = moved %d, want moved from %d", i, l.Moved, 10+i)
		}
	}
	for _, l := range files[1].Hunks[0].Lines {
		if l.Moved != 0 {
			t.Errorf("a block re-indented in place is marked moved: %+v", l)
		}
	}
}

func TestMarkMovesAcrossFiles(t *testing.T) {
	block := []string{"type Config struct {", "\tName string", "\tPort int", "}"}
	files := []File{
		{Path: "old.go", Hunks: []Hunk{{Lines: lines(OpDelete, 3, block...)}}},
		{Path: "new.go", Hunks: []Hunk{{Lines: lines(OpAdd, 7, block...)}}},
	}
	MarkMoves(files)
	if l := files[0].Hunks[0].Lines[0]; l.Moved != 7 || l.MovedPath != "new.go" {
		t.Errorf("removed line = moved %d %q, want 7 in new.go", l.Moved, l.MovedPath)
	}
	if l := files[1].Hunks[0].Lines[3]; l.Moved != 6 || l.MovedPath != "old.go" {
		t.Errorf("added line = moved %d %q, want 6 in old.go", l.Moved, l.MovedPath)
	}
}
