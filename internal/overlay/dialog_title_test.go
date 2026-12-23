package overlay_test

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"tuios.dev/ui/token"
)

// TestADialogWithNoTitleDrawsNoTab holds a dialog with no title to an empty top
// row: the card look drew its title tab around nothing.
func TestADialogWithNoTitleDrawsNoTab(t *testing.T) {
	if err := theme.Initialize(""); err != nil {
		t.Fatal(err)
	}
	was := chromekit.CurrentLook()
	t.Cleanup(func() { chromekit.SetLook(was) })
	draw := func(title token.Title) string {
		look := token.LookCard
		look.Title = title
		chromekit.SetLook(look)
		out, _ := overlay.Dialog{Width: 30, Body: "Install it?"}.Render(theme.UI())
		return out
	}
	if tab, plain := draw(token.TitleTab), draw(token.TitlePlain); tab != plain {
		t.Fatalf("the dialog draws a tab with no title\ntab   %q\nplain %q", tab, plain)
	}
}
