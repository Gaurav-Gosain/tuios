package snapshot

import (
	"fmt"
	"image/color"
	"testing"

	"github.com/charmbracelet/x/ansi/kitty"

	"tuios.dev/vt"
)

func TestThemedPlaceholderReplay(t *testing.T) {
	pal := [16]color.Color{3: color.RGBA{R: 80, A: 255}, 5: color.RGBA{B: 90, A: 255}}
	source := vt.New(20, 4)
	defer func() { _ = source.Close() }()
	source.SetKittyPlaceholderMode(vt.KittyPlaceholdersKeep)
	fmt.Fprintf(source, "\x1b[38;5;5;58;5;3m%c%c%cX", kitty.Placeholder, kitty.Diacritic(0), kitty.Diacritic(0))
	source.SetThemeColors(color.White, color.Black, color.White, pal)
	fmt.Fprint(source, "\x1b[35;58;5;3m\x1b7")
	for _, mode := range []string{"apply", "replay"} {
		t.Run(mode, func(t *testing.T) {
			state := Capture(source, 20, 4, 0, 0)
			dest := vt.New(20, 4)
			defer func() { _ = dest.Close() }()
			dest.SetKittyPlaceholderMode(vt.KittyPlaceholdersKeep)
			dest.SetThemeColors(color.White, color.Black, color.White, pal)
			if mode == "apply" {
				if err := Apply(dest, state); err != nil {
					t.Fatal(err)
				}
			} else if _, err := dest.Write(Replay(state)); err != nil {
				t.Fatal(err)
			}
			check := func(x int) {
				t.Helper()
				c := dest.CellAt(x, 0)
				id, ok := vt.KittyPlaceholderImageID(c.Content, c.Style.Fg)
				p, _ := vt.KittyPlaceholderImageID(c.Content, c.Style.UnderlineColor)
				if !vt.IsKittyPlaceholder(c.Content) || !ok || id != 5 || p != 3 {
					t.Errorf("column %d: image %d, placement %d", x, id, p)
				}
				if c := dest.CellAt(x+1, 0); c.Style.Fg != pal[5] || c.Style.UnderlineColor != pal[3] {
					t.Errorf("restored text: %#v", c)
				}
			}
			check(0)
			fmt.Fprintf(dest, "%cX", kitty.Placeholder)
			check(2)
			fmt.Fprintf(dest, "\x1b[0m\x1b8%cX", kitty.Placeholder)
			check(2)
		})
	}
}
