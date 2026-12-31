package kit

import (
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/agent"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

func TestSelectPlansFromTheOpenMenuCursor(t *testing.T) {
	f := frame(t, 40, 12, token.TrueColor)
	rec := &agent.Recorder{}
	f.Reporter = rec
	s := Select{ID: hit.Key("size"), Name: "size", Options: []string{"Small", "Medium", "Large"}, Value: 1}
	s.Open()
	s.Update(ui.Key("down"))
	s.Draw(f, cell.Rect{W: 20, H: 1})
	tree := rec.Tree(f)
	if len(tree.Parts) != 1 || tree.Parts[0].Cursor != 2 || tree.Parts[0].Value != "Medium" {
		t.Errorf("Expected Large under the cursor and Medium as the saved value. Got %+v.", tree.Parts)
	}
	events, err := agent.Plan(&tree, agent.Step{Ref: "size", Action: "select", Args: []string{"#1"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		s.Update(ev)
	}
	if s.IsOpen() || s.Value != 1 {
		t.Errorf("Expected the menu to close with Medium. Got index %d and open %t.", s.Value, s.IsOpen())
	}
}
