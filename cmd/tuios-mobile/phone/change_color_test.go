package phone

import (
	"image/color"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func TestDarkCodeOnChangedWords(t *testing.T) {
	for i, tok := range codeColors.Tokens {
		_, dark, ok := tok.Color.Pair()
		if !ok {
			continue
		}
		for _, sign := range []color.Color{appui.Dark.Ok, appui.Dark.Err} {
			tint := col(sign)
			for _, bg := range []color.Color{appui.Dark.Ground, appui.Dark.Pane} {
				under := tint.Alpha(diffMark).Over(tint.Alpha(diffTint).Over(col(bg)))
				if c := contrastOf(dark, under); c < 4.5 {
					t.Errorf("color %d on %v has %.2f to 1", i, bg, c)
				}
			}
		}
	}
}
