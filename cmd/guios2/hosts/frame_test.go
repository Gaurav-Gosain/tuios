package hosts

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

// TestFrames writes a broken link and the add dialog at 2x to the folder
// GUIOS2_FRAMES names.
func TestFrames(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		src := &fakeSource{reps: []client.HostReport{
			up("build-01"),
			{Host: "gpu", Addr: "me@gpu.lan", Status: client.HostNoDaemon, Reason: "the tuios daemon is not running"},
			{Host: "pi", Addr: "pi@pi.lan", Status: client.HostUnreachable, Detail: "dial tcp 10.0.0.9:22: connect: connection refused"},
		}}
		m := NewModel()
		tt := ui.NewTesterWith(func() {
			theme.Apply()
			ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
			ui.Column().Style(s.Width(theme.SidebarWidth), s.Padding(8)).Children(func() { Section(m, Options{}) })
			m.Attach(ui.Current(), src)
		}, 720, 420, ui.TesterOptions{Dark: dark})
		tt.SetScale(2)
		waitFor(tt, func() bool { return tt.HasText("gpu") })
		if err := tt.Click(locales.MachineAdd()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		name := "hosts-light.png"
		if dark {
			name = "hosts-dark.png"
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
