package app

import (
	"image/color"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func TestDockAndSidebarTextOnLightTerminal(t *testing.T) {
	prev := theme.CurrentThemeID()
	t.Cleanup(func() { _ = theme.Initialize(prev) })
	for _, id := range []string{theme.NoneID, "nord"} {
		t.Run(id, func(t *testing.T) {
			if err := theme.Initialize(id); err != nil {
				t.Fatal(err)
			}
			m := keystrokeOS(t, 2, 140, 40)
			m.UserConfig = config.DefaultConfig()
			m.Settings.SidebarEnabled = true
			m.Settings.SidebarWidth = 24
			m.Settings.SidebarPosition = "right"
			m.Settings.SidebarSections = "sessions,terminals,files"
			m.Windows[0].CustomName = "Agent"
			m.Windows[1].CustomName = "Shell"
			m.Windows[0].AgentState = "needs_input"
			m.SessionName = "review"
			bg := color.RGBA{239, 241, 245, 255}
			m.setHostBg(bg)
			m.ShowNotification("Inbox ctrl+b i  Question pending", "info", time.Minute)
			dock, _ := m.renderDockString()
			side, _ := m.sidebarPanel()
			for _, part := range []struct{ text, want string }{{dock, "Inbox"}, {side, "Shell"}} {
				if !strings.Contains(ansi.Strip(part.text), part.want) {
					t.Errorf("missing %q in %q", part.want, ansi.Strip(part.text))
				}
				checkRailText(t, part.text, bg)
			}
		})
	}
}

func checkRailText(t *testing.T, text string, ground color.Color) {
	t.Helper()
	for _, row := range strings.Split(text, "\n") {
		w := ansi.StringWidth(row)
		if w == 0 {
			continue
		}
		buf := uv.NewScreenBuffer(w, 1)
		buf.Method = ansi.GraphemeWidth
		uv.NewStyledString(row).Draw(buf, uv.Rect(0, 0, w, 1))
		for x := range w {
			cell := buf.CellAt(x, 0)
			if cell == nil || cell.Style.Fg == nil || strings.Trim(cell.Content, " │─▎") == "" {
				continue
			}
			bg := ground
			if cell.Style.Bg != nil {
				bg = cell.Style.Bg
			}
			if got := theme.ContrastRatio(cell.Style.Fg, bg); got < theme.ContrastFloor {
				t.Errorf("%q in %q measures %.3f:1 (%s on %s)", cell.Content, ansi.Strip(row), got, colorHex(cell.Style.Fg), colorHex(bg))
				break
			}
		}
	}
}
