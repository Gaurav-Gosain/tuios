package app

import (
	"image"
	"image/color"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"tuios.dev/vt"
)

type modalOverlay struct {
	id    string
	open  func(*OS) bool
	scrim bool
}

var modalOverlays = [...]modalOverlay{
	{id: "palette", open: func(m *OS) bool { return m.ShowCommandPalette }, scrim: true},
	{id: "launcher", open: func(m *OS) bool { return m.ShowLauncher }, scrim: true},
	{id: "goto", open: func(m *OS) bool { return m.gotoPicker.open }, scrim: true},
	{id: "agentmail", open: func(m *OS) bool { return m.ShowAgentMail }, scrim: true},
	{id: "inbox", open: func(m *OS) bool { return m.ShowInbox }},
	{id: overlayKindFiles, open: func(m *OS) bool { return m.explorer.open }},
	{id: overlayKindBuffers, open: func(m *OS) bool { return m.buffers.open }, scrim: true},
	{id: overlayKindTransfers, open: func(m *OS) bool { return m.transfers.open }, scrim: true},
	{id: "navigator", open: func(m *OS) bool { return m.navigator.open }, scrim: true},
	{id: "layout", open: func(m *OS) bool { return m.ShowLayoutPicker }, scrim: true},
	{id: "hostpicker", open: func(m *OS) bool { return m.ShowHostPicker }, scrim: true},
	{id: overlayKindPorts, open: func(m *OS) bool { return m.ports.open }, scrim: true},
	{id: overlayKindLocate, open: func(m *OS) bool { return m.locate.open }, scrim: true},
	{id: "settings", open: func(m *OS) bool { return m.ShowSettings }, scrim: true},
	{id: "keybinds", open: func(m *OS) bool { return m.ShowKeybindManager }, scrim: true},
	{id: "themepicker", open: func(m *OS) bool { return m.ShowThemePicker }},
	{id: "themeeditor", open: func(m *OS) bool { return m.themeEditor.open }},
	{id: "presetpicker", open: func(m *OS) bool { return m.presetPicker.open }, scrim: true},
	{id: "dockeditor", open: func(m *OS) bool { return m.ShowDockEditor }},
	{id: "sectioneditor", open: func(m *OS) bool { return m.ShowSectionEditor }},
	{id: "glyphpicker", open: func(m *OS) bool { return m.ShowGlyphPicker }},
	{id: "effectpicker", open: func(m *OS) bool { return m.ShowEffectPicker }},
	{id: "accent", open: func(m *OS) bool { return m.ShowAccentPicker }},
	{id: "rename", open: func(m *OS) bool { return m.Renaming() }, scrim: true},
	{id: overlayKindShot, open: func(m *OS) bool { return m.ShotPreview.Open }, scrim: true},
	{id: "quit", open: func(m *OS) bool { return m.ShowQuitMenu }, scrim: true},
	{id: "sessionclose", open: func(m *OS) bool { return m.ShowSessionClose }, scrim: true},
	{id: overlayKindRestart, open: func(m *OS) bool { return m.DaemonRestartOpen() }, scrim: true},
	{id: overlayKindUpgradeOffer, open: func(m *OS) bool { return m.UpgradeOfferOpen() }, scrim: true},
	{id: "filedialog", open: func(m *OS) bool { return m.FilePromptOpen() }, scrim: true},
	{id: "worktreeprompt", open: func(m *OS) bool { return m.WorktreePromptOpen() }, scrim: true},
	{id: overlayKindCopyDialog, open: func(m *OS) bool { return m.CopyDialogOpen() }, scrim: true},
	{id: overlayKindPluginApproval, open: func(m *OS) bool { return m.PluginApprovalOpen() }, scrim: true},
	{id: overlayKindIntegrationAsk, open: func(m *OS) bool { return m.IntegrationAskOpen() }, scrim: true},
	{id: overlayKindSimpleAsk, open: func(m *OS) bool { return m.SimpleAskOpen() }, scrim: true},
	{id: overlayKindMachineSheet, open: func(m *OS) bool { return m.MachineSheetOpen() }, scrim: true},
	{id: overlayKindTaskCapture, open: func(m *OS) bool { return m.TaskCaptureOpen() }, scrim: true},
	{id: overlayKindUpgradeConfirm, open: func(m *OS) bool { return m.UpgradeConfirmOpen() }, scrim: true},
	{id: overlayKindWorktreeUnlock, open: func(m *OS) bool { return m.WorktreeUnlockOpen() }, scrim: true},
	{id: overlayKindAskpass, open: func(m *OS) bool { return m.AskpassOpen() }, scrim: true},
	{id: "help", open: func(m *OS) bool { return m.ShowHelp }, scrim: true},
	{id: "tape-manager", open: func(m *OS) bool { return m.ShowTapeManager }, scrim: true},
	{id: "tape-review", open: func(m *OS) bool { return m.ShowTapeReview }, scrim: true},
	{id: overlayKindLogs, open: func(m *OS) bool { return m.ShowLogs }, scrim: true},
	{id: overlayKindMessage, open: func(m *OS) bool { return m.msgView.open }, scrim: true},
	{id: overlayKindReleaseNotes, open: func(m *OS) bool { return m.relNotes.open }, scrim: true},
	{id: "cache-stats", open: func(m *OS) bool { return m.ShowCacheStats }, scrim: true},
}

const maxModalOverlays = 64

const sidebarLayerID = "sidebar"

func init() {
	if len(modalOverlays) > maxModalOverlays {
		panic("modalOverlays lists more overlays than the open set has bits for")
	}
}

var modalIndex = func() map[string]int {
	idx := make(map[string]int, len(modalOverlays))
	for i, o := range modalOverlays {
		idx[o.id] = i
	}
	return idx
}()

func scrimBehind(id string) bool {
	i, ok := modalIndex[id]
	return ok && modalOverlays[i].scrim
}

func (m *OS) applyScrim(canvas *frameCanvas, dim int) {
	m.applyScrimIn(canvas, canvas.Bounds(), dim)
}

func (m *OS) applyScrimIn(canvas *frameCanvas, area image.Rectangle, dim int) {
	m.applyScrimAt(canvas, area, dim, config.SpotlightLevels-1)
}

func (m *OS) applyScrimAt(canvas *frameCanvas, area image.Rectangle, dim int, level uint8) {
	area = area.Intersect(canvas.Bounds())
	if area.Empty() {
		return
	}
	if dim <= 0 {
		return
	}
	faintOnly := theme.Depth() == chromekit.Depth16
	s := &m.motion.scrim
	if !faintOnly {
		s.setToward(m.scrimToward())
		s.setDesat(scrimDesat(dim))
		s.syncGround()
		s.syncLevels(dim)
		s.run.have = false
	}
	for _, line := range canvas.Lines[area.Min.Y:area.Max.Y] {
		for x := area.Min.X; x < min(area.Max.X, len(line)); x++ {
			cell := &line[x]
			if cell.Content == "" || vt.IsKittyPlaceholder(cell.Content) {
				continue
			}
			wasFaint := cell.Style.Attrs&uv.AttrFaint != 0
			if faintOnly {
				cell.Style.Attrs |= uv.AttrFaint
			} else {
				s.dimCell(cell, level)
			}
			if !wasFaint && faintIsInvisible(cell) {
				cell.Style.Attrs &^= uv.AttrFaint
			}
		}
	}
}

func scrimDesat(dim int) float64 {
	return float64(min(dim*5/2, scrimDesatMax)) / 100
}

const (
	scrimDesatMax  = 90
	shadowDimLight = 14
)

func (m *OS) dropShadow(canvas *frameCanvas, r image.Rectangle) {
	area := canvas.Bounds()
	if r.Empty() || theme.Depth() == chromekit.Depth16 || r.Max.X >= area.Max.X && r.Max.Y >= area.Max.Y {
		return
	}
	if r.Dx() >= area.Dx() && r.Dy() >= area.Dy()-1 || m.scrimToward() == nil {
		return
	}
	s := &m.motion.shadow
	s.noFaint = true
	s.syncGround()
	s.syncLevels(shadowDimLight)
	s.run.have = false
	const level = config.SpotlightLevels - 1
	x := r.Max.X
	if x < area.Max.X {
		for y := max(r.Min.Y, area.Min.Y); y < min(r.Max.Y, area.Max.Y); y++ {
			if y == r.Min.Y {
				s.halfShadow(canvas.Lines[y], x, "▄", level)
				continue
			}
			cell := &canvas.Lines[y][x]
			if cell.Content == "" || vt.IsKittyPlaceholder(cell.Content) {
				continue
			}
			s.dimCell(cell, level)
		}
	}
	if y := r.Max.Y; y < area.Max.Y {
		line := canvas.Lines[y]
		for x := max(r.Min.X+1, area.Min.X); x <= min(r.Max.X, area.Max.X-1); x++ {
			s.halfShadow(line, x, "▀", level)
		}
	}
}

func (s *cellShade) halfShadow(line []uv.Cell, x int, glyph string, level uint8) {
	if x < 0 || x >= len(line) {
		return
	}
	cell := &line[x]
	ground := cell.Style.Bg
	if isNilColor(ground) {
		ground = s.groundBg
	}
	if vt.IsKittyPlaceholder(cell.Content) || !s.dimmable(ground) {
		return
	}
	if cell.Content == "" {
		for lead := x - 1; lead >= 0; lead-- {
			if line[lead].Content != "" {
				if line[lead].Width > 1 {
					line[lead].Content, line[lead].Width = " ", 1
				}
				break
			}
		}
	} else if cell.Width > 1 {
		for i := x + 1; i < min(x+cell.Width, len(line)); i++ {
			line[i].Content, line[i].Width = " ", 1
		}
	}
	bg := cell.Style.Bg
	fg := s.blendCached(ground, level, s.levels[level])
	*cell = uv.Cell{Content: glyph, Width: 1}
	cell.Style.Fg, cell.Style.Bg = fg, bg
}

func faintIsInvisible(cell *uv.Cell) bool {
	return cell.Content == " " && isNilColor(cell.Style.Bg) &&
		cell.Style.Attrs&uv.AttrReverse == 0 && cell.Style.Underline == 0
}

func (m *OS) scrimToward() color.Color {
	if t := theme.Current(); t != nil {
		if theme.GroundIsLight(t.Bg) {
			return theme.AsColor(t.Bg)
		}
		return nil
	}
	if m.host.bg != nil && m.host.light {
		return m.host.bg
	}
	return nil
}

func (m *OS) scrimDialogGround(canvas *frameCanvas, r image.Rectangle, dim int) {
	r = r.Intersect(canvas.Bounds())
	if r.Empty() || dim <= 0 || theme.Depth() == chromekit.Depth16 || overlay.Raised(theme.UI()) {
		return
	}
	corner := canvas.Lines[r.Min.Y]
	if r.Min.X >= len(corner) {
		return
	}
	ground := corner[r.Min.X].Style.Bg
	s := &m.motion.scrim
	const level = config.SpotlightLevels - 1
	for _, line := range canvas.Lines[r.Min.Y:r.Max.Y] {
		for x := r.Min.X; x < min(r.Max.X, len(line)); x++ {
			cell := &line[x]
			if cell.Content == "" || vt.IsKittyPlaceholder(cell.Content) || !sameGround(cell.Style.Bg, ground) {
				continue
			}
			fg, attrs := cell.Style.Fg, cell.Style.Attrs
			s.dimCell(cell, level)
			cell.Style.Fg, cell.Style.Attrs = fg, attrs
		}
	}
}

func sameGround(a, b color.Color) bool {
	if isNilColor(a) || isNilColor(b) {
		return isNilColor(a) && isNilColor(b)
	}
	return sameColor(a, b)
}
