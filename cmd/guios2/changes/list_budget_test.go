package changes

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestReviewFileRowBudget(t *testing.T) {
	rs := NewReviewScreen(ReviewOptions{})
	tt := ui.NewTester(func() { theme.Apply(); rs.View() }, 1152, 744)
	defer tt.Close()
	tt.Frame()
	d := &review.Diff{}
	for i := range 300 {
		d.Files = append(d.Files, review.File{Path: fmt.Sprintf("src/File%03d.go", i), Added: i + 1})
	}
	rs.SetDiff(d)
	tt.Frame()
	before := tt.Stats().Made
	rs.AddNote("src/File000.go", review.SideNew, 1, "", "Check this file.")
	tt.Frame()
	made := tt.Stats().Made - before
	t.Logf("%d nodes", made)
	if made > 100 || !tt.HasText("300 changed files") {
		t.Fatalf("Review made %d nodes", made)
	}
	tt.Scroll(ui.Point{X: 110, Y: 320}, 0, 50000)
	if !tt.HasText("Check this file.") {
		t.Fatal("the note is missing")
	}
	if err := tt.Click("src/File299.go"); err != nil || rs.SelectedFile.Peek() != "src/File299.go" {
		t.Fatalf("last file: %v, %s", err, rs.SelectedFile.Peek())
	}
}
