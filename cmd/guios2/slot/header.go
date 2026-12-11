package slot

import (
	"embed"
	"runtime"
	"strconv"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

//go:embed icons/*.svg
var iconFiles embed.FS

func glyph(name string) *ui.SVG {
	b, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic("guios2: no icon " + name)
	}
	return ui.MustParseSVG(b)
}

var (
	splitRightIcon = glyph("f7-square-split-2x1")
	splitDownIcon  = glyph("f7-square-split-1x2")
	zoomIcon       = glyph("f7-arrow-up-left-arrow-down-right")
	unzoomIcon     = glyph("f7-arrow-down-right-arrow-up-left")
	closeIcon      = glyph("f7-xmark")
	promptIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M3 4.5 6.5 8 3 11.5M8.5 12H13"/></svg>`))
)

var harnessIcons = map[string]*ui.SVG{}

func init() {
	for name, logo := range map[string]string{
		"claude": "claude", "codex": "openai", "gemini": "googlegemini", "opencode": "opencode",
		"amp": "amp", "cursor-agent": "cursor", "copilot": "githubcopilot", "qwen": "qwen",
		"kimi": "kimi", "cline": "cline",
	} {
		harnessIcons[name] = glyph("si-" + logo)
	}
}

func harnessName(id string) string {
	switch id {
	case "claude-code":
		return "claude"
	case "gemini-cli":
		return "gemini"
	}
	return id
}

var (
	header = s.Of(s.Direction(s.Horizontal), s.Height(theme.PaneHeader), s.Padding(0, 8, 0, 12), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	title  = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true), s.Shrink(0))
	dir    = s.Of(s.FontSize(12), s.SingleLine(true), s.Shrink(1), s.Ellipsis("…"))
	gap    = s.Of(s.Grow(1), s.MinWidth(0))

	chip       = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.AccentText), s.Background(theme.AccentSoft), s.Radius(6), s.Padding(2, 8), s.SingleLine(true), s.NoShrink(true))
	exitedText = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Err), s.SingleLine(true), s.NoShrink(true))

	prompt   = s.Of(s.Width(16), s.Height(16), s.TextColor(theme.Text3), s.NoShrink(true))
	tileBox  = s.Of(s.Width(18), s.Height(18), s.NoShrink(true))
	tileFace = s.Of(s.Width(18), s.Height(18), s.Radius(5), s.Align(s.Center), s.Justify(s.Center))
	tileIcon = s.Of(s.Width(11), s.Height(11))
	tileDot  = s.Of(s.Position(s.Absolute), s.Top(-2), s.Right(-2), s.Width(8), s.Height(8), s.Radius(4),
		s.BorderWidth(1.5), s.BorderColor(theme.Pane))

	controls = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.NoShrink(true))
	button   = s.Of(s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(theme.Text3), s.NoShrink(true), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)))
	buttonIcon = s.Of(s.Width(15), s.Height(15))
)

// Header shows the v3 pane header: the tile, the title, the folder and,
// on the focused pane or under the pointer, the split, zoom and close
// buttons. An agent's tile is its program's logo, with a dot when it
// needs the user or has failed.
func Header(p Pane) {
	hovered := ui.NewSignal(false)
	multi := ui.NewMemo(func() bool { return len(p.Session.Panes.Get()) > 1 })
	c := ui.Current()
	row := ui.Row().Style(header).OnHover(hovered.Set)
	if p.ToggleMultifocus != nil {
		row.OnClick(func() {
			if c.Modifiers() == ui.Cmd|ui.Shift {
				p.ToggleMultifocus()
			}
		})
	}
	row.Children(func() {
		tile(p)
		ui.Text(p.Title).Style(title, s.TextColor(func() s.Color {
			if multi.Get() && !p.Focused.Get() {
				return theme.Text2()
			}
			return theme.Text()
		}))
		ui.Text(p.Dir).Style(dir, s.TextColor(theme.Text3))
		ui.Box().Style(gap)
		exited := ui.NewMemo(func() bool { return p.Status.Get() == proto.Exited })
		mf := ui.NewMemo(func() bool { return p.Multifocus != nil && p.Multifocus() })
		ui.Show(func() bool { return exited.Get() || mf.Get() }, func() {
			ui.Show(mf.Get, func() {
				ui.Text(locales.MultifocusChip()).Style(chip).Tooltip(locales.MultifocusChipTip(multifocusClick()))
			})
			ui.Show(exited.Get, func() {
				ui.Text(func() string { return locales.PaneExited(strconv.Itoa(p.Data.Get().ExitCode)) }).Style(exitedText)
				ui.Show(func() bool { return !multi.Get() && !hovered.Get() }, func() {
					paneButton(closeIcon, locales.PaneClose(), func() { p.Store.ClosePane(p.ID) })
				})
			})
		})
		ui.Show(func() bool { return hovered.Get() || p.Focused.Get() && multi.Get() }, func() {
			paneButtons(p, multi)
		})
	})
}

func tile(p Pane) {
	ui.Dynamic(func() {
		agent := harnessName(p.Agent.Get())
		if agent == "" {
			ui.Icon(promptIcon).Style(prompt)
			return
		}
		bg, fg := theme.Fill2(), theme.Text2()
		switch agent {
		case "claude":
			bg, fg = s.Hex("#d97757"), s.Hex("#ffffff")
		case "codex":
			bg, fg = s.Hex("#ffffff"), s.Hex("#0c0c0e")
		case "gemini":
			bg, fg = s.Hex("#1d2433"), s.Hex("#8ab4f8")
		}
		icon := harnessIcons[agent]
		ui.Box().Style(tileBox).Children(func() {
			ui.Row().Style(tileFace, s.Background(bg)).Children(func() {
				if icon != nil {
					ui.Icon(icon).Style(tileIcon, s.TextColor(fg))
				} else {
					ui.Icon(promptIcon).Style(tileIcon, s.TextColor(fg))
				}
			})
			ui.Show(func() bool { st := p.Status.Get(); return st == proto.Waiting || st == proto.Failed }, func() {
				ui.Box().Style(tileDot, s.Background(func() s.Color {
					if p.Status.Get() == proto.Failed {
						return theme.Err()
					}
					return theme.Need()
				}))
			})
		})
	})
}

func paneButtons(p Pane, multi ui.Reader[bool]) {
	canClose := func() bool { return multi.Get() || p.Status.Get() == proto.Exited }
	sess, id := p.Session.ID, p.ID
	ui.Row().Style(controls).Children(func() {
		paneButton(splitRightIcon, locales.ActionSplitRight(), func() { p.Store.Split(sess, id, "right") })
		paneButton(splitDownIcon, locales.ActionSplitDown(), func() { p.Store.Split(sess, id, "down") })
		ui.Show(multi.Get, func() {
			ui.Dynamic(func() {
				if p.Session.Zoomed.Get() == id {
					paneButton(unzoomIcon, locales.PaneShowAll(), func() { p.Store.Zoom(sess, id) })
					return
				}
				paneButton(zoomIcon, locales.ActionZoomPane(), func() { p.Store.Zoom(sess, id) })
			})
		})
		ui.Show(canClose, func() {
			paneButton(closeIcon, locales.PaneClose(), func() { p.Store.ClosePane(id) })
		})
	})
}

func paneButton(icon *ui.SVG, label string, fn func()) {
	ui.ButtonBase().Style(button).Label(label).Tooltip(label).OnClick(fn).Children(func() {
		ui.Icon(icon).Style(buttonIcon)
	})
}

func multifocusClick() string {
	if runtime.GOOS == "darwin" {
		return "⇧⌘-click"
	}
	return "Ctrl+Shift+click"
}
