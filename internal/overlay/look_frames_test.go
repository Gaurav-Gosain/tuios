package overlay_test

import (
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	tint "github.com/lrstanley/bubbletint/v2"
	"tuios.dev/shot"
	"tuios.dev/ui"
)

// TestLookFrames draws the overlay parts at four themes and three depths into
// LOOK_FRAMES, one PNG each, for a person to look at.
func TestLookFrames(t *testing.T) {
	out := os.Getenv("LOOK_FRAMES")
	if out == "" {
		t.Skip("LOOK_FRAMES unset")
	}
	font, _ := os.ReadFile("/usr/share/fonts/TTF/JetBrainsMonoNerdFontMono-Regular.ttf")
	bold, _ := os.ReadFile("/usr/share/fonts/TTF/JetBrainsMonoNerdFontMono-Bold.ttf")
	overlay.SetNerdFonts(true)
	for _, th := range []struct{ id, name string }{
		{"", "dark"}, {"catppuccin_latte", "latte"}, {"tokyonight", "tokyonight"}, {"ember", "ember"},
	} {
		for _, d := range []struct {
			name string
			prof colorprofile.Profile
			dep  chromekit.Depth
		}{
			{"truecolor", colorprofile.TrueColor, chromekit.DepthTrueColor},
			{"256", colorprofile.ANSI256, chromekit.Depth256},
			{"16", colorprofile.ANSI, chromekit.Depth16},
		} {
			if err := theme.Initialize(th.id); err != nil {
				t.Fatal(err)
			}
			sp := shot.XTermPalette()
			if th.id == "" {
				theme.SetHostGround(color.RGBA{0, 0, 0, 255}, false)
				sp.BG, sp.FG = shot.RGB(0, 0, 0), shot.RGB(0xe5, 0xe5, 0xe5)
			} else if tn, ok := tint.GetTint(th.id); ok {
				sp = shotPalette(tn)
			}
			theme.SetColorProfile(d.prof)
			chromekit.SetDepth(d.dep)
			p := theme.UIPtr()
			scr := uv.NewScreenBuffer(124, 40)
			scr.Method = ansi.GraphemeWidth
			place(&scr, palettePanel(p), 2, 1)
			place(&scr, dialog(p), 66, 1)
			place(&scr, tabsPanel(p), 66, 14)
			place(&scr, boxes(p), 2, 22)
			strip, _ := overlay.FitHintStrip([]overlay.Hint{{Key: "ctrl+b", Label: "prefix"}, {Key: "?", Label: "help"}, {Key: "/", Label: "search"}}, 60, nil, p)
			place(&scr, strip, 2, 38)
			place(&scr, topBar(p, 58), 64, 38)
			g := shot.FromScreen(&scr, sp)
			fr := shot.BuildFrame(shot.FrameSpec{Frame: "none", Scale: 2, Font: shot.Font{Data: font}, BoldFont: shot.Font{Data: bold}}, shot.FrameInputs{Palette: sp})
			png, err := shot.Render(shot.FormatPNG, g, fr)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(out, th.name+"-"+d.name+".png"), png, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func shotPalette(t *tint.Tint) *shot.Palette {
	p := shot.XTermPalette()
	conv := func(c *tint.Color) shot.Color {
		r, g, b, _ := theme.AsColor(c).RGBA()
		return shot.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
	}
	p.FG, p.BG = conv(t.Fg), conv(t.Bg)
	for i, c := range []*tint.Color{t.Black, t.Red, t.Green, t.Yellow, t.Blue, t.Purple, t.Cyan, t.White,
		t.BrightBlack, t.BrightRed, t.BrightGreen, t.BrightYellow, t.BrightBlue, t.BrightPurple, t.BrightCyan, t.BrightWhite} {
		p.ANSI[i] = conv(c)
	}
	return p
}

func st(fg, bg color.Color) lipgloss.Style {
	s := lipgloss.NewStyle()
	if fg != nil {
		s = s.Foreground(fg)
	}
	if bg != nil {
		s = s.Background(bg)
	}
	return s
}

func row(p *chromekit.Palette, left, right string, w int, rs chromekit.RowState) string {
	g := p.Ground(rs, p.Surface)
	fg := p.FgDim
	if rs.Cursor {
		fg = p.Fg
	}
	l := st(fg, g).Bold(rs.Cursor).Render("  " + left)
	r := st(p.FgMute, g).Render(right)
	gap := w - 2 - ansi.StringWidth(left) - ansi.StringWidth(right)
	return p.Row(l+st(nil, g).Render(strings.Repeat(" ", max(gap, 1)))+r, w, rs, p.Surface)
}

func palettePanel(p *chromekit.Palette) string {
	w := 52
	var b []string
	b = append(b, st(p.Accent, p.Surface).Render(chromekit.Sigil())+st(p.Fg, p.Surface).Render("theme")+st(p.FgMute, p.Surface).Render(strings.Repeat(" ", w-24)+"4 of 158 commands"))
	b = append(b, "")
	b = append(b, st(p.FgDim, p.Surface).Bold(true).Render("View"))
	b = append(b, row(p, "Pick a theme", "prefix+t", w, chromekit.RowState{Cursor: true, Focused: true}))
	b = append(b, row(p, "Preview the next theme", "prefix+]", w, chromekit.RowState{Hover: true}))
	b = append(b, row(p, "Follow the terminal theme", "", w, chromekit.RowState{}))
	b = append(b, st(p.FgDim, p.Surface).Bold(true).Render("Window"))
	b = append(b, row(p, "Reset the theme of this window", "", w, chromekit.RowState{Cursor: true}))
	s, _ := kitpanel.Render(kitpanel.Panel{Title: "Command palette", Width: w, Body: len(b), Boxed: kitpanel.Boxed(p),
		Hints: []overlay.Hint{{Key: "↑↓", Label: "move"}, {Key: "↵", Label: "run"}, {Key: "esc", Label: "close"}}}, p, true, b)
	return s
}

func dialog(p *chromekit.Palette) string {
	w := 44
	bg := overlay.DialogGround(p)
	pad := st(nil, bg).Render(" ")
	body := []string{
		"",
		pad + st(p.Fg, bg).Bold(true).Render("Close this window?"),
		pad + st(p.FgDim, bg).Render("The shell in it is still running."),
		"",
		pad + overlay.Pill("Cancel", p.Card, chromekit.Readable(p.Fg, p.Card), bg, false) + st(nil, bg).Render(" ") + overlay.Pill("Close", p.Accent, p.PillFg, bg, true),
		"",
	}
	s, _ := overlay.Dialog{Title: "Close window", Width: w, Body: strings.Join(body, "\n"),
		Hints: []overlay.Hint{{Key: "↵", Label: "close"}, {Key: "esc", Label: "cancel"}}}.Render(p)
	return s
}

func tabsPanel(p *chromekit.Palette) string {
	w := 48
	bg := p.Surface
	var b []string
	b = append(b, row(p, "build    working", "2m", w, chromekit.RowState{Cursor: true, Focused: true}))
	b = append(b, row(p, "review   needs you", "5m", w, chromekit.RowState{}))
	b = append(b, row(p, "docs     done", "1h", w, chromekit.RowState{}))
	b = append(b, "")
	b = append(b, overlay.Badge("working", ui.Info, bg, p)+st(nil, bg).Render(" ")+overlay.Badge("needs you", ui.Warning, bg, p)+st(nil, bg).Render(" ")+overlay.Badge("done", ui.Success, bg, p)+st(nil, bg).Render(" ")+overlay.Badge("failed", ui.Danger, bg, p))
	b = append(b, "")
	b = append(b, overlay.KeyBadges([]string{"ctrl", "b"}, bg, p)+st(p.FgDim, bg).Render("  motion ")+overlay.Toggle(true, false, bg, p)+st(p.FgDim, bg).Render("  look ")+overlay.Cycler("full", true, bg, p))
	s, _ := kitpanel.Render(kitpanel.Panel{Title: "Agents", Width: w, Tabs: []string{"Agents", "Panes", "Sessions"}, Body: len(b), Boxed: kitpanel.Boxed(p),
		Hints: []overlay.Hint{{Key: "↵", Label: "open"}, {Key: "tab", Label: "next"}}}, p, true, b)
	return s
}

func boxes(p *chromekit.Palette) string {
	bg := p.Surface
	a := overlay.Box{Title: "Search", Note: "3 of 9", Width: 26, Active: true, Lines: []string{st(p.Fg, bg).Render(" theme"), "", st(p.FgMute, bg).Render(" type to filter")}}.Render(bg, p)
	b := overlay.Box{Title: "Preview", Footer: "loading", Width: 26, Lines: []string{st(p.FgDim, bg).Render(" line one"), st(p.FgDim, bg).Render(" line two"), ""}}.Render(bg, p)
	var rows []string
	pad := st(nil, bg).Render("  ")
	for i := range a {
		rows = append(rows, pad+a[i]+pad+b[i]+pad)
	}
	w := ansi.StringWidth(rows[0])
	blank := st(nil, bg).Render(strings.Repeat(" ", w))
	return blank + "\n" + strings.Join(rows, "\n") + "\n" + blank
}

func place(scr *uv.ScreenBuffer, s string, x, y int) {
	lines := strings.Split(s, "\n")
	w := 0
	for _, l := range lines {
		w = max(w, ansi.StringWidth(l))
	}
	uv.NewStyledString(s).Draw(scr, uv.Rect(x, y, w, len(lines)))
}

func topBar(p *chromekit.Palette, w int) string {
	pad := st(nil, p.Panel).Render(" ")
	s := pad + overlay.Badge("COPY", ui.Accent, p.Panel, p) + pad + overlay.Badge("spotlight", ui.Warning, p.Panel, p) + pad +
		overlay.Badge("calm", ui.Neutral, p.Panel, p) + pad + overlay.Badge("REC 12:04", ui.Danger, nil, p) + pad
	return s + st(nil, p.Panel).Render(strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)))
}
