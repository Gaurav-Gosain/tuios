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
