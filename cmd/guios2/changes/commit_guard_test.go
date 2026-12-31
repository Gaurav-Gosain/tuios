package changes

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func TestCommitNeedsPreview(t *testing.T) {
	rs := NewReviewScreen(ReviewOptions{})
	rs.SetDiff(sampleReviewDiff())
	tt := ui.NewTester(func() { theme.Apply(); rs.View() }, 1100, 760)
	defer tt.Close()
	tt.Frame()
	rs.OpenShip()
	tt.Frame()
	if !tt.HasText("Commit message") || tt.HasText("Confirm commit") {
		t.Fatalf("commit without a preview: %v", tt.Texts())
	}
}
