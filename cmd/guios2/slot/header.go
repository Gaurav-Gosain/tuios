package slot

import (
	"embed"
	"runtime"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/layout"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/commands"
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
	zoomIcon       = glyph("f7-arrow-up-left-arrow-down-right")
	unzoomIcon     = glyph("f7-arrow-down-right-arrow-up-left")
	closeIcon      = glyph("f7-xmark")
	promptIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M3 4.5 6.5 8 3 11.5M8.5 12H13"/></svg>`))
	sparkleIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"><path d="M8 2v12M2 8h12M3.8 3.8l8.4 8.4M12.2 3.8l-8.4 8.4"/></svg>`))
	checkIcon      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><circle cx="8" cy="8" r="6"/><path d="m5.5 8.2 1.7 1.7 3.3-3.5"/></svg>`))
	floatIcon      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><rect x="5.5" y="2.5" width="8.5" height="7" rx="1.5"/><path d="M3.2 6.2H3A1.5 1.5 0 0 0 1.5 7.7V12A1.5 1.5 0 0 0 3 13.5h6.5a1.5 1.5 0 0 0 1.5-1.3"/></svg>`))
	pulseIcon      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"><path d="M1.5 8h2.6l1.7-4 2.6 8 1.8-4h4.3"/></svg>`))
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
	header = s.Of(s.Direction(s.Horizontal), s.Height(theme.PaneHeader), s.Padding(0, 10, 0, 14), s.Gap(6), s.Align(s.Center), s.NoShrink(true),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line))
	leftGroup = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Overflow(s.Clip))
	title     = s.Of(s.FontSize(14), s.FontWeight(s.Semibold), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.Ellipsis("…"))
	dir       = s.Of(s.FontSize(13), s.SingleLine(true), s.Shrink(2), s.MinWidth(0), s.Ellipsis("…"))

	chip       = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.AccentText), s.Background(theme.AccentSoft), s.Radius(6), s.Padding(2, 8), s.SingleLine(true), s.NoShrink(true))
	exitedText = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Err), s.SingleLine(true), s.NoShrink(true))

	prompt    = s.Of(s.Width(16), s.Height(16), s.TextColor(theme.Text3), s.NoShrink(true))
	floatMark = s.Of(s.Width(14), s.Height(14), s.NoShrink(true))
	floatChip = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.Padding(0, 4, 0, 0), s.NoShrink(true), s.TextColor(theme.Text2))
	tileBox   = s.Of(s.Width(20), s.Height(20), s.NoShrink(true))
	tileFace  = s.Of(s.Width(20), s.Height(20), s.Radius(5), s.Align(s.Center), s.Justify(s.Center))
	tileIcon  = s.Of(s.Width(12), s.Height(12))
	tileDot   = s.Of(s.Position(s.Absolute), s.Top(-2), s.Right(-2), s.Width(8), s.Height(8), s.Radius(4),
		s.BorderWidth(1.5), s.BorderColor(theme.Pane))

	controls = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.NoShrink(true))
	closeSep = s.Of(s.Width(1), s.Height(14), s.Margin(0, 2), s.NoShrink(true))
	button   = s.Of(s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(theme.Text3), s.NoShrink(true), s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)))
	buttonIcon = s.Of(s.Width(15), s.Height(15))
)

func shortenLeft(path string, maxLen int) string {
	if len(path) <= maxLen {
		return path
	}
	parts := strings.Split(path, "/")
	if len(parts) >= 2 {
		tail := parts[len(parts)-2] + "/" + parts[len(parts)-1]
		if len(tail)+2 <= maxLen {
			return "…/" + tail
		}
		last := parts[len(parts)-1]
		if len(last)+2 <= maxLen {
			return "…/" + last
		}
	}
	return "…" + path[len(path)-maxLen+1:]
}

func sigGet[T any](sig *ui.Signal[T]) T {
	var zero T
	if sig == nil {
		return zero
	}
	return sig.Get()
}

func sigPeek[T any](sig *ui.Signal[T]) T {
	var zero T
	if sig == nil {
		return zero
	}
	return sig.Peek()
}

func effectiveStatus(p Pane) proto.Status {
	if p.Store != nil && p.ID != "" {
		return p.Store.PaneStatus(p.ID)
	}
	return sigGet(p.Status)
}

func paneSubtitle(p Pane) string {
	switch effectiveStatus(p) {
	case proto.Working:
		return locales.StatusWorking()
	case proto.Waiting:
		return locales.StatusNeedsYou()
	case proto.Failed:
		return locales.StatusFailed()
	}
	proc := sigGet(p.Process)
	titleStr := sigGet(p.Title)
	d := sigPeek(p.Data)
	if proc != "" && !proto.IsShellName(proc) && !strings.EqualFold(proc, titleStr) && proc != "sleep" {
		return proc
	}
	if d.Shell != "" && strings.EqualFold(titleStr, "shell") && !strings.EqualFold(d.Shell, titleStr) {
		return d.Shell
	}
	dirStr := sigGet(p.Dir)
	if dirStr == "" {
		return ""
	}
	sessDir := ""
	if p.Session != nil {
		sd := sigPeek(p.Session.Data)
		sessDir = proto.ShortDir(sd.WorkDir())
	}
	if sessDir != "" && dirStr == sessDir {
		return ""
	}
	if strings.EqualFold(dirStr, titleStr) || strings.EqualFold(proto.DirName(dirStr), titleStr) {
		return ""
	}
	return shortenLeft(dirStr, 26)
}

// Header shows the Iris pane header: tinted surface, kind icon, title,
// smart program or shortened folder subtitle, and crisp controls on both
// focused and unfocused panes.
func Header(p Pane) {
	multi := ui.NewMemo(func() bool { return len(p.Session.Panes.Get()) > 1 || sigGet(p.Session.PendingSplit) != nil })
	ui.Show(func() bool {
		return p.Rect != nil && p.Rect.Get().H > 0 && (p.Rect.Get().H < layout.FullHeaderAt || p.Rect.Get().W < 190)
	}, func() {
		hovered := ui.NewSignal(false)
		hideTitle := func() bool { return p.ID != "" && hovered.Get() && p.Rect.Get().W < 80 }
		thin := ui.Row().Style(s.Height(layout.ThinHeader), s.Padding(0, 4), s.Justify(s.Center), s.NoShrink(true), s.Align(s.Center), s.Background(theme.PaneHdr)).OnHover(hovered.Set).ContextMenu(paneMenu(p))
		titleDrag(thin, p)
		thin.Children(func() {
			floatSign(p)
			ui.Text(p.Title).Hidden(hideTitle).Style(title, s.Grow(1), s.Margin(0, 5), s.FontSize(12), s.TextColor(func() s.Color {
				if p.Focused.Get() {
					return theme.AccentText()
				}
				return theme.Text2()
			}))
			if p.ID != "" {
				paneButtons(p, multi, hovered, true)
			}
		})
	}, func() { fullHeader(p, multi) })
}

func titleDrag(row ui.Element, p Pane) {
	var from ui.Point
	click := false
	if p.DragTitle == nil && p.Click == nil {
		return
	}
	row.OnPointer(func(e ui.PointerEvent) {
		if p.DragTitle != nil {
			p.DragTitle(e)
		}
		switch {
		case e.Kind == ui.PointerPress:
			from, click = e.Window, e.Button == 0
		case e.Kind == ui.PointerRelease && click && p.Click != nil:
			if x, y := e.Window.X-from.X, e.Window.Y-from.Y; x*x+y*y < 16 {
				p.Click()
			}
			click = false
		}
	})
}

func fullHeader(p Pane, multi ui.Reader[bool]) {
	hovered := ui.NewSignal(false)
	tiny := func() bool { return multi.Get() && p.Rect != nil && p.Rect.Get().W < 108 }
	c := ui.Current()
	row := ui.Row().Style(header, s.Dynamic(func() s.Attr {
		if tiny() {
			return s.Of(s.Padding(0, 4), s.Gap(0), s.Justify(s.Center))
		}
		return s.Attr{}
	}), s.Background(func() s.Color {
		if p.Focused.Get() {
			return theme.PaneHdrFocus()
		}
		return theme.PaneHdr()
	})).OnHover(hovered.Set)
	row.ContextMenu(paneMenu(p))
	titleDrag(row, p)
	if p.ToggleMultifocus != nil {
		row.OnClick(func() {
			if c.Modifiers() == ui.Cmd|ui.Shift {
				p.ToggleMultifocus()
			}
		})
	}
	row.Children(func() {
		ui.Row().Style(leftGroup).Hidden(tiny).Children(func() {
			tile(p)
			ui.Text(p.Title).Style(title, s.TextColor(func() s.Color {
				if multi.Get() && !p.Focused.Get() {
					return theme.Text()
				}
				return theme.Text()
			}))
			subtitle := ui.NewMemo(func() string { return paneSubtitle(p) })
			ui.Text(subtitle).Style(dir, s.TextColor(func() s.Color {
				switch effectiveStatus(p) {
				case proto.Working:
					return theme.AccentText()
				case proto.Waiting:
					return theme.Need()
				case proto.Failed:
					return theme.Err()
				default:
					return theme.Text3()
				}
			}))
		})
		exited := ui.NewMemo(func() bool { return sigGet(p.Status) == proto.Exited })
		mf := ui.NewMemo(func() bool { return p.Multifocus != nil && p.Multifocus() })
		acc := ui.NewMemo(func() string { return sigGet(p.Accent) })
		floats := ui.NewMemo(func() bool { return p.Floating != nil && p.Floating() })
		ui.Show(func() bool { return !tiny() && (exited.Get() || mf.Get() || acc.Get() != "" || floats.Get()) }, func() {
			ui.Show(floats.Get, func() {
				ui.Row().Style(floatChip).Tooltip(floatTip).Children(func() {
					ui.Icon(floatIcon).Style(floatMark).Label("Floating pane")
					ui.Text("Floating").Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true)).
						Hidden(func() bool { return p.Rect != nil && p.Rect.Get().W < 300 })
				})
			})
			ui.Show(func() bool { return acc.Get() != "" }, func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color { return theme.NamedAccentColor(acc.Get()) }))
			})
			ui.Show(mf.Get, func() {
				ui.Text(locales.MultifocusChip()).Style(chip).Tooltip(locales.MultifocusChipTip(multifocusClick()))
			})
			ui.Show(exited.Get, func() {
				ui.Text(func() string { return locales.PaneExited(strconv.Itoa(sigGet(p.Data).ExitCode)) }).Style(exitedText)
				ui.Show(func() bool { return !multi.Get() && !hovered.Get() }, func() {
					paneButton(closeIcon, commands.Name("close_window"), func() { p.Store.ClosePane(p.ID) }, button)
				})
			})
		})
		paneButtons(p, multi, hovered, false)
	})
}

func paneKind(agent, proc string) string {
	if agent != "" {
		return "agent:" + agent
	}
	low := strings.ToLower(proc)
	switch {
	case strings.Contains(low, "test") || strings.Contains(low, "watch"):
		return "test"
	case strings.Contains(low, "serve") || strings.Contains(low, "server") || strings.Contains(low, "4040"):
		return "server"
	}
	return "shell"
}

const floatTip = "This pane floats over the tiles"

func floatSign(p Pane) {
	if p.Floating == nil {
		return
	}
	ui.Show(p.Floating, func() {
		ui.Icon(floatIcon).Style(floatMark, s.TextColor(theme.Text2)).Label("Floating").Tooltip(floatTip)
	})
}

func tile(p Pane) {
	kind := ui.NewMemo(func() string { return paneKind(harnessName(sigGet(p.Agent)), sigGet(p.Process)+" "+sigPeek(p.Title)) })
	ui.DynamicOn(kind.Get, func(k string) {
		if !strings.HasPrefix(k, "agent:") {
			switch k {
			case "test":
				ui.Icon(checkIcon).Style(prompt, s.TextColor(theme.Ok))
			case "server":
				ui.Icon(pulseIcon).Style(prompt, s.TextColor(theme.Text3))
			default:
				ui.Icon(promptIcon).Style(prompt, s.TextColor(theme.Text3))
			}
			return
		}
		agent := strings.TrimPrefix(k, "agent:")
		icon := harnessIcons[agent]
		if icon == nil {
			icon = sparkleIcon
		}
		ui.Box().Style(tileBox).Children(func() {
			ui.Row().Style(tileFace, s.Background(theme.AccentSoft)).Children(func() {
				ui.Icon(icon).Style(tileIcon, s.TextColor(theme.AccentText))
			})
			ui.Show(func() bool { st := effectiveStatus(p); return st == proto.Waiting || st == proto.Failed }, func() {
				ui.Box().Style(tileDot, s.Background(func() s.Color {
					if effectiveStatus(p) == proto.Failed {
						return theme.Err()
					}
					return theme.Need()
				}))
			})
		})
	})
}

// PaneRunning reports whether a foreground program or agent is running in p.
// Idle shells and exited panes return false so they close without confirmation.
func PaneRunning(p *store.Pane) bool {
	if p == nil {
		return false
	}
	st := sigPeek(p.Status)
	if st == proto.Exited {
		return false
	}
	if st == proto.Working || st == proto.Waiting {
		return true
	}
	if strings.TrimSpace(sigPeek(p.Agent)) != "" {
		return true
	}
	proc := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(sigPeek(p.Process)), "-"))
	if proc == "" {
		return false
	}
	sh := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(sigPeek(p.Data).Shell), "-"))
	if proc == sh {
		return false
	}
	switch proc {
	case "zsh", "bash", "fish", "sh", "dash", "ksh", "tcsh", "csh", "nu", "pwsh", "cmd", "login":
		return false
	}
	return true
}

func paneButtons(p Pane, multi, hovered ui.Reader[bool], thin bool) {
	style := button
	if thin {
		style = s.Of(button, s.Width(20), s.Height(20))
	}
	add := func(icon *ui.SVG, label string, fn func()) {
		paneButton(icon, label, fn, style)
	}
	canClose := func() bool { return !thin || !multi.Get() || p.Rect.Get().W >= 50 }
	showSplit := func() bool {
		return !thin && (p.Rect == nil || p.Rect.Get().W >= 152) && (p.Focused.Get() || hovered.Get())
	}
	confirmClose := ui.NewSignal(false)
	sess, id := p.Session.ID, p.ID
	requestClose := func() {
		if PaneRunning(p.Pane) {
			confirmClose.Set(true)
			return
		}
		p.Store.ClosePane(id)
	}
	visible := func() bool { return hovered.Get() || (!thin && multi.Get()) || confirmClose.Get() }
	ui.Show(visible, func() {
		ui.Row().Style(controls).Children(func() {
			if id == "" {
				for _, icon := range []*ui.SVG{splitRightIcon, zoomIcon, closeIcon} {
					if icon == closeIcon {
						ui.Box().Style(closeSep, s.Background(theme.Line))
					}
					ui.Box().Style(button).Children(func() { ui.Icon(icon).Style(buttonIcon) })
				}
				return
			}
			ui.Show(showSplit, func() {
				add(splitRightIcon, commands.Name("split_vertical"), func() { p.Store.Split(sess, id, "right") })
			})
			ui.Show(multi.Get, func() {
				ui.Dynamic(func() {
					if sigGet(p.Session.Zoomed) == id {
						add(unzoomIcon, commands.Name("prefix_fullscreen"), func() { p.Store.Zoom(sess, id) })
						return
					}
					add(zoomIcon, commands.Name("prefix_fullscreen"), func() { p.Store.Zoom(sess, id) })
				})
			})
			ui.Show(canClose, func() {
				ui.Show(func() bool { return !thin && multi.Get() }, func() {
					ui.Box().Style(closeSep, s.Background(theme.Line))
				})
				add(closeIcon, commands.Name("close_window"), requestClose)
			})
		})
		ui.Show(confirmClose.Get, func() {
			ui.AlertDialog(confirmClose,
				func() string { return locales.ConfirmCloseTitle(sigGet(p.Title)) },
				func() string {
					proc := sigGet(p.Process)
					if proc == "" {
						proc = sigGet(p.Title)
					}
					return proc + " is running in this window."
				},
				ui.AlertButton{Label: commands.Name("close_window"), Destructive: true, OnClick: func() { p.Store.ClosePane(id) }},
				ui.AlertButton{Label: locales.CommonCancel()},
			)
		})
	})
}

func paneButton(icon *ui.SVG, label string, fn func(), style s.Attr) {
	ui.ButtonBase().Style(style).KeepFocus().Label(label).Tooltip(label).OnClick(fn).Children(func() {
		ui.Icon(icon).Style(buttonIcon)
	})
}

func multifocusClick() string {
	if runtime.GOOS == "darwin" {
		return "⇧⌘-click"
	}
	return "Ctrl+Shift+click"
}

func paneMenu(p Pane) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if p.Menu != nil {
			p.Menu(m)
		}
	}
}
