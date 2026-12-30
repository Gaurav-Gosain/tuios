package overlay_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/ui/token"
)

// TestADialogKeepsARowAboveItsTitle: a dialog with a title has one empty row
// above it when the screen has the room. A tight screen loses that row first,
// then the empty rows round the body, and the dialog never outgrows its room.
func TestADialogKeepsARowAboveItsTitle(t *testing.T) {
	if err := theme.Initialize(""); err != nil {
		t.Fatal(err)
	}
	was := chromekit.CurrentLook()
	t.Cleanup(func() { chromekit.SetLook(was) })
	chromekit.SetLook(token.LookCard)
	for room, want := range map[int]struct{ title, body, height int }{
		30: {1, 3, 6},
		6:  {1, 3, 6},
		5:  {0, 2, 5},
		4:  {0, 1, 3},
	} {
		out, geo := overlay.Dialog{Title: "Send", Width: 30, Body: "Which host?", Room: room}.Render(theme.UIPtr())
		lines := strings.Split(ansi.Strip(out), "\n")
		title := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "Send") })
		body := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "Which host?") })
		if title != want.title || body != want.body || len(lines) != want.height {
			t.Errorf("room %d: title on row %d, body on %d, %d rows, want %+v", room, title, body, len(lines), want)
		}
		if geo.TitleBar.Y0 != title || geo.BodyY != body || geo.Height != len(lines) {
			t.Errorf("room %d: the geometry says title %d, body %d, height %d", room, geo.TitleBar.Y0, geo.BodyY, geo.Height)
		}
	}
}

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
		out, _ := overlay.Dialog{Width: 30, Body: "Install it?"}.Render(theme.UIPtr())
		return out
	}
	if tab, plain := draw(token.TitleTab), draw(token.TitlePlain); tab != plain {
		t.Fatalf("the dialog draws a tab with no title\ntab   %q\nplain %q", tab, plain)
	}
}

func TestFooterHitStaysOnTheHint(t *testing.T) {
	if err := theme.Initialize(""); err != nil {
		t.Fatal(err)
	}
	was := chromekit.CurrentLook()
	t.Cleanup(func() { chromekit.SetLook(was) })
	chromekit.SetLook(token.LookCard)
	dialog := overlay.Dialog{Title: "Quit", Body: "Detach", Width: 40, Hints: []overlay.Hint{{Key: "esc", Label: "cancel"}}}
	for _, room := range []int{5, 6, 7, 30} {
		dialog.Room = room
		out, geo := dialog.Render(theme.UIPtr())
		lines := strings.Split(ansi.Strip(out), "\n")
		row := slices.IndexFunc(lines, func(s string) bool { return strings.Contains(s, "cancel") })
		if row < 0 || len(geo.Hints) != 1 || geo.Hints[0].Rect.Y0 != row || geo.Height != len(lines) || geo.Height > room {
			t.Fatalf("room %d, hint row %d, geometry %+v", room, row, geo)
		}
		if room >= 7 && row != geo.Height-2 {
			t.Errorf("room %d, hint row %d, height %d", room, row, geo.Height)
		}
	}
}
