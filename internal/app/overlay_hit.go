package app

import (

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

type overlayRowHit struct {
	Rect  overlay.Rect
	Idx   int
	Dec   overlay.Rect
	Inc   overlay.Rect
	Focus bool
}

type overlayPanelHit struct {
	Kind    string
	OriginX int
	OriginY int
	Z       int
	Geo     overlay.Geometry
	Rows    []overlayRowHit
	dialog  dialogID
}

var overlayKindOrder = []string{"help", "palette", "launcher", "goto", "navigator", "agentmail", "inbox", overlayKindFiles, overlayKindBuffers, overlayKindTransfers, "layout", "hostpicker", overlayKindPorts, overlayKindSlowCmds, overlayKindLocate, "settings", "keybinds", "themepicker", "themeeditor", "presetpicker", "glyphpicker", "effectpicker", "dockeditor", "sectioneditor", "accent", "screenshot", "quit", "sessionclose", overlayKindRestart, overlayKindUpgradeOffer, "filedialog", overlayKindCopyDialog, "worktreeprompt", overlayKindPluginApproval, overlayKindEnvApproval, overlayKindIntegrationAsk, overlayKindSimpleAsk, overlayKindJumpAsk, overlayKindLogs, overlayKindMessage, overlayKindReleaseNotes, overlayKindHelpAnswer, overlayKindMachineSheet, overlayKindTaskCapture, overlayKindAccess, overlayKindUpgradeConfirm, overlayKindWorktreeUnlock, overlayKindAskpass}

type overlayGate struct {
	kind string
	open bool
}

func (m *OS) eachOverlayGate(yield func(kind string, open bool) bool) {
	gates := [...]overlayGate{
		{overlayKindShot, m.ShotPreview.Open},
		{"help", m.ShowHelp},
		{"palette", m.ShowCommandPalette},
		{"launcher", m.ShowLauncher},
		{"goto", m.gotoPicker.open},
		{"agentmail", m.ShowAgentMail},
		{"inbox", m.ShowInbox},
		{overlayKindFiles, m.explorer.open},
		{overlayKindBuffers, m.buffers.open},
		{overlayKindTransfers, m.transfers.open},
		{"navigator", m.navigator.open},
		{"layout", m.ShowLayoutPicker},
		{"hostpicker", m.ShowHostPicker},
		{overlayKindPorts, m.ports.open},
		{overlayKindSlowCmds, m.slowCmds.open},
		{overlayKindLocate, m.locate.open},
		{"settings", m.ShowSettings},
		{"keybinds", m.ShowKeybindManager},
		{"themepicker", m.ShowThemePicker},
		{"themeeditor", m.themeEditor.open},
		{"presetpicker", m.presetPicker.open},
		{"glyphpicker", m.ShowGlyphPicker},
		{"effectpicker", m.ShowEffectPicker},
		{"dockeditor", m.ShowDockEditor},
		{"sectioneditor", m.ShowSectionEditor},
		{"accent", m.ShowAccentPicker},
		{"quit", m.ShowQuitMenu},
		{"sessionclose", m.ShowSessionClose},
		{overlayKindRestart, m.DaemonRestartOpen()},
		{overlayKindUpgradeOffer, m.UpgradeOfferOpen()},
		{"filedialog", m.FilePromptOpen()},
		{overlayKindCopyDialog, m.CopyDialogOpen()},
		{"worktreeprompt", m.WorktreePromptOpen()},
		{overlayKindPluginApproval, m.PluginApprovalOpen()},
		{overlayKindEnvApproval, m.EnvApprovalOpen()},
		{overlayKindIntegrationAsk, m.IntegrationAskOpen()},
		{overlayKindSimpleAsk, m.SimpleAskOpen()},
		{overlayKindJumpAsk, m.JumpAskOpen()},
		{overlayKindMachineSheet, m.MachineSheetOpen()},
		{overlayKindTaskCapture, m.TaskCaptureOpen()},
		{overlayKindAccess, m.AccessOpen()},
		{overlayKindUpgradeConfirm, m.UpgradeConfirmOpen()},
		{overlayKindWorktreeUnlock, m.WorktreeUnlockOpen()},
		{overlayKindAskpass, m.AskpassOpen()},
		{overlayKindLogs, m.ShowLogs},
		{overlayKindMessage, m.msgView.open},
		{overlayKindReleaseNotes, m.relNotes.open},
		{overlayKindHelpAnswer, m.helpAnswer.open},
	}
	for _, g := range gates {
		if !yield(g.kind, g.open) {
			return
		}
	}
}

func (m *OS) openOverlayKinds() map[string]bool {
	open := map[string]bool{}
	m.eachOverlayGate(func(kind string, on bool) bool {
		if on {
			open[kind] = true
		}
		return true
	})
	return open
}

// AnyOverlayOpen reports whether any overlay is logically open, independent of
// whether its hit geometry has been recorded yet this frame. The hover and
// focus-follows-mouse routing use it so an overlay guards its first frame too,
// and the fullscreen fast path uses it to stand down for any panel.
func (m *OS) AnyOverlayOpen() bool {
	return m.ShotPreview.Open ||
		m.ShowHelp ||
		m.ShowCommandPalette ||
		m.ShowLauncher ||
		m.gotoPicker.open ||
		m.ShowAgentMail ||
		m.ShowInbox ||
		m.explorer.open ||
		m.buffers.open ||
		m.transfers.open ||
		m.navigator.open ||
		m.ShowLayoutPicker ||
		m.ShowHostPicker ||
		m.ports.open ||
		m.slowCmds.open ||
		m.locate.open ||
		m.ShowSettings ||
		m.ShowKeybindManager ||
		m.ShowThemePicker ||
		m.themeEditor.open ||
		m.presetPicker.open ||
		m.ShowGlyphPicker ||
		m.ShowEffectPicker ||
		m.ShowDockEditor ||
		m.ShowSectionEditor ||
		m.ShowAccentPicker ||
		m.ShowQuitMenu ||
		m.ShowSessionClose ||
		m.restart.phase != restartClosed ||
		m.filePrompt.Kind != filePromptNone ||
		m.transfers.dialog != nil ||
		m.worktreePrompt.RepoRoot != "" ||
		m.pluginApproval.open != nil ||
		m.envApproval.open != nil ||
		m.integrationAsk.open ||
		m.simpleAsk.open ||
		m.jumpAsk.open ||
		(m.taskCapture != nil && !m.taskCaptureClosed) ||
		m.access.open ||
		m.upgradeConfirm.open != nil ||
		m.worktreeUnlock.open ||
		m.askpass.open != nil ||
		m.ShowLogs ||
		m.msgView.open ||
		m.relNotes.open ||
		m.helpAnswer.open ||
		m.UpgradeOfferOpen() ||
		m.MachineSheetOpen()
}

// AnyModalKeyOwner reports whether any dialog, overlay, picker, menu, rename,
// review, hints, or free quick-look modal may take a key press before normal
// mode routing.
func (m *OS) AnyModalKeyOwner() bool {
	return m.AnyOverlayOpen() ||
		m.prompt.req != nil ||
		m.hints != nil ||
		m.paneLabels != nil ||
		m.ContextMenu != nil ||
		m.pathPicker != nil ||
		m.Menu != "" ||
		m.review.open ||
		m.RenameKind != RenameNone ||
		(m.quickLook.open && m.quickLook.free)
}

func (m *OS) reconcileOverlayZOrder() {
	open := m.openOverlayKinds()
	kept := m.OverlayZOrder[:0]
	for _, k := range m.OverlayZOrder {
		if open[k] {
			kept = append(kept, k)
			delete(open, k)
		}
	}
	m.OverlayZOrder = kept
	for _, k := range overlayKindOrder {
		if open[k] {
			m.OverlayZOrder = append(m.OverlayZOrder, k)
		}
	}
}

// OverlayStack is the open overlays, bottom first, in the order the mouse
// and the frame stack them. It brings the order up to date first, so an
// overlay opened since the last frame is on top. Keys go to the top one that
// takes keys.
func (m *OS) OverlayStack() []string {
	m.reconcileOverlayZOrder()
	return m.OverlayZOrder
}

func (m *OS) overlayZ(kind string) int {
	if kind == overlayKindShot {
		return config.ZIndexReview + 1
	}
	for i, k := range m.OverlayZOrder {
		if k == kind {
			return config.ZIndexOverlayBase + i
		}
	}
	return config.ZIndexOverlayBase
}

func (m *OS) raiseOverlay(kind string) {
	idx := -1
	for i, k := range m.OverlayZOrder {
		if k == kind {
			idx = i
			break
		}
	}
	if idx < 0 || idx == len(m.OverlayZOrder)-1 {
		return
	}
	m.OverlayZOrder = append(m.OverlayZOrder[:idx], m.OverlayZOrder[idx+1:]...)
	m.OverlayZOrder = append(m.OverlayZOrder, kind)
}

type overlayDragState struct {
	Active  bool
	Kind    string
	OffsetX int
	OffsetY int
}

func (m *OS) overlayOffset(kind string) [2]int {
	if m.OverlayOffsets == nil {
		return [2]int{}
	}
	return m.OverlayOffsets[kind]
}

func (m *OS) setOverlayOffset(kind string, x, y int) {
	if m.OverlayOffsets == nil {
		m.OverlayOffsets = make(map[string][2]int)
	}
	m.OverlayOffsets[kind] = [2]int{x, y}
}

func (m *OS) centerOrigin(w, h int) (int, int) {
	top, room := m.modalBand(h)
	y := max(min(top+(room-h)/2, m.GetRenderHeight()-h), 0)
	return max((m.GetRenderWidth()-w)/2, 0), y
}

func (m *OS) modalBand(h int) (top, room int) {
	rh := m.GetRenderHeight()
	r := m.viewReserve()
	top, room = 0, rh
	if mid := (rh - h) / 2; (r.Top > 0 && mid < r.Top+1) || (r.Bottom > 0 && mid+h > rh-r.Bottom-1) {
		top = min(r.Top, max(rh-h, 0))
		room = rh - top
		if h <= rh-r.Top-r.Bottom {
			room -= r.Bottom
		}
	}
	return top, room
}

func (m *OS) overlayOrigin(kind string, geo overlay.Geometry) (int, int) {
	if !previewsChrome(kind) {
		return m.screenOrigin(kind, geo)
	}
	rw, rh := m.GetRenderWidth(), m.GetRenderHeight()
	r := m.viewReserve()
	top := min(r.Top, max(rh-geo.Height, 0))
	room := rh - top
	if geo.Height <= rh-r.Top-r.Bottom {
		room -= r.Bottom
	}
	off := m.overlayOffset(kind)
	x := m.panelCenterX(geo.Width, rw) + off[0]
	y := top + m.overlayAnchorY(kind, geo.Height, room) + off[1]
	x = max(min(x, rw-geo.Width), 0)
	y = max(min(y, rh-geo.Height), top)
	return x, y
}

func (m *OS) screenOrigin(kind string, geo overlay.Geometry) (int, int) {
	rw, rh := m.GetRenderWidth(), m.GetRenderHeight()
	off := m.overlayOffset(kind)
	x := (rw-geo.Width)/2 + off[0]
	top, room := m.modalBand(geo.Height)
	if r := m.viewReserve(); (kind == overlayKindAccess || kind == overlayKindUpgradeConfirm) && geo.Height <= rh-r.Top-r.Bottom {
		top, room = r.Top, rh-r.Top-r.Bottom
	}
	y := top + m.overlayAnchorY(kind, geo.Height, room) + off[1]
	x = max(min(x, rw-geo.Width), 0)
	y = max(min(y, rh-geo.Height), 0)
	return x, y
}

func previewsChrome(kind string) bool {
	i, ok := modalIndex[kind]
	return ok && !modalOverlays[i].scrim
}

func (m *OS) panelCenterX(w, screenW int) int {
	if room := m.ViewContentWidth(); w <= room {
		return m.viewReserve().Left + (room-w)/2
	}
	return m.railCoverX((screenW-w)/2, w, screenW)
}

func (m *OS) railCoverX(x, w, screenW int) int {
	if right := m.viewReserve().Right; right > 0 && x+w > screenW-right && x+w < screenW {
		x = screenW - w
	}
	if left := m.viewReserve().Left; left > 0 && x > 0 && x < left {
		x = 0
	}
	return max(x, 0)
}

type overlayAnchor struct {
	y, screenH int
}

func (m *OS) overlayAnchorY(kind string, h, screenH int) int {
	y := (screenH - h) / 2
	if a, ok := m.overlayAnchors[kind]; ok && a.screenH == screenH &&
		a.y+h <= screenH && abs(a.y-y) <= overlayAnchorSlack {
		return a.y
	}
	if m.overlayAnchors == nil {
		m.overlayAnchors = make(map[string]overlayAnchor)
	}
	m.overlayAnchors[kind] = overlayAnchor{y: y, screenH: screenH}
	return y
}

const overlayAnchorSlack = 3

func (m *OS) forgetClosedOverlayAnchors() {
	for kind := range m.overlayAnchors {
		found := false
		for _, h := range m.OverlayHits {
			if h.Kind == kind {
				found = true
				break
			}
		}
		if !found {
			delete(m.overlayAnchors, kind)
		}
	}
}

func (m *OS) placeOverlayPanel(layers []*lipgloss.Layer, kind, content string, geo overlay.Geometry, rows []overlayRowHit) []*lipgloss.Layer {
	x, y := m.overlayOrigin(kind, geo)
	z := m.overlayZ(kind)
	m.addOverlayPanel(overlayPanelHit{Kind: kind, OriginX: x, OriginY: y, Z: z, Geo: geo, Rows: rows})
	return append(layers, lipgloss.NewLayer(content).X(x).Y(y).Z(z).ID(kind))
}

func (m *OS) clearOverlayHits() {
	m.OverlayHits = m.OverlayHits[:0]
	m.hits.put(hitOverlay)
}

func (m *OS) addOverlayPanel(h overlayPanelHit) {
	i := len(m.OverlayHits)
	h.dialog = m.dialogOnPanel(h.Kind)
	m.OverlayHits = append(m.OverlayHits, h)
	s := m.hits.open(hitOverlay)
	s.addPart(overlay.Rect{X0: h.OriginX, Y0: h.OriginY, X1: h.OriginX + h.Geo.Width, Y1: h.OriginY + h.Geo.Height}, h.Z, i, -1, partBody)
	for r := len(h.Rows) - 1; r >= 0; r-- {
		rr := h.Rows[r].Rect
		s.addPart(overlay.Rect{X0: rr.X0 + h.OriginX, Y0: rr.Y0 + h.OriginY, X1: rr.X1 + h.OriginX, Y1: rr.Y1 + h.OriginY}, h.Z, i, r, partRow)
	}
	for t := len(h.Geo.Tabs) - 1; t >= 0; t-- {
		tab := h.Geo.Tabs[t]
		if !tab.Empty() {
			s.addPart(overlay.Rect{X0: tab.X0 + h.OriginX, Y0: tab.Y0 + h.OriginY, X1: tab.X1 + h.OriginX, Y1: tab.Y1 + h.OriginY}, h.Z, i, t, partTab)
		}
	}
	if !h.Geo.TabNext.Empty() {
		r := h.Geo.TabNext
		s.addPart(overlay.Rect{X0: r.X0 + h.OriginX, Y0: r.Y0 + h.OriginY, X1: r.X1 + h.OriginX, Y1: r.Y1 + h.OriginY}, h.Z, i, -1, partTabNext)
	}
	if !h.Geo.TabPrev.Empty() {
		r := h.Geo.TabPrev
		s.addPart(overlay.Rect{X0: r.X0 + h.OriginX, Y0: r.Y0 + h.OriginY, X1: r.X1 + h.OriginX, Y1: r.Y1 + h.OriginY}, h.Z, i, -1, partTabPrev)
	}
}

func (m *OS) centeredBoxLayer(box string, z int, id string) *lipgloss.Layer {
	x, y := m.centerOrigin(lipgloss.Width(box), lipgloss.Height(box))
	return lipgloss.NewLayer(box).X(x).Y(y).Z(z).ID(id)
}

func syncOverlaySettings(s *config.Settings) {
	chromekit.SetASCII(s.UseASCIIOnly)
	overlay.SetNerdFonts(!s.NerdFontsOff())
	b := s.OverlayBorder()
	overlay.SetFrame(overlay.Frame{
		TopLeft: b.TopLeft, TopRight: b.TopRight,
		BottomLeft: b.BottomLeft, BottomRight: b.BottomRight,
		Horizontal: b.Top, Vertical: b.Left,
	})
	chromekit.SetFramePanels(s.FramePanels)
	chromekit.SetLook(s.StyleLook())
}
