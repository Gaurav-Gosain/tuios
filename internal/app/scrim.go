package app

import (
	"image"
	"image/color"

	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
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
	{id: overlayKindSlowCmds, open: func(m *OS) bool { return m.slowCmds.open }, scrim: true},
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
	{id: overlayKindEnvApproval, open: func(m *OS) bool { return m.EnvApprovalOpen() }, scrim: true},
	{id: overlayKindIntegrationAsk, open: func(m *OS) bool { return m.IntegrationAskOpen() }, scrim: true},
	{id: overlayKindSimpleAsk, open: func(m *OS) bool { return m.SimpleAskOpen() }, scrim: true},
	{id: overlayKindMachineSheet, open: func(m *OS) bool { return m.MachineSheetOpen() }, scrim: true},
	{id: overlayKindTaskCapture, open: func(m *OS) bool { return m.TaskCaptureOpen() }, scrim: true},
	{id: overlayKindAccess, open: func(m *OS) bool { return m.AccessOpen() }, scrim: true},
	{id: overlayKindUpgradeConfirm, open: func(m *OS) bool { return m.UpgradeConfirmOpen() }, scrim: true},
	{id: overlayKindWorktreeUnlock, open: func(m *OS) bool { return m.WorktreeUnlockOpen() }, scrim: true},
	{id: overlayKindAskpass, open: func(m *OS) bool { return m.AskpassOpen() }, scrim: true},
	{id: "help", open: func(m *OS) bool { return m.ShowHelp }, scrim: true},
	{id: "tape-manager", open: func(m *OS) bool { return m.ShowTapeManager }, scrim: true},
	{id: "tape-review", open: func(m *OS) bool { return m.ShowTapeReview }, scrim: true},
	{id: overlayKindLogs, open: func(m *OS) bool { return m.ShowLogs }, scrim: true},
	{id: overlayKindMessage, open: func(m *OS) bool { return m.msgView.open }, scrim: true},
	{id: overlayKindReleaseNotes, open: func(m *OS) bool { return m.relNotes.open }, scrim: true},
	{id: overlayKindHelpAnswer, open: func(m *OS) bool { return m.helpAnswer.open }, scrim: true},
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
	key := scrimKey{shade: s.key(), faintOnly: faintOnly, level: level}
	tm, bm := &m.motion.scrimText, &m.motion.scrimBlank
	tm.at(canvas.Tab, key)
	bm.at(canvas.Tab, key)
	scrim := func(blank bool) func(*kcell.Style) {
		return func(st *kcell.Style) {
			wasFaint := st.Attrs&kcell.Faint != 0
			if faintOnly {
				st.Attrs |= kcell.Faint
			} else {
				s.dimStyle(st, level)
			}
			if blank && !wasFaint && faintIsInvisible(st) {
				st.Attrs &^= kcell.Faint
			}
		}
	}
	text, blank := scrim(false), scrim(true)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		line := canvas.Row(y)
		for x := area.Min.X; x < area.Max.X; x++ {
			c := &line[x]
			if c.Width == 0 || kittyCell(c) {
				continue
			}
			if c.Rune == ' ' && c.Flags == 0 {
				c.Style = bm.id(c.Style, blank)
				continue
			}
			c.Style = tm.id(c.Style, text)
		}
	}
}

type scrimKey struct {
	shade     shadeKey
	faintOnly bool
	level     uint8
}

func kittyCell(c *kcell.Cell) bool {
	return c.Flags&kcell.FlagPlaceholder != 0 || (c.Flags == 0 && c.Rune == kittyPlaceholderRune)
}

const kittyPlaceholderRune = 0x10EEEE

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
				s.halfShadow(canvas, y, x, '▄', level)
				continue
			}
			c := &canvas.Row(y)[x]
			if c.Width == 0 || kittyCell(c) {
				continue
			}
			c.Style = s.dimID(canvas.Tab, c.Style, level)
		}
	}
	if y := r.Max.Y; y < area.Max.Y {
		for x := max(r.Min.X+1, area.Min.X); x <= min(r.Max.X, area.Max.X-1); x++ {
			s.halfShadow(canvas, y, x, '▀', level)
		}
	}
}

func (s *cellShade) halfShadow(canvas *frameCanvas, y, x int, glyph rune, level uint8) {
	line := canvas.Row(y)
	if x < 0 || x >= len(line) {
		return
	}
	c := &line[x]
	st := canvas.Tab.StyleOf(c.Style)
	ground := cellconv.ToColor(st.Bg)
	if isNilColor(ground) {
		ground = s.groundBg
	}
	if kittyCell(c) || !s.dimmable(ground) {
		return
	}
	if c.Width == 0 {
		for lead := x - 1; lead >= 0; lead-- {
			if line[lead].Width != 0 {
				if line[lead].Width > 1 {
					line[lead] = kcell.BlankStyle(line[lead].Style)
				}
				break
			}
		}
	} else if c.Width > 1 {
		for i := x + 1; i < min(x+int(c.Width), len(line)); i++ {
			line[i] = kcell.BlankStyle(line[i].Style)
		}
	}
	fg := s.blendCached(ground, level, s.levels[level])
	*c = kcell.Cell{Rune: uint32(glyph), Width: 1,
		Style: canvas.Tab.Style(kcell.Style{Fg: cellconv.Color(fg), Bg: st.Bg})}
}

func faintIsInvisible(st *kcell.Style) bool {
	return st.Bg == kcell.Default && st.Attrs&kcell.Reverse == 0 && st.Underline == 0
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
	ground := canvas.styleOf(r.Min.X, r.Min.Y).Bg
	s := &m.motion.scrim
	const level = config.SpotlightLevels - 1
	dm := &m.motion.dialogMap
	dm.at(canvas.Tab, s.key())
	keepInk := func(st *kcell.Style) {
		fg, attrs := st.Fg, st.Attrs
		s.dimStyle(st, level)
		st.Fg, st.Attrs = fg, attrs
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		line := canvas.Row(y)
		for x := r.Min.X; x < r.Max.X; x++ {
			c := &line[x]
			if c.Width == 0 || kittyCell(c) || canvas.Tab.StyleOf(c.Style).Bg != ground {
				continue
			}
			c.Style = dm.id(c.Style, keepInk)
		}
	}
}
