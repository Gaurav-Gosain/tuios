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
	scrim bool
}

var modalOverlays = [...]modalOverlay{
	{id: "palette", scrim: true},
	{id: "launcher", scrim: true},
	{id: "goto", scrim: true},
	{id: "agentmail", scrim: true},
	{id: "inbox"},
	{id: overlayKindFiles},
	{id: overlayKindBuffers, scrim: true},
	{id: overlayKindTransfers, scrim: true},
	{id: "navigator", scrim: true},
	{id: "layout", scrim: true},
	{id: "hostpicker", scrim: true},
	{id: overlayKindPorts, scrim: true},
	{id: overlayKindSlowCmds, scrim: true},
	{id: overlayKindLocate, scrim: true},
	{id: "settings", scrim: true},
	{id: "keybinds", scrim: true},
	{id: "themepicker"},
	{id: "themeeditor"},
	{id: "presetpicker", scrim: true},
	{id: "dockeditor"},
	{id: "sectioneditor"},
	{id: "glyphpicker"},
	{id: "effectpicker"},
	{id: "accent"},
	{id: "rename", scrim: true},
	{id: overlayKindShot, scrim: true},
	{id: "quit", scrim: true},
	{id: "sessionclose", scrim: true},
	{id: overlayKindRestart, scrim: true},
	{id: overlayKindUpgradeOffer, scrim: true},
	{id: "filedialog", scrim: true},
	{id: "worktreeprompt", scrim: true},
	{id: overlayKindCopyDialog, scrim: true},
	{id: overlayKindPluginApproval, scrim: true},
	{id: overlayKindEnvApproval, scrim: true},
	{id: overlayKindIntegrationAsk, scrim: true},
	{id: overlayKindSimpleAsk, scrim: true},
	{id: overlayKindJumpAsk, scrim: true},
	{id: overlayKindMachineSheet, scrim: true},
	{id: overlayKindTaskCapture, scrim: true},
	{id: overlayKindAccess, scrim: true},
	{id: overlayKindUpgradeConfirm, scrim: true},
	{id: overlayKindWorktreeUnlock, scrim: true},
	{id: overlayKindAskpass, scrim: true},
	{id: "help", scrim: true},
	{id: "tape-manager", scrim: true},
	{id: "tape-review", scrim: true},
	{id: overlayKindLogs, scrim: true},
	{id: overlayKindMessage, scrim: true},
	{id: overlayKindReleaseNotes, scrim: true},
	{id: overlayKindHelpAnswer, scrim: true},
	{id: "cache-stats", scrim: true},
}

func (m *OS) modalOpen(i int) bool {
	switch i {
	case 0:
		return m.ShowCommandPalette
	case 1:
		return m.ShowLauncher
	case 2:
		return m.gotoPicker.open
	case 3:
		return m.ShowAgentMail
	case 4:
		return m.ShowInbox
	case 5:
		return m.explorer.open
	case 6:
		return m.buffers.open
	case 7:
		return m.transfers.open
	case 8:
		return m.navigator.open
	case 9:
		return m.ShowLayoutPicker
	case 10:
		return m.ShowHostPicker
	case 11:
		return m.ports.open
	case 12:
		return m.slowCmds.open
	case 13:
		return m.locate.open
	case 14:
		return m.ShowSettings
	case 15:
		return m.ShowKeybindManager
	case 16:
		return m.ShowThemePicker
	case 17:
		return m.themeEditor.open
	case 18:
		return m.presetPicker.open
	case 19:
		return m.ShowDockEditor
	case 20:
		return m.ShowSectionEditor
	case 21:
		return m.ShowGlyphPicker
	case 22:
		return m.ShowEffectPicker
	case 23:
		return m.ShowAccentPicker
	case 24:
		return m.Renaming()
	case 25:
		return m.ShotPreview.Open
	case 26:
		return m.ShowQuitMenu
	case 27:
		return m.ShowSessionClose
	case 28:
		return m.DaemonRestartOpen()
	case 29:
		return m.UpgradeOfferOpen()
	case 30:
		return m.FilePromptOpen()
	case 31:
		return m.WorktreePromptOpen()
	case 32:
		return m.CopyDialogOpen()
	case 33:
		return m.PluginApprovalOpen()
	case 34:
		return m.EnvApprovalOpen()
	case 35:
		return m.IntegrationAskOpen()
	case 36:
		return m.SimpleAskOpen()
	case 37:
		return m.JumpAskOpen()
	case 38:
		return m.MachineSheetOpen()
	case 39:
		return m.TaskCaptureOpen()
	case 40:
		return m.AccessOpen()
	case 41:
		return m.UpgradeConfirmOpen()
	case 42:
		return m.WorktreeUnlockOpen()
	case 43:
		return m.AskpassOpen()
	case 44:
		return m.ShowHelp
	case 45:
		return m.ShowTapeManager
	case 46:
		return m.ShowTapeReview
	case 47:
		return m.ShowLogs
	case 48:
		return m.msgView.open
	case 49:
		return m.relNotes.open
	case 50:
		return m.helpAnswer.open
	case 51:
		return m.ShowCacheStats
	}
	return false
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
	if r.Empty() || dim <= 0 || theme.Depth() == chromekit.Depth16 || overlay.Raised(theme.UIPtr()) {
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
