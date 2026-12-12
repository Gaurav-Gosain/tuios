package main

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

type mouseProgram struct{ presses int }

func (m *mouseProgram) reports() int { return m.presses }

func gestureRig(t *testing.T) (*App, *mouseProgram, *ui.Tester) {
	t.Helper()
	prog := &mouseProgram{}
	a := &App{hosts: []*host{{conn: connConnecting}}, set: settings.Default()}
	e := &termEntry{}
	s := &proto.Session{ID: "s1", Panes: []proto.Pane{{ID: "p1"}}}
	p := &s.Panes[0]
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Column(c.Key("card")).Grow(1).Bind(a.paneRef("card-p1")).Children(func() {
			ui.Box(c.Key("term")).Fill().Focusable().Bind(a.paneRef("p1")).
				HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputPointerDown && ev.Mods&ui.Shift == 0 {
						prog.presses++
						return true
					}
					return ev.Kind != ui.InputPointerDown
				}).
				ContextMenu(func(m *ui.Menu) { m.Item("Paste") }).
				Children(func() { a.gestureLayer(c, s, p, e) })
		})
	}, 600, 400)
	for range 4 {
		tester.Frame()
	}
	return a, prog, tester
}

func drag(tt *ui.Tester, button int, x0, y0, x1, y1 float32) {
	tt.PressButton(button, x0, y0)
	tt.Frame()
	for i := float32(1); i <= 6; i++ {
		tt.Move(x0+(x1-x0)*i/6, y0+(y1-y0)*i/6)
		tt.Frame()
	}
}

// TestModifierDragsTakeThePaneFromAMouseProgram puts a stand-in for a
// terminal whose program takes the mouse under a pane's gesture layer: it
// takes every press without Shift, as the terminal does when it reports the
// press to the program, and has the terminal's context menu. With Alt held,
// a left drag starts a move and a right drag a resize from the nearest
// corner, and the program gets no pointer report. With Ctrl and Shift, a
// click asks for multi-select. With Ctrl, a right-click opens the pane's
// menu.
//
// Negative control: the same drags and clicks with no modifier go to the
// program as reports, start no gesture and open no menu. With gestureLayer
// taken out of the terminal's children, the Alt drag sends a report too and
// the test fails.
func TestModifierDragsTakeThePaneFromAMouseProgram(t *testing.T) {
	t.Run("plain drag goes to the program", func(t *testing.T) {
		a, conn, tt := gestureRig(t)
		drag(tt, 0, 300, 200, 200, 200)
		tt.ReleaseButton(0, 200, 200)
		tt.Frame()
		if conn.reports() == 0 {
			t.Fatalf("a plain drag sent the program no press")
		}
		if a.gest.kind != gestureNone {
			t.Fatalf("a plain drag started gesture %v", a.gest.kind)
		}
	})
	t.Run("alt drag moves", func(t *testing.T) {
		a, conn, tt := gestureRig(t)
		tt.HoldModifiers(ui.Alt)
		tt.Frame()
		drag(tt, 0, 300, 200, 200, 200)
		if a.gest.kind != gestureMove || !a.gest.moved || a.gest.byCtrl {
			t.Fatalf("ASSERTION: alt+drag should hold a move, got %+v", a.gest)
		}
		tt.ReleaseButton(0, 200, 200)
		tt.Frame()
		if n := conn.reports(); n != 0 {
			t.Fatalf("ASSERTION: alt+drag sent the program %d reports", n)
		}
		if a.gest.kind != gestureNone {
			t.Fatalf("ASSERTION: the release should end the move, got %+v", a.gest)
		}
	})
	t.Run("alt right drag resizes from the nearest corner", func(t *testing.T) {
		a, conn, tt := gestureRig(t)
		tt.HoldModifiers(ui.Alt)
		tt.Frame()
		drag(tt, 1, 500, 350, 560, 380)
		if a.gest.kind != gestureResize || a.gest.edges != edgeRight|edgeBottom {
			t.Fatalf("ASSERTION: alt+right-drag near the bottom right should resize from that corner, got %+v", a.gest)
		}
		if m := tt.Menu(); m != nil {
			t.Fatalf("ASSERTION: alt+right-drag opened a menu: %q", m)
		}
		tt.ReleaseButton(1, 560, 380)
		tt.Frame()
		if n := conn.reports(); n != 0 {
			t.Fatalf("ASSERTION: alt+right-drag sent the program %d reports", n)
		}
	})
	t.Run("ctrl drag drops when ctrl goes up", func(t *testing.T) {
		a, _, tt := gestureRig(t)
		tt.HoldModifiers(ui.Ctrl)
		tt.Frame()
		drag(tt, 0, 300, 200, 200, 200)
		if a.gest.kind != gestureMove || !a.gest.byCtrl {
			t.Fatalf("ASSERTION: ctrl+drag should hold a move, got %+v", a.gest)
		}
		tt.HoldModifiers(0)
		tt.Frame()
		if a.gest.kind != gestureNone {
			t.Fatalf("ASSERTION: letting go of ctrl should drop the pane, got %+v", a.gest)
		}
		tt.ReleaseButton(0, 200, 200)
		tt.Frame()
	})
	t.Run("ctrl shift click asks for multi-select", func(t *testing.T) {
		a, conn, tt := gestureRig(t)
		tt.HoldModifiers(ui.Cmd | ui.Shift)
		tt.Frame()
		tt.ClickAt(300, 200)
		tt.Frame()
		if len(a.later) == 0 {
			t.Fatalf("ASSERTION: ctrl+shift+click queued no multi-select change")
		}
		if n := conn.reports(); n != 0 {
			t.Fatalf("ASSERTION: ctrl+shift+click sent the program %d reports", n)
		}
	})
	t.Run("right click menus", func(t *testing.T) {
		_, conn, tt := gestureRig(t)
		tt.RightClickAt(300, 200)
		tt.Frame()
		if m := tt.Menu(); m != nil || conn.reports() == 0 {
			t.Fatalf("a plain right-click over a mouse program should go to it: menu %q, reports %d", m, conn.reports())
		}
		before := conn.reports()
		tt.HoldModifiers(ui.Ctrl)
		tt.Frame()
		tt.RightClickAt(300, 200)
		tt.Frame()
		m := tt.Menu()
		if m == nil || !slices.ContainsFunc(m, func(s string) bool { return s == "Paste" }) {
			t.Fatalf("ASSERTION: ctrl+right-click should open the pane menu, got %q", m)
		}
		if conn.reports() != before {
			t.Fatalf("ASSERTION: ctrl+right-click sent the program a report")
		}
	})
}

func TestResizeSplitsPicksTheDividersOfTheCorner(t *testing.T) {
	leaf := func(id string) *proto.Layout { return &proto.Layout{Pane: id} }
	inner := &proto.Layout{A: leaf("b"), B: leaf("c")}
	root := &proto.Layout{Row: true, A: leaf("a"), B: inner}
	cases := []struct {
		pane  string
		edges int
		want  []*proto.Layout
	}{
		{"a", edgeRight | edgeBottom, []*proto.Layout{root}},
		{"a", edgeLeft | edgeTop, nil},
		{"b", edgeLeft | edgeBottom, []*proto.Layout{root, inner}},
		{"c", edgeLeft | edgeTop, []*proto.Layout{root, inner}},
		{"c", edgeRight | edgeBottom, nil},
	}
	for _, tc := range cases {
		got := resizeSplits(root, tc.pane, tc.edges)
		if !slices.Equal(got, tc.want) {
			t.Errorf("resizeSplits(%s, %b) = %v, want %v", tc.pane, tc.edges, got, tc.want)
		}
	}
}
