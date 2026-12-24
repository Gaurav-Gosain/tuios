package app

import (
	"flag"
	"fmt"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

var updateFrames = flag.Bool("update-frames", false, "rewrite the frame corpus goldens")

// TestFrameCorpus composes a fixed set of scenes and compares each frame cell
// for cell with a golden. The dump is independent of the cell type the canvas
// uses, so a change of representation must leave every golden as it is.
func TestFrameCorpus(t *testing.T) {
	prev := theme.CurrentThemeID()
	_ = theme.Initialize("catppuccin_mocha")
	t.Cleanup(func() { _ = theme.Initialize(prev) })
	motion := config.Global.Motion
	config.Global.Motion = config.MotionNone
	t.Cleanup(func() { config.Global.Motion = motion })

	scenes := []struct {
		name  string
		build func(testing.TB) *OS
	}{
		{"sidebar-done-hold", func(tb testing.TB) *OS {
			now := time.Unix(1700000000, 0)
			prev := railTimeNow
			railTimeNow = func() time.Time { return now }
			tb.Cleanup(func() { railTimeNow = prev })
			m := keystrokeOS(tb, 1, 48, 12)
			m.Width += railFixtureWidth
			m.Settings.SidebarEnabled = true
			m.Settings.SidebarPosition = "right"
			m.Settings.SidebarWidth = railFixtureWidth
			m.Settings.SidebarSections = "agents"
			m.Settings.SidebarShowGlyphs = true
			m.Settings.SidebarDoneHold = time.Hour
			m.SidebarAgentsSeen = true
			w := m.Windows[0]
			w.CustomName = "ALPHA"
			w.AgentState = "done"
			w.AgentStateAt = now.Add(-30 * time.Minute).UnixNano()
			m.markFocusedAgentSeen(0)
			return m
		}},
		{"lone-pane", func(tb testing.TB) *OS { return corpusContent(tb, keystrokeOS(tb, 1, 100, 30)) }},
		{"floating-4", func(tb testing.TB) *OS { return corpusContent(tb, keystrokeOS(tb, 4, 100, 30)) }},
		{"tiled-4", func(tb testing.TB) *OS { return corpusContent(tb, tiledKeystrokeOS(tb, 4, 100, 30)) }},
		{"palette-dim-off", func(tb testing.TB) *OS {
			m := corpusContent(tb, keystrokeOS(tb, 4, 100, 30))
			m.UserConfig = config.DefaultConfig()
			m.Settings.ModalDim = 0
			m.ShowCommandPalette = true
			return m
		}},
		{"palette-dim-on", func(tb testing.TB) *OS {
			m := corpusContent(tb, keystrokeOS(tb, 4, 100, 30))
			m.UserConfig = config.DefaultConfig()
			m.Settings.ModalDim = config.ModalDimDefault
			m.ShowCommandPalette = true
			return m
		}},
		{"help", func(tb testing.TB) *OS {
			m := corpusContent(tb, tiledKeystrokeOS(tb, 2, 100, 30))
			m.UserConfig = config.DefaultConfig()
			m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
			m.ShowHelp = true
			return m
		}},
		{"quit-menu", func(tb testing.TB) *OS {
			m := corpusContent(tb, tiledKeystrokeOS(tb, 2, 100, 30))
			m.UserConfig = config.DefaultConfig()
			m.Settings.ModalDim = config.ModalDimDefault
			m.KeybindRegistry = config.NewKeybindRegistry(m.UserConfig)
			m.ShowQuitMenu = true
			return m
		}},
	}
	for _, sc := range scenes {
		t.Run(sc.name, func(t *testing.T) {
			if sc.name == "help" && runtime.GOOS != "linux" {
				t.Skip("the help lists this system's key names, and the golden holds the Linux ones")
			}
			m := sc.build(t)
			m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
			t.Cleanup(m.CloseScreen)
			got := dumpFrame(composeCells(t, m))
			path := filepath.Join("testdata", "frames", sc.name+".txt")
			if *updateFrames {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("no golden: run with -update-frames on the base: %v", err)
			}
			if got != string(want) {
				t.Errorf("frame %s differs from its golden:\n%s", sc.name, firstDiff(string(want), got))
			}
		})
	}
}

func corpusContent(tb testing.TB, m *OS) *OS {
	tb.Helper()
	w := m.Windows[0]
	w.LockIO()
	defer w.UnlockIO()
	for _, s := range []string{
		"\x1b[H\x1b[2J",
		"plain \x1b[1mbold\x1b[22m \x1b[2mfaint\x1b[22m \x1b[3mitalic\x1b[23m \x1b[5mblink\x1b[25m \x1b[7mrev\x1b[27m \x1b[9mstrike\x1b[29m\r\n",
		"\x1b[4munder\x1b[24m \x1b[4:3;58;2;255;0;0mcurly\x1b[4:0;59m \x1b[21mdouble\x1b[24m\r\n",
		"\x1b[31mred\x1b[39m \x1b[92mbright\x1b[39m \x1b[38;5;208midx\x1b[39m \x1b[38;2;10;200;30mrgb\x1b[39m \x1b[44mbg\x1b[49m \x1b[48;2;40;40;90mrgbbg\x1b[0m\r\n",
		"wide 漢字 emoji 👍🏽 flag 🇦🇪 zwj 👩‍💻 combining é\r\n",
		"\x1b]8;id=x;https://tuios.dev\x1b\\link\x1b]8;;\x1b\\ after\r\n",
		"\x1b[41m    \x1b[K\x1b[0m\r\n",
	} {
		_, _ = w.Terminal.Write([]byte(s))
	}
	for _, win := range m.Windows {
		win.MarkContentDirty()
	}
	return m
}

func corpusColor(c color.Color) string {
	switch v := c.(type) {
	case nil:
		return "-"
	case ansi.BasicColor:
		return fmt.Sprintf("a%d", v)
	case ansi.IndexedColor:
		return fmt.Sprintf("i%d", v)
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

func firstDiff(want, got string) string {
	wl, gl := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := range max(len(wl), len(gl)) {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g {
			return fmt.Sprintf("line %d\nwant: %q\ngot:  %q", i+1, w, g)
		}
	}
	return "same lines"
}
