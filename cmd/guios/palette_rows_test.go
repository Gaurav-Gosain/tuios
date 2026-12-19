package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func paletteTestApp() *App {
	a := &App{hosts: []*host{{conn: connConnecting}}}
	a.st.Sessions = []proto.Session{{ID: "s1", Panes: []proto.Pane{{ID: "p1"}}}}
	a.selected = "s1"
	return a
}

// TestPaletteListsEachCommandOnce: the palette showed "New window",
// "Rotate split", "Rename window", "Toggle cache statistics", "Toggle log
// viewer" and "Add a machine" twice each. Two rows with one name and no
// detail give the person no way to choose. Each command row must have a
// title and detail that no other command row has.
//
// How this could pass wrongly: the list could be empty or cut short. It
// must hold the rows that were doubled.
func TestPaletteListsEachCommandOnce(t *testing.T) {
	a := paletteTestApp()
	items := a.commandItems()
	seen := map[string]int{}
	for _, it := range items {
		seen[strings.ToLower(it.title)+"\x00"+it.detail]++
	}
	for key, n := range seen {
		if n > 1 {
			t.Errorf("ASSERTION: %d command rows read %q", n, strings.ReplaceAll(key, "\x00", " | "))
		}
	}
	if len(items) < 100 {
		t.Fatalf("only %d command rows: the list proves nothing", len(items))
	}
}

const longPaletteTitle = "Add all panes on the workspace to multifocus, or clear it"

func paletteRowsApp() *App {
	a := &App{}
	a.pal.open = true
	a.pal.customLabel = "Actions"
	noop := func() {}
	a.pal.custom = []paletteItem{
		{title: longPaletteTitle, keys: [2]string{"⌥⇧M"}, run: noop},
		{title: "Split right", detail: "the focused pane", keys: [2]string{"⌘D"}, run: noop},
		{title: "Close the pane", run: noop},
	}
	return a
}

func savePaletteFrame(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GUIOS_TEST_FRAMES")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tester.Image()); err != nil {
		t.Fatal(err)
	}
}

// TestPaletteRowsUseTheirRoom draws the palette in the headless tester and
// reads the box each row title got against the width the title needs.
//
//   - In a wide window a row with a long title and no detail shows its whole
//     title: the palette has the room, so nothing is cut.
//   - In a narrow window the same title is cut, and the cut stops at the
//     row's key: the title box ends before the key chip starts.
//
// How this could pass wrongly, written down first:
//   - The tester could report the box of some other text. The title is unique
//     in the frame, and the box is read by its exact text.
//   - A title that is never cut proves nothing about the cut. The narrow run
//     is the control: there the title must come out shorter than it needs.
func TestPaletteRowsUseTheirRoom(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    int
		cut  bool
	}{
		{name: "wide", w: 1100},
		{name: "narrow", w: 420, cut: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := paletteRowsApp()
			var need float32
			tester := ui.NewTester(func(c *ui.Context) {
				need = natural(c, longPaletteTitle, fsBody, 0)
				a.paletteView(c, paletteFor(c))
			}, tc.w, 360)
			tester.SetDark(true)
			tester.SetScale(2)
			tester.Frame()
			tester.Advance(time.Second)
			tester.Frame()
			savePaletteFrame(t, tester, "palette-"+tc.name)
			box, ok := tester.Find(longPaletteTitle)
			if !ok {
				t.Fatalf("the long title is not in the frame: %v", tester.Texts())
			}
			t.Logf("%s: title box %.1f wide, the title needs %.1f", tc.name, box.W, need)
			cut := box.W+0.5 < need
			if cut != tc.cut {
				t.Fatalf("ASSERTION: in a %d wide window the title box is %.1f and the title needs %.1f (cut %v, want %v)", tc.w, box.W, need, cut, tc.cut)
			}
			key, ok := tester.Find("⌥⇧M")
			if !ok {
				t.Fatalf("the key chip of the long row is not in the frame: %v", tester.Texts())
			}
			if box.X+box.W > key.X+0.5 {
				t.Fatalf("ASSERTION: the title box ends at %.1f, past the key chip at %.1f", box.X+box.W, key.X)
			}
		})
	}
}
