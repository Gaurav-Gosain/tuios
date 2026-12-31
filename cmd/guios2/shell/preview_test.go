package shell

import (
	"errors"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type delayedSplit struct{ reply func(error) }

func (d *delayedSplit) Go(method string, _ any, fn func(error)) {
	if method == "split" {
		d.reply = fn
	}
}

func TestSplitShowsBeforeReply(t *testing.T) {
	tt, st, _ := setup(t)
	d := &delayedSplit{}
	st.SetCommander(d)
	st.Split("s0", "a", "right")
	tt.Frame()
	if !tt.HasText("Opening the pane.") || d.reply == nil {
		t.Fatal("no split before reply")
	}
	st.Apply(state())
	tt.Frame()
	if !tt.HasText("Opening the pane.") {
		t.Fatal("unrelated refresh removed preview")
	}
	reject := d.reply
	st.Split("s0", "b", "down")
	reject(errors.New("first failed"))
	tt.Frame()
	if !tt.HasText("Opening the pane.") {
		t.Fatal("stale rejection removed new preview")
	}
	d.reply(errors.New("second failed"))
	tt.Frame()
	if tt.HasText("Opening the pane.") {
		t.Fatal("rejection left preview")
	}
	st.Split("s0", "a", "right")
	d.reply(nil)
	tt.Frame()
	next := state()
	s := &next.Sessions[0]
	s.Panes = append(s.Panes, pane("d", "fourth"))
	s.Layout = s.Layout.Split("a", "d", "right", 0)
	st.Apply(next)
	tt.Frame()
	if !tt.HasText("fourth") || tt.HasText("Opening the pane.") {
		t.Fatal("real pane did not replace preview")
	}
	st.Split("s0", "d", "down")
	tt.Frame()
	tt.Advance(11 * time.Second)
	tt.Frame()
	if tt.HasText("Opening the pane.") {
		t.Fatal("preview stuck after timeout")
	}
}

func TestPreviewKeepsTheGap(t *testing.T) {
	in := layout.Input{Panes: []string{"a"}, W: 810, H: 610, Gap: 10}
	for _, side := range []string{"right", "left", "up", "down", "root_down", "root_right"} {
		r := splitPreview(in, &proto.CreateParams{Split: "a", Direction: side})
		a, b := r.Rects["a"], r.Preview
		if side == "left" || side == "up" {
			a, b = b, a
		}
		if side == "down" || side == "up" || side == "root_down" {
			if a.H != 300 || b.Y != 310 || b.H != 300 {
				t.Fatal(side, a, b)
			}
		} else if a.W != 400 || b.X != 410 || b.W != 400 {
			t.Fatal(side, a, b)
		}
	}
}

func TestPreviewPreservesOtherTiles(t *testing.T) {
	ar := &proto.Arrange{Box: session.ArrangeRect{W: 120, H: 60}, Rects: map[string]session.ArrangeRect{"a": {W: 60, H: 60}, "b": {X: 60, W: 60, H: 60}}}
	in := layout.Input{Panes: []string{"a", "b"}, W: 1190, H: 590, Gap: 10, Arrange: ar}
	before := layout.Compute(in)
	r := splitPreview(in, &proto.CreateParams{Split: "b", Direction: "down"})
	if r.Rects["a"] != before.Rects["a"] || r.Preview.X != 600 || r.Preview.Y != 300 || r.Preview.H != 290 {
		t.Fatal(r)
	}
}
