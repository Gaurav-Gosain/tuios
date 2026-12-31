package agents

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func TestCompactConversationHint(t *testing.T) {
	c := New("Local", nil)
	defer c.Close()
	tt := ui.NewTester(func() { theme.Apply(); c.View() }, 444, 342)
	defer tt.Close()
	tt.Frame()
	r, ok := tt.Find("Conversations appear here when an agent starts.")
	if !ok || r.X+r.W > 444-theme.PaneOuter-10 {
		t.Fatalf("conversation hint %v", r)
	}
}
