//go:build linux || darwin

package main

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func (p *parityRig) modeIs(m string) bool { return p.data().LayoutMode == m }
func (p *parityRig) layoutMode(m string) {
	if !p.modeIs(m) {
		p.arrange("mode", m, func() bool { return p.modeIs(m) })
	}
}
func (p *parityRig) tree() *proto.Layout { return p.data().Layout }

func TestParityLayout(t *testing.T) {
	p := paritySetup(t)
	p.session("Grid", 4)
	p.mount(true)
	p.selectName("Grid", 4)
	for _, r := range []struct{ id, start, end string }{
		{"layout.bsp", "floating", "bsp"}, {"layout.master", "bsp", "master-stack"}, {"layout.scrolling", "master-stack", "scrolling"}, {"layout.floating", "scrolling", "floating"},
		{"layout.next", "bsp", "master-stack"}, {"cycle_layout", "master-stack", "scrolling"},
		{"layout.tiling", "bsp", "floating"}, {"toggle_tiling", "bsp", "floating"}, {"prefix_toggle_tiling", "bsp", "floating"}, {"window_prefix_tiling", "bsp", "floating"},
	} {
		p.layoutMode(r.start)
		p.check(parityRow{r.id, "Four panes in " + r.start, "", "Switch to " + r.end, func() bool { return p.modeIs(r.end) }})
	}
	p.layoutMode("bsp")
	for _, id := range []string{"layout.float", "window_prefix_float"} {
		f := p.data().Focus
		floats := func() bool { a := p.data().Arrange; return a != nil && slices.Contains(a.Float, f) }
		if floats() {
			p.arrange("float", "", func() bool { return !floats() })
		}
		p.check(parityRow{id, "Tiled pane", "", "Float the focused pane", floats})
		if floats() {
			p.arrange("float", "", func() bool { return !floats() })
		}
	}
	p.layoutMode("master-stack")
	for _, id := range []string{"layout.master.add", "layout.master.remove", "add_master", "remove_master", "layout.master.focus", "focus_master", "layout.master.swap", "swap_with_master", "layout.master.position", "cycle_master_position"} {
		panes := p.current().Panes.Peek()
		p.focus(panes[len(panes)-1])
		d := p.data()
		p.wait("master rectangles", func() bool { return p.data().Arrange != nil })
		before := p.data().Arrange
		master := panes[0]
		want := "Move the master divider to the next side"
		switch {
		case strings.Contains(id, "focus"):
			want = "Focus the first master"
		case strings.Contains(id, "swap"):
			want = "Exchange the focused pane and master"
		case strings.Contains(id, "add"):
			want = "Add a second master"
		case strings.Contains(id, "remove"):
			want = "Remove the second master"
		}
		p.check(parityRow{id, "Four panes, focus last in master layout", "", want, func() bool {
			a := p.data().Arrange
			if a == nil {
				return false
			}
			switch {
			case strings.Contains(id, "focus"):
				return p.data().Focus == master
			case strings.Contains(id, "swap"):
				return a.Rects[d.Focus] == before.Rects[master] && a.Rects[master] == before.Rects[d.Focus]
			case strings.Contains(id, "position"):
				return !maps.Equal(before.Rects, a.Rects) && (a.Master == nil || before.Master == nil || *a.Master != *before.Master)
			default:
				b, c := a.Rects[master], a.Rects[panes[1]]
				return !maps.Equal(before.Rects, a.Rects) && ((b.X == c.X && b.W == c.W) == strings.Contains(id, "add"))
			}
		}})
	}
	p.layoutMode("scrolling")
	for _, id := range []string{"scroll_focus_left", "scroll_focus_right", "layout.scroll.width", "layout.scroll.max", "scroll_cycle_width", "scroll_maximize", "layout.scroll.moveLeft", "layout.scroll.moveRight", "scroll_move_left", "scroll_move_right", "layout.scroll.consume", "layout.scroll.expel", "scroll_consume", "scroll_expel"} {
		p.wait("column rectangles", func() bool { return p.data().Arrange != nil })
		sorted := func() []string {
			a := p.data().Arrange
			ids := slices.Clone(p.current().Panes.Peek())
			slices.SortFunc(ids, func(x, y string) int { return a.Rects[x].X - a.Rects[y].X })
			return ids
		}
		cols := sorted()
		if !strings.Contains(id, "expel") {
			p.focus(cols[1])
		}
		d := p.data()
		f := d.Focus
		x := d.Arrange.Rects[f]
		left := strings.Contains(strings.ToLower(id), "left")
		want := "Change the column width"
		switch {
		case strings.Contains(id, "max"):
			want = "Maximize the column"
		case strings.Contains(id, "consume"):
			want = "Bring the right pane into this column"
		case strings.Contains(id, "expel"):
			want = "Return the second pane to a column"
		case strings.Contains(id, "focus"):
			want = "Focus the adjacent column"
		case strings.Contains(id, "move"):
			want = "Move the column one place"
		}
		p.check(parityRow{id, "Four scrolling panes, middle column", "", want, func() bool {
			a := p.data().Arrange
			if a == nil {
				return false
			}
			switch {
			case strings.Contains(id, "focus"):
				if left {
					return p.data().Focus == cols[0]
				}
				return p.data().Focus == cols[2]
			case strings.Contains(id, "move"):
				if left {
					return sorted()[0] == f
				}
				return sorted()[2] == f
			case strings.Contains(id, "consume"):
				return a.Rects[cols[2]].X == a.Rects[f].X && a.Rects[f].H < x.H
			case strings.Contains(id, "expel"):
				return a.Rects[f].H > x.H
			case strings.Contains(id, "max"):
				return a.Rects[f].W != x.W && a.Rects[f].W >= a.Box.W*9/10-2
			default:
				return a.Rects[f].W != x.W
			}
		}})
	}
	p.layoutMode("floating")
	for _, id := range []string{"layout.snap.left", "layout.snap.right", "layout.snap.full", "layout.snap.unsnap", "snap_left", "snap_right", "snap_fullscreen", "unsnap", "snap_corner_1", "snap_corner_2", "snap_corner_3", "snap_corner_4"} {
		f := p.data().Focus
		p.check(parityRow{id, "Floating pane", "", "Match " + strings.NewReplacer("layout.", "", "_", " ", ".", " ").Replace(id) + " bounds", func() bool {
			a := p.data().Arrange
			if a == nil {
				return false
			}
			r, b := a.Rects[f], a.Box
			w, h := b.W/2, b.H/2
			switch {
			case strings.Contains(id, "unsnap"):
				return r.X == b.X+b.W/4 && r.Y == b.Y+b.H/4 && r.W == w && r.H == h
			case strings.Contains(id, "full"):
				return r == b
			case strings.Contains(id, "left"):
				return r.X == b.X && r.W == w && r.H == b.H
			case strings.Contains(id, "right"):
				return r.X == b.X+w && r.W == b.W-w && r.H == b.H
			default:
				n := int(id[len(id)-1] - '1')
				return r.X == b.X+(n%2)*w && r.Y == b.Y+(n/2)*h && r.W == w && r.H == h+(n/2)*(b.H%2)
			}
		}})
	}
}

func TestParityPanes(t *testing.T) {
	p := paritySetup(t)
	p.session("Pair", 2)
	p.mount(true)
	p.selectName("Pair", 2)
	p.layoutMode("bsp")
	p.wait("split", func() bool { return p.tree() != nil && !p.tree().Leaf() })
	for _, id := range []string{"layout.rotate", "prefix_rotate_split", "rotate_split"} {
		row := p.tree().Row
		p.check(parityRow{id, "Two tiled panes", "", "Rotate the divider", func() bool { return p.tree().Row != row }})
	}
	for _, id := range []string{"layout.equalize", "prefix_equalize_splits", "equalize_splits"} {
		l := p.tree()
		p.st.Arrange(proto.ArrangeParams{Session: p.data().ID, Op: "split.ratio", Pane: l.A.Pane, Target: l.B.Pane, Ratio: 0.68})
		p.wait("unequal split", func() bool { return p.tree().Ratio > 0.6 })
		p.check(parityRow{id, "68 percent split", "", "Divide into equal halves", func() bool { return p.tree().Ratio == 0.5 }})
	}
	for _, dir := range []string{"right", "left", "down", "up"} {
		row := dir == "right" || dir == "left"
		if p.tree().Row != row {
			p.arrange("rotate", "", func() bool { return p.tree().Row == row })
		}
		inc := dir == "right" || dir == "down"
		from, to := p.tree().A.Pane, p.tree().B.Pane
		if !inc {
			from, to = to, from
		}
		for _, id := range []string{"pane." + dir, "terminal_focus_" + dir, "gui_resize_" + dir, "swap_" + dir} {
			p.focus(from)
			ratio := p.tree().Ratio
			share := ratio
			if !inc {
				share = 1 - share
			}
			pane := p.st.Pane(from).Data.Peek()
			step := share / float64(max(pane.Rows, 1))
			if row {
				step = 2 * share / float64(max(pane.Cols, 1))
			}
			want := "Focus the pane " + dir
			if strings.HasPrefix(id, "swap") {
				want = "Swap pane positions"
			}
			if strings.HasPrefix(id, "gui") {
				want = "Move the divider " + dir + " by one row"
				if row {
					want = "Move the divider " + dir + " by two columns"
				}
			}
			p.check(parityRow{id, "Neighbor on the " + dir, "", want, func() bool {
				switch {
				case strings.HasPrefix(id, "swap"):
					return p.tree().Neighbor(to, dir) == from
				case strings.HasPrefix(id, "gui"):
					return math.Abs(math.Abs(p.tree().Ratio-ratio)-step) < 0.001 && (p.tree().Ratio > ratio) == inc
				default:
					return p.data().Focus == to
				}
			}})
		}
	}
	for _, id := range []string{"pane.zoom", "toggle_zoom", "prefix_fullscreen"} {
		if p.data().Zoomed != "" {
			p.st.Zoom(p.data().ID, p.data().Focus)
			p.wait("unzoom", func() bool { return p.data().Zoomed == "" })
		}
		f := p.data().Focus
		p.check(parityRow{id, "Two visible panes", "", "Zoom the focused pane", func() bool { return p.data().Zoomed == f }})
	}
}

func TestParityCycle(t *testing.T) {
	p := paritySetup(t)
	p.session("Cycle", 3)
	p.mount(true)
	p.selectName("Cycle", 3)
	ids := slices.Clone(p.current().Panes.Peek())
	for _, id := range strings.Fields("pane.next pane.previous next_window prev_window terminal_next_window terminal_prev_window prefix_next_window prefix_prev_window window_prefix_next window_prefix_prev gui_switcher gui_switcher_back") {
		p.focus(ids[0])
		p.focus(ids[1])
		n := 2
		if strings.Contains(id, "prev") || id == "gui_switcher" {
			n = 0
		}
		via := map[string]string{"window_prefix_next": "ctrl+b t tab", "window_prefix_prev": "ctrl+b t shift+tab"}[id]
		p.check(parityRow{id, "Three panes, first then second focused", via, fmt.Sprintf("Focus pane %d", n+1), func() bool { return p.data().Focus == ids[n] }})
	}
	for _, id := range strings.Fields("pane.new new_window prefix_new_window window_prefix_new pane.split.down pane.split.right split_horizontal split_vertical prefix_split_horizontal prefix_split_vertical gui_split_root_right gui_split_root_down pane.browser") {
		p.layoutMode("bsp")
		d := p.data()
		via := map[string]string{"window_prefix_new": "ctrl+b t n", "prefix_new_window": "ctrl+b c", "prefix_split_horizontal": "ctrl+b -", "prefix_split_vertical": "ctrl+b |"}[id]
		want := "Create a pane"
		dir := ""
		if strings.Contains(id, "down") || strings.Contains(id, "horizontal") {
			dir = "down"
		}
		if strings.Contains(id, "right") || strings.Contains(id, "vertical") {
			dir = "right"
		}
		if dir != "" {
			want += " " + dir
		}
		if id == "pane.browser" {
			want = "Create a browser pane"
		}
		p.check(parityRow{id, "Three tiled panes", via, want, func() bool {
			x := p.data()
			if len(x.Panes) != len(d.Panes)+1 || x.Focus == d.Focus {
				return false
			}
			if id == "pane.browser" {
				return slices.ContainsFunc(x.Panes, func(z proto.Pane) bool { return z.ID == x.Focus && z.URL != "" })
			}
			if dir == "" {
				return true
			}
			if strings.Contains(id, "root") {
				return x.Layout != nil && x.Layout.Row == (dir == "right") && x.Layout.B.Pane == x.Focus
			}
			return x.Layout != nil && x.Layout.Neighbor(d.Focus, dir) == x.Focus
		}})
		if len(p.data().Panes) > len(d.Panes) {
			if id == "pane.browser" {
				for range 5 {
					if !p.tt.Focused("Address") {
						break
					}
					p.tt.Key(0, ui.KeyTab)
					p.tt.Frame()
				}
				p.check(parityRow{"browser.address", "Browser focused", "", "Focus the address field", func() bool { return p.tt.Focused("Address") }})
			}
			p.st.ClosePane(p.data().Focus)
			p.wait("close new pane", func() bool { return len(p.data().Panes) == len(d.Panes) })
		}
	}
	for _, id := range strings.Fields("pane.close close_window prefix_close_window window_prefix_close") {
		d := p.data()
		via := map[string]string{"window_prefix_close": "ctrl+b t x", "prefix_close_window": "ctrl+b x"}[id]
		p.check(parityRow{id, "Three panes", via, "Close the focused pane", func() bool { return len(p.data().Panes) == 2 && !slices.Contains(p.current().Panes.Peek(), d.Focus) }})
		if len(p.data().Panes) == 2 {
			if id == "pane.close" {
				p.check(parityRow{"gui_reopen_closed", "Just closed a pane", "", "Reopen in its folder", func() bool {
					x := p.data()
					return len(x.Panes) == 3 && x.Focus != d.Focus && p.st.Pane(x.Focus).Dir.Peek() != ""
				}})
			}
			if len(p.data().Panes) == 2 {
				p.st.Split(d.ID, p.data().Focus, "right")
				p.wait("three panes", func() bool { return len(p.data().Panes) == 3 })
			}
		}
	}
}

func TestParityStack(t *testing.T) {
	p := paritySetup(t)
	p.session("Stack", 3)
	p.mount(true)
	p.selectName("Stack", 3)
	p.layoutMode("bsp")
	p.check(parityRow{"pane.stack.with", "Three tiles", "", "Stack two panes", func() bool { return len(p.data().Stacked) == 1 }})
	if len(p.data().Stacked) == 0 {
		t.Fatal("stack fixture missing")
	}
	for _, id := range []string{"pane.stack.next", "pane.stack.previous"} {
		target := p.data().Stacked[0].ID
		p.check(parityRow{id, "Two members, one hidden", "", "Open the hidden member", func() bool { return p.data().Focus == target && slices.Contains(p.current().Panes.Peek(), target) }})
	}
	p.check(parityRow{"pane.unstack", "Two stack members", "", "Show all three tiles", func() bool { return len(p.data().Stacked) == 0 && len(p.data().Panes) == 3 }})
}
