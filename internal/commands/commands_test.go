package commands

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestTable(t *testing.T) {
	ids, names, menus := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, c := range slices.Concat(All(), Desktop()) {
		if c.ID == "" || c.Name == "" || c.Group == "" {
			t.Errorf("row %d is not complete: %+v", i, c)
		}
		if ids[c.ID] || names[c.Name] || c.Menu != "" && menus[c.Menu] {
			t.Errorf("row %q uses an id, a name or a menu id that another row has", c.ID)
		}
		ids[c.ID], names[c.Name], menus[c.Menu] = true, true, true
		if strings.ContainsAny(c.Name, "…—") {
			t.Errorf("row %q: use plain text in %q", c.ID, c.Name)
		}
	}
	for _, c := range All() {
		if c.Action != "" && config.CanonicalAction(c.Action) == "" {
			t.Errorf("row %q names no action", c.ID)
		}
	}
	for id := range config.GUIMenuIDs() {
		if Lookup(id) == nil {
			t.Errorf("the guios menu command %q has no name in the table", id)
		}
	}
}

// A row that its other words find before its name still shows which letters of
// the name match. Negative control: with Positions kept only from the first
// hit of a row, the long name has none.
func TestRankMarksTheNameOfARowItsOtherWordsFind(t *testing.T) {
	names := []string{"Split right, and run the focused pane's ssh", "Rotate"}
	also := []string{"split", "split"}
	hits := Rank("split", Rows{
		Len:   len(names),
		Name:  func(i int) string { return names[i] },
		Also:  func(i int) string { return also[i] },
		Group: func(int) string { return "" },
	})
	if len(hits) != 2 {
		t.Fatalf("got %d rows, want 2", len(hits))
	}
	for _, h := range hits {
		if want := 5 * (1 - h.Index); len(h.Positions) != want {
			t.Errorf("%q has %d marked letters, want %d", names[h.Index], len(h.Positions), want)
		}
	}
}
