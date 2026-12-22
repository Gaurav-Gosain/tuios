package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestPanePress(t *testing.T) {
	for _, floating := range []bool{false, true} {
		a := &App{hosts: []*host{{}}, floatHere: map[string]bool{"rear": floating}}
		s := &proto.Session{ID: "s", Focus: "front", Panes: []proto.Pane{{ID: "rear", Process: "shell"}, {ID: "front"}}}
		if floating {
			s.Arrange = &proto.Arrange{Float: []string{"rear", "front"}}
		}
		tt := ui.NewTester(func(c *ui.Context) {
			a.paneCard(c, paletteFor(c), ui.TitleBar{}, 0, s, &s.Panes[0], false, false, false, true)
		}, 560, 320)
		tt.Frame()
		r, ok := tt.Find("shell")
		if !ok {
			t.Fatalf("missing title in %q", tt.Texts())
		}
		tt.Press(r.X+r.W/2, r.Y+r.H/2)
		if s.Focus != "rear" {
			t.Errorf("floating=%t: title press left focus on %s", floating, s.Focus)
		}
	}
}
