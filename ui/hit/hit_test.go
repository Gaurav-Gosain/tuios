package hit

import (
	"testing"

	"tuios.dev/cell"
)

func TestLaterRegionIsOnTop(t *testing.T) {
	var m Map
	m.Begin(10, 5)
	m.Add(Region{Rect: cell.Rect{W: 10, H: 5}, ID: 1})
	m.Add(Region{Rect: cell.Rect{X: 2, Y: 1, W: 3, H: 2}, ID: 2, Index: 7})
	if r, ok := m.At(3, 2); !ok || r.ID != 2 || r.Index != 7 {
		t.Fatalf("At(3,2) = %+v %v, want region 2", r, ok)
	}
	if r, _ := m.At(0, 0); r.ID != 1 {
		t.Fatalf("At(0,0) = %+v, want region 1", r)
	}
	if _, ok := m.At(10, 0); ok {
		t.Fatal("At outside the frame found a region")
	}
}

func TestScopeCutsWhatIsBehind(t *testing.T) {
	var m Map
	m.Begin(10, 5)
	m.Add(Region{Rect: cell.Rect{W: 10, H: 5}, ID: 1, Focusable: true})
	m.Trap(9)
	m.Add(Region{Rect: cell.Rect{X: 2, Y: 2, W: 2, H: 1}, ID: 2, Focusable: true})
	m.Add(Region{Rect: cell.Rect{X: 5, Y: 2, W: 2, H: 1}, ID: 3, Focusable: true})
	if _, ok := m.At(0, 0); ok {
		t.Fatal("a region behind the scope still takes the pointer")
	}
	if got := m.Next(2, 1); got != 3 {
		t.Fatalf("Next(2) = %d, want 3", got)
	}
	if got := m.Next(3, 1); got != 2 {
		t.Fatalf("Next(3) = %d, want 2: focus wraps inside the scope", got)
	}
	if got := m.Next(0, -1); got != 3 {
		t.Fatalf("Next(none, back) = %d, want the last region, 3", got)
	}
}

func TestKeysAreStable(t *testing.T) {
	a, b := Key("list"), Key("list")
	if a != b || a == Key("menu") {
		t.Fatal("Key is not a stable hash")
	}
	if a.Sub(1) == a.Sub(2) || a.Sub(1) == 0 {
		t.Fatal("Sub ids collide")
	}
}

func TestWarmMapDoesNotAllocate(t *testing.T) {
	var m Map
	fill := func() {
		m.Begin(80, 24)
		for i := range 40 {
			m.Add(Region{Rect: cell.Rect{X: i, Y: i % 24, W: 4, H: 1}, ID: ID(i + 1), Focusable: i%2 == 0})
		}
		_ = m.Next(5, 1)
	}
	fill()
	if n := testing.AllocsPerRun(20, fill); n != 0 {
		t.Fatalf("a warm map allocates %v times", n)
	}
}
