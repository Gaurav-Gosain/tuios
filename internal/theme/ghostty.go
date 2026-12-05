package theme

import (
	"fmt"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	tint "github.com/lrstanley/bubbletint/v2"
)

// ExportGhostty returns a theme as a Ghostty theme file: the 16 palette
// colours, the background, the foreground, the cursor and the selection
// background.
// Rex and Ghostty both read this form. A colour the theme does not have is
// left out, so the program keeps its own.
func ExportGhostty(id string) ([]byte, error) {
	EnsureRegistry()
	ReloadCustomThemes()
	t, ok := tint.GetTint(id)
	if !ok || t == nil {
		return nil, errfmt.Errorf("%q is not a theme. Run tuios list-themes for the names", id)
	}
	var b strings.Builder
	name := t.DisplayName
	if name == "" {
		name = id
	}
	fmt.Fprintf(&b, "# tuios theme %s (%s), %s\n", name, id, variantOf(t.Dark))
	palette := [16]*tint.Color{
		t.Black, t.Red, t.Green, t.Yellow, t.Blue, t.Purple, t.Cyan, t.White,
		t.BrightBlack, t.BrightRed, t.BrightGreen, t.BrightYellow, t.BrightBlue, t.BrightPurple, t.BrightCyan, t.BrightWhite,
	}
	for i, c := range palette {
		if c != nil {
			fmt.Fprintf(&b, "palette = %d=%s\n", i, ColorToString(c))
		}
	}
	for _, kv := range []struct {
		key string
		c   *tint.Color
	}{
		{"background", t.Bg},
		{"foreground", t.Fg},
		{"cursor-color", t.Cursor},
		{"selection-background", t.SelectionBg},
	} {
		if kv.c != nil {
			fmt.Fprintf(&b, "%s = %s\n", kv.key, ColorToString(kv.c))
		}
	}
	return []byte(b.String()), nil
}
