package arrange

import (
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.RunIsolated(m)) }

func name(id int) string { return fmt.Sprint("p", id) }

func ofDaemon(n *layout.TileNode) *Tree {
	if n == nil {
		return nil
	}
	if n.Left == nil && n.Right == nil {
		return &Tree{Pane: name(n.WindowID)}
	}
	return &Tree{Row: n.SplitType == layout.SplitVertical, Ratio: n.SplitRatio, A: ofDaemon(n.Left), B: ofDaemon(n.Right)}
}

func daemonTree(seed uint64, panes int) *layout.BSPTree {
	r := rand.New(rand.NewPCG(seed, 1))
	t := layout.NewBSPTree()
	t.InsertWindow(1, 0, layout.SplitVertical, 0.5, layout.Rect{W: 200, H: 100}, 0)
	for id := 2; id <= panes; id++ {
		t.SplitWindowAt(id, 1+r.IntN(id-1), layout.Side(r.IntN(4)), 0.3+r.Float64()*0.4)
	}
	return t
}

// TestPreviewIsWhatTheDaemonDoes holds the layout that a drag shows to the
// layout that the daemon makes from the same request.
func TestPreviewIsWhatTheDaemonDoes(t *testing.T) {
	box := Rect{W: 4000, H: 3000}
	moves := 0
	for seed := range uint64(40) {
		panes := 2 + int(seed%5)
		for a := 1; a <= panes; a++ {
			for b := 1; b <= panes; b++ {
				if a == b {
					continue
				}
				f := Field{Tree: ofDaemon(daemonTree(seed, panes).Root), Box: box}
				for _, to := range f.Choices(Pane{ID: name(a)}) {
					if to.Pane != name(b) {
						continue
					}
					d := daemonTree(seed, panes)
					_, params := to.Request("work", name(a))
					if to.Kind == Swap {
						d.SwapWindows(a, b)
					} else {
						side, ok := layout.ParseSide(params["side"].(string))
						if !ok {
							t.Fatalf("the daemon does not know the side %v", params["side"])
						}
						d.MoveWindowBeside(a, b, side, float64(params["ratio"].(int))/100)
					}
					moves++
					if got, want := f.After(Pane{ID: name(a)}, to), ofDaemon(d.Root); !reflect.DeepEqual(got, want) {
						t.Fatalf("seed %d: %s to %+v shows %+v, the daemon makes %+v", seed, name(a), to, got.Frames(box), want.Frames(box))
					}
				}
			}
		}
	}
	if moves < 1000 {
		t.Fatalf("only %d moves were compared", moves)
	}
}

func leaf(id string) *Tree { return &Tree{Pane: id} }

func field() Field {
	return Field{
		Tree: &Tree{Row: true, Ratio: 0.5, A: leaf("a"), B: &Tree{Ratio: 0.5, A: leaf("b"), B: leaf("c")}},
		Box:  Rect{X: 0, Y: 100, W: 1408, H: 808}, Workspace: 1,
		Zones: []Zone{
			{Rect: Rect{W: 100, H: 48}, Workspace: 1},
			{Rect: Rect{X: 100, W: 100, H: 48}, Workspace: 2},
			{Rect: Rect{X: 300, W: 100, H: 48}, Session: "notes"},
			{Rect: Rect{X: 500, W: 100, H: 48}, Session: "far", Machine: "box"},
		},
	}
}

func TestDropPlaces(t *testing.T) {
	a := Pane{ID: "a"}
	for _, tc := range []struct {
		name string
		pane Pane
		at   Point
		want Target
	}{
		{"the middle of a pane swaps", a, Point{1058, 300}, Target{Kind: Swap, Pane: "b"}},
		{"the right edge goes to the right", Pane{ID: "b"}, Point{690, 500}, Target{Kind: Beside, Pane: "a", Side: Right}},
		{"the bottom edge goes below", a, Point{1058, 495}, Target{Kind: Beside, Pane: "b", Side: Down}},
		{"its own place does nothing", a, Point{300, 500}, Target{}},
		{"the side where it already is does nothing", Pane{ID: "b"}, Point{1058, 515}, Target{}},
		{"the space between panes does nothing", a, Point{703, 300}, Target{}},
		{"the open workspace does nothing", a, Point{50, 20}, Target{}},
		{"another workspace", a, Point{150, 20}, Target{Kind: ToWorkspace, Workspace: 2}},
		{"another session", a, Point{350, 20}, Target{Kind: ToSession, Session: "notes"}},
		{"another machine", a, Point{550, 20}, Target{Why: "A pane stays on its machine."}},
		{"a scratch pane", Pane{ID: "a", Scratch: true}, Point{150, 20}, Target{Why: "A scratch pane stays where it is."}},
		{"a pane of another machine", Pane{ID: "a", Host: "box"}, Point{350, 20}, Target{Why: "This pane runs on box. It stays in its session."}},
		{"a floating pane", Pane{ID: "z", Loose: true}, Point{300, 500}, Target{Why: "This pane is not in the layout."}},
		{"a floating pane to a workspace", Pane{ID: "z", Loose: true}, Point{150, 20}, Target{Kind: ToWorkspace, Workspace: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Grab(tc.pane, field(), Point{2000, 2000}).Move(tc.at); got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestNoRoomSwaps: an edge that would make a pane too small is no edge.
func TestNoRoomSwaps(t *testing.T) {
	f := field()
	f.Box.W, f.Box.H = 600, 340
	if got := Grab(Pane{ID: "a"}, f, Point{}).Move(Point{590, 180}); got != (Target{Kind: Swap, Pane: "b"}) {
		t.Errorf("a small pane was cut: %+v", got)
	}
	f = field()
	f.Fitted = true
	if got := Grab(Pane{ID: "b"}, f, Point{}).Move(Point{690, 500}); got != (Target{Kind: Swap, Pane: "a"}) {
		t.Errorf("a fitted view gave a side: %+v", got)
	}
}

func TestTapIsNoDrag(t *testing.T) {
	d := Grab(Pane{ID: "a"}, field(), Point{705, 300})
	if got := d.Move(Point{712, 300}); d.Live || got != (Target{}) {
		t.Errorf("a finger that moved 7 points drags to %+v", got)
	}
	if _, ok := d.Preview(); ok {
		t.Error("a tap shows a preview")
	}
	d.Move(Point{730, 300})
	if d.Move(Point{712, 300}); !d.Live || d.Over.Pane != "b" {
		t.Errorf("a drag that came back stopped: %+v", d.Over)
	}
}

// TestPlaceHoldsTheFinger: a finger that shakes on a border keeps one place.
func TestPlaceHoldsTheFinger(t *testing.T) {
	d := Grab(Pane{ID: "a"}, field(), Point{0, 500})
	first := d.Move(Point{1058, 409})
	if first.Kind != Beside {
		t.Fatalf("the finger is at the bottom edge of b, and the place is %+v", first)
	}
	for _, y := range []float32{407, 402, 410, 400} {
		if got := d.Move(Point{1058, y}); got != first {
			t.Errorf("the place changed at %v: %+v", y, got)
		}
	}
	swap := d.Move(Point{1058, 390})
	if swap.Kind != Swap {
		t.Fatalf("the finger left the edge, and the place is %+v", swap)
	}
	if got := d.Move(Point{1058, 408}); got != swap {
		t.Errorf("the place changed back at once: %+v", got)
	}
}

func TestPreviewRect(t *testing.T) {
	d := Grab(Pane{ID: "a"}, field(), Point{0, 500})
	d.Move(Point{1058, 300})
	if got, _ := d.Preview(); got != (Rect{X: 708, Y: 100, W: 700, H: 400}) {
		t.Errorf("a swap shows %+v", got)
	}
	d.Move(Point{1058, 480})
	if got, _ := d.Preview(); got != (Rect{X: 0, Y: 304, W: 1408, H: 196}) {
		t.Errorf("a place below shows %+v", got)
	}
	d.Move(Point{150, 20})
	if got, _ := d.Preview(); got != (Rect{X: 100, W: 100, H: 48}) {
		t.Errorf("a workspace shows %+v", got)
	}
}

// TestMenuOffersEveryDrop: a person who cannot drag finds each place in the
// menu.
func TestMenuOffersEveryDrop(t *testing.T) {
	f := field()
	for _, id := range f.Tree.Leaves() {
		p := Pane{ID: id}
		menu := f.Choices(p)
		for x := float32(0); x < 1408; x += 11 {
			for y := float32(0); y < 908; y += 11 {
				if got := Grab(p, f, Point{-99, -99}).Move(Point{x, y}); got.Kind != Nowhere && !slices.Contains(menu, got) {
					t.Fatalf("%s: a drop at %v,%v gives %+v, and the menu does not", id, x, y, got)
				}
			}
		}
	}
}

func TestTextAndRequest(t *testing.T) {
	call := map[string]any{"session": "work", "window": "a"}
	with := func(kv ...any) map[string]any {
		m := map[string]any{}
		for k, v := range call {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	for _, tc := range []struct {
		to         Target
		text, verb string
		params     map[string]any
	}{
		{Target{Kind: Swap, Pane: "b"}, "Swap with API", "swap-window", with("with", "b")},
		{Target{Kind: Beside, Pane: "b", Side: Up}, "Above API", "move-window", with("beside", "b", "side", "up", "ratio", 50)},
		{Target{Kind: ToWorkspace, Workspace: 3}, "Move to workspace 3", "move-window", with("workspace", 3)},
		{Target{Kind: ToSession, Session: "notes"}, "Move to notes", "move-window", with("to_session", "notes")},
		{Target{Why: "A popup stays in its session."}, "A popup stays in its session.", "", nil},
	} {
		if got := tc.to.Text(func(string) string { return "API" }); got != tc.text {
			t.Errorf("text %q, want %q", got, tc.text)
		}
		if verb, params := tc.to.Request("work", "a"); verb != tc.verb || !reflect.DeepEqual(params, tc.params) {
			t.Errorf("%s: %s %v, want %s %v", tc.text, verb, params, tc.verb, tc.params)
		}
	}
}

func TestResize(t *testing.T) {
	f := field()
	grips := f.Tree.Grips(f.Box)
	if len(grips) != 2 {
		t.Fatalf("%d borders, want 2", len(grips))
	}
	for _, g := range grips {
		if min(g.Touch.W, g.Touch.H) < 44 {
			t.Errorf("the border takes a finger on %v by %v only", g.Touch.W, g.Touch.H)
		}
	}
	if _, ok := GripAt(grips, Point{300, 300}); ok {
		t.Error("the middle of a pane takes a border")
	}
	if g, ok := GripAt(grips, Point{1058, 480}); !ok || g.Split != f.Tree.B {
		t.Error("a finger above the border of b and c does not take it")
	}
	if _, ok := GripAt(grips, Point{1058, 520}); ok {
		t.Error("the border takes the title of c")
	}
	g, ok := GripAt(grips, Point{690, 300})
	if !ok || g.Split != f.Tree {
		t.Fatal("a finger near the middle border does not take it")
	}
	pull := g.Pull(Point{690, 300})
	if got := pull.Move(Point{690, 300}); got != 0.5 {
		t.Errorf("the border jumps to %v when the drag starts", got)
	}
	if got := pull.Move(Point{830, 300}); got < 0.599 || got > 0.601 {
		t.Errorf("140 points of 1400 give %v, want 0.6", got)
	}
	for _, x := range []float32{-500, 5000} {
		f.Tree.Ratio = pull.Move(Point{x, 300})
		for id, r := range f.Tree.Frames(f.Box) {
			if r.W < MinW-1 {
				t.Errorf("pulled to %v, pane %s is %v wide", x, id, r.W)
			}
		}
	}
	f.Tree.Ratio = 0.5
	f.Box.W = 500
	if got := f.Tree.Grips(f.Box)[0].Pull(Point{250, 300}).Move(Point{400, 300}); got != 0.5 {
		t.Errorf("a screen with no room to give changed the ratio to %v", got)
	}
}
