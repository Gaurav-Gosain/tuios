package phone

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const smallPatch = "diff --git a/token.go b/token.go\n--- a/token.go\n+++ b/token.go\n@@ -12,3 +12,4 @@ type Token struct {\n func (t Token) Stale() bool {\n-\treturn t.Before(now)\n+\treturn t.After(now)\n+\t_ = t\n }\n\\ No newline at end of file\n"

// TestAPatchAndAStepAreTheSameChange: the page of a file and a chat read one
// change as the same lines, so they draw the same thing.
func TestAPatchAndAStepAreTheSameChange(t *testing.T) {
	f := patchFile(smallPatch)
	if f == nil || f.Path != "token.go" || len(f.Hunks) != 1 {
		t.Fatalf("the patch reads as %+v", f)
	}
	want := []review.Line{
		{Op: review.OpContext, Old: 12, New: 12, Text: "func (t Token) Stale() bool {"},
		{Op: review.OpDelete, Old: 13, Text: "\treturn t.Before(now)"},
		{Op: review.OpAdd, New: 13, Text: "\treturn t.After(now)"},
		{Op: review.OpAdd, New: 14, Text: "\t_ = t"},
		{Op: review.OpContext, Old: 14, New: 15, Text: "}"},
	}
	same := func(x, y review.Line) bool {
		return x.Op == y.Op && x.Old == y.Old && x.New == y.New && x.Text == y.Text
	}
	if got := f.Hunks[0].Lines; !slices.EqualFunc(got, want, same) {
		t.Errorf("the patch has the lines %+v", got)
	}
	step := transcriptview.Hunk{OldStart: 12, NewStart: 12}
	for _, l := range want {
		step.Lines = append(step.Lines, transcriptview.DiffLine{Op: map[string]string{review.OpAdd: "+", review.OpDelete: "-"}[l.Op], Text: l.Text})
	}
	h := stepHunks(&transcriptview.Diff{Hunks: []transcriptview.Hunk{step}})[0]
	if !slices.EqualFunc(h.Lines, want, same) {
		t.Errorf("the step has the lines %+v", h.Lines)
	}
	if got := [2]string{hunkRange(&f.Hunks[0]), hunkRange(&h)}; got != [2]string{"Lines 12 to 15", "Lines 12 to 15"} {
		t.Errorf("the headings are %q", got)
	}
}

// TestOnlyTheChangedWordsAreMarked: in a line that another one stands for, the
// words that differ have a ground of their own.
func TestOnlyTheChangedWordsAreMarked(t *testing.T) {
	f := patchFile(smallPatch)
	words := changedWords(f.Hunks[0].Lines)
	for i, want := range []string{"", "Before", "After", "", ""} {
		got := ""
		for _, r := range words[i] {
			got += f.Hunks[0].Lines[i].Text[r.Start:r.End]
		}
		if got != want {
			t.Errorf("line %d marks %q, want %q", i, got, want)
		}
	}
	for i, l := range f.Hunks[0].Lines {
		text := ""
		for _, x := range inkFile(f)[0][i] {
			text += x.Text
		}
		if len(text) < len(l.Text) {
			t.Errorf("line %d shows %q of %q", i, text, l.Text)
		}
	}
}
