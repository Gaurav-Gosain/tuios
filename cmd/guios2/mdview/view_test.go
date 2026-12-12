package mdview

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func readme(t *testing.T) (string, string) {
	t.Helper()
	p, err := filepath.Abs("../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(data), filepath.Dir(p)
}

func readmeTester(t *testing.T, dark bool, w, h float32) (*ui.Tester, *Doc) {
	t.Helper()
	src, dir := readme(t)
	doc := New(Options{Dir: dir, Mono: "JetBrainsMono Nerd Font Mono"})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Pane))
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			doc.View(func() string { return src })
		})
	}, w, h, ui.TesterOptions{Dark: dark})
	settle(tt)
	return tt, doc
}

func settle(tt *ui.Tester) {
	for range 40 {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
}

func TestReadmeShowsNoTags(t *testing.T) {
	tt, _ := readmeTester(t, true, 1000, 2400)
	defer tt.Close()
	for _, x := range tt.Texts() {
		if strings.Contains(x, "<img") || strings.Contains(x, "<a href") || strings.Contains(x, "<div") || strings.Contains(x, "<picture") {
			t.Fatalf("a tag shows as text: %q", x)
		}
	}
	if !tt.HasText("tuios") {
		t.Fatalf("the README does not show: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestScrollBuildsNothing(t *testing.T) {
	tt, _ := readmeTester(t, true, 1000, 800)
	defer tt.Close()
	before := tt.Stats()
	for range 10 {
		tt.Scroll(ui.Point{X: 500, Y: 400}, 0, 120)
		tt.Frame()
	}
	after := tt.Stats()
	if made := after.Made - before.Made; made > 0 {
		t.Errorf("a scroll made %d nodes", made)
	}
}

// TestFrames writes the README at 2x, dark and light, to the folder
// GUIOS2_FRAMES names.
func TestFrames(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		tt, _ := readmeTester(t, dark, 900, 1400)
		tt.SetScale(2)
		settle(tt)
		name := "readme-light.png"
		if dark {
			name = "readme-dark.png"
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
		tt.Close()
	}
}
