package navigator

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestFrames writes the tree and the cards at 2x, dark and light, to the
// folder GUIOS2_FRAMES names.
func TestFrames(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	preview := func(session, pane string) {
		ui.Column().Style(s.Padding(10), s.Gap(2)).Children(func() {
			for _, l := range []string{"$ go test ./...", "ok   web/auth   0.41s", "ok   web/api    1.02s", "$ _"} {
				ui.Text(l).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(theme.Text2))
			}
		})
	}
	for _, layout := range []string{config.NavigatorLayoutTree, config.NavigatorLayoutCards} {
		for _, dark := range []bool{true, false} {
			st := store.New(&fakeDaemon{})
			st.Apply(state())
			n := New(st, Options{Preview: preview, Layout: func() string { return layout }})
			tt := ui.NewTesterWith(func() {
				theme.Apply()
				ui.Current().Root().Style(s.Background(theme.Base))
				n.View()
			}, 1200, 760, ui.TesterOptions{Dark: dark})
			tt.SetScale(2)
			n.Open("")
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
			tt.Frame()
			name := "nav-" + layout + "-light.png"
			if dark {
				name = "nav-" + layout + "-dark.png"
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
}
