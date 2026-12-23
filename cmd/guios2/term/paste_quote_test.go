package term

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
)

// TestAPasteFollowsTheDialectOfItsPane: a pane with no known program gets the
// form that every shell reads the same way.
func TestAPasteFollowsTheDialectOfItsPane(t *testing.T) {
	if d := (&Pane{ID: "p1"}).dialect(); d != pastequote.Unknown && d != pastequote.Windows {
		t.Errorf("a pane with no hooks has dialect %d", d)
	}
	p := &Pane{ID: "p1", hooks: &Hooks{Dialect: func(id string) pastequote.Dialect {
		if id != "p1" {
			t.Errorf("asked about pane %q", id)
		}
		return pastequote.Agent
	}}}
	if d := p.dialect(); d != pastequote.Agent {
		t.Errorf("the pane has dialect %d, want the one of its program", d)
	}
}
