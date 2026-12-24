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

func TestSnapshotPenColorEncoding(t *testing.T) {
	pal := [16]color.Color{5: color.RGBA{B: 90, A: 255}}
	source := vt.NewEmulator(20, 4)
	defer func() { _ = source.Close() }()
	source.SetThemeColors(color.White, color.Black, color.White, pal)
	fmt.Fprint(source, "\x1b[35m\x1b7\x1b[38;5;5m")

	dest := vt.NewEmulator(20, 4)
	defer func() { _ = dest.Close() }()
	dest.SetThemeColors(color.White, color.Black, color.White, pal)
	if err := Apply(dest, Capture(source, 20, 4, 0, 0)); err != nil {
		t.Fatal(err)
	}
	state := Capture(dest, 20, 4, 0, 0)
	if got := state.Pen.FgColor; got != "i5" {
		t.Errorf("active pen = %q, want i5", got)
	}
	if got := state.SavedCursor.Pen.FgColor; got != "a5" {
		t.Errorf("saved pen = %q, want a5", got)
	}
}

func TestSnapshotPenWithGuestPalette(t *testing.T) {
	source := vt.New(20, 4)
	defer func() { _ = source.Close() }()
	fmt.Fprint(source, "\x1b]4;5;#123456\a\x1b]4;3;#abcdef\a\x1b[35;58;5;3m\x1b7")
	state := Capture(source, 20, 4, 0, 0)
	for _, pen := range []*StyleState{state.Pen, state.SavedCursor.Pen} {
		if pen.FgColor != "#123456" || pen.UlColor != "#abcdef" {
			t.Errorf("pen for older clients = %#v", pen)
		}
	}

	dest := vt.New(20, 4)
	defer func() { _ = dest.Close() }()
	dest.SetKittyPlaceholderMode(vt.KittyPlaceholdersKeep)
	if err := Apply(dest, state); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"", "\x1b[0m\x1b8"} {
		fmt.Fprintf(dest, "%s%cX", prefix, kitty.Placeholder)
		mark, text := dest.CellAt(0, 0), dest.CellAt(1, 0)
		id, _ := vt.KittyPlaceholderImageID(mark.Content, mark.Style.Fg)
		placement, _ := vt.KittyPlaceholderImageID(mark.Content, mark.Style.UnderlineColor)
		if id != 5 || placement != 3 {
			t.Errorf("after %q: image %d, placement %d", prefix, id, placement)
		}
		if colorToWire(text.Style.Fg) != "#123456" || colorToWire(text.Style.UnderlineColor) != "#abcdef" {
			t.Errorf("after %q: text = %#v", prefix, text)
		}
	}
}
