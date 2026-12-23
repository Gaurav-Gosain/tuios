package snapshot

import (
	"fmt"
	"image/color"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"tuios.dev/vt"
)

func TestThemedPlaceholderReplay(t *testing.T) {
	source := vt.New(20, 4)
	defer func() { _ = source.Close() }()
	source.SetKittyPlaceholderMode(vt.KittyPlaceholdersKeep)
	fmt.Fprintf(source, "\x1b[38;5;5;58;5;3m%c%c%cX", kitty.Placeholder, kitty.Diacritic(0), kitty.Diacritic(0))
	for _, mode := range []string{"apply", "replay"} {
		t.Run(mode, func(t *testing.T) {
			state := Capture(source, 20, 4, 0, 0)
			dest := vt.New(20, 4)
			defer func() { _ = dest.Close() }()
			dest.SetKittyPlaceholderMode(vt.KittyPlaceholdersKeep)
			pal := [16]color.Color{3: color.RGBA{R: 80, A: 255}, 5: color.RGBA{B: 90, A: 255}}
			dest.SetThemeColors(color.White, color.Black, color.White, pal)
			if mode == "apply" {
				if err := Apply(dest, state); err != nil {
					t.Fatal(err)
				}
			} else if _, err := dest.Write(Replay(state)); err != nil {
				t.Fatal(err)
			}
			c := dest.CellAt(0, 0)
			if !vt.IsKittyPlaceholder(c.Content) || c.Style.Fg != ansi.IndexedColor(5) || c.Style.UnderlineColor != ansi.IndexedColor(3) {
				t.Errorf("restored placeholder: %#v", c)
			}
			if c := dest.CellAt(1, 0); c.Style.Fg != pal[5] || c.Style.UnderlineColor != pal[3] {
				t.Errorf("restored text: %#v", c)
			}
		})
	}
}
