package phone

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
)

func TestLargeTableSaysWhatIsMissing(t *testing.T) {
	for _, tc := range []struct {
		text string
		cut  bool
	}{
		{"a,b\n1,2", false},
		{strings.Repeat("a,", 200) + "z\n1,2", true},
		{strings.Repeat("x,y,z\n", mostCells/3+1), true},
	} {
		v := (&App{}).readMore("studio", "sales.csv", files.View{Kind: "text", Text: tc.text})
		total := 0
		for _, row := range v.cells {
			total += len(row)
		}
		if len(v.cells) < 2 || total > mostCells || len(v.cells[0]) > 200 || v.Capped != tc.cut {
			t.Errorf("The table has %d cells. The partial view flag is %t.", total, v.Capped)
		}
	}
}
