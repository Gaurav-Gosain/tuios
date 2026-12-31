package app

import (
	"fmt"
	"image"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/ui"
	"tuios.dev/vt"
)

func (m *OS) renderOverlays() []*lipgloss.Layer {
	var layers []*lipgloss.Layer

	if m.screensaver.active && m.screensaver.frame != "" {
		m.clearOverlayHits()
		return append(layers, lipgloss.NewLayer(m.screensaver.frame).
			X(0).Y(0).Z(config.ZIndexScreensaver).ID("screensaver"))
	}

	if m.effectPreview.capturing {
		m.clearOverlayHits()
		return layers
	}

	m.clearOverlayHits()
	m.reconcileOverlayZOrder()

	if statusText, kind := m.statusBadge(); kind != badgeNone {
		renderedTime := overlay.Badge(statusText, kind.tone(), nil, theme.UIPtr())

		timeLayer := lipgloss.NewLayer(renderedTime).
			X(badgeX).
			Y(m.badgeY(kind)).
			Z(config.ZIndexTime).
			ID("time")

		layers = append(layers, timeLayer)
	}

	if !m.hasVisibleWindows() && m.ViewContentWidth() > 0 && m.ViewUsableHeight() > 0 {
		contentW, contentH := m.ViewContentWidth(), m.ViewUsableHeight()
		var centeredContent string
		if m.WelcomeQuestionShown() {
			centeredContent = m.welcomeBox(contentW, contentH)
			m.recordWelcomeChoices(centeredContent, m.viewReserve().Left, m.viewReserve().Top)
		} else {
			ui := theme.UIPtr()
			key := welcomeKey{
				w: contentW, h: contentH, theme: theme.Generation(), depth: theme.Depth(),
				ground: packColor8(m.railGround()),
				typing: m.firstTypeKey(),
				colors: [4]uint32{packColor8(ui.Accent), packColor8(ui.AccentBright), packColor8(ui.FgDim), packColor8(ui.Card)},
				tmux:   m.currentPreset() == "tmux", simple: m.Settings.Simple, ascii: m.Settings.UseASCIIOnly, nerd: !m.Settings.NerdFontsOff(),
				logo: m.Settings.WelcomeLogo, chip: m.welcomePresetChip(), border: getNormalBorder(&m.Settings),
				keys: m.welcomeShortcuts(),
			}
			if m.welcome.key != key || m.welcome.box == "" {
				m.welcome = welcomeMemo{key: key, box: m.welcomeBox(contentW, contentH)}
			}
			centeredContent = m.welcome.box
		}
		welcomeLayer := lipgloss.NewLayer(centeredContent).
			X(m.viewReserve().Left).Y(m.viewReserve().Top).Z(1).ID("welcome")

		layers = append(layers, welcomeLayer)
	}

	if m.ShowCommandPalette {
		content, geo, rows := m.fadingPanel("palette", m.renderCommandPalette)
		layers = m.placeOverlayPanel(layers, "palette", content, geo, rows)
	}

	if m.ShowLauncher {
		content, geo, rows := m.renderLauncher()
		layers = m.placeOverlayPanel(layers, "launcher", content, geo, rows)
	}

	if m.ShowAgentMail {
		content, geo, rows := m.renderAgentMail()
		layers = m.placeOverlayPanel(layers, "agentmail", content, geo, rows)
	}

	if m.ShowInbox {
		if content, y, w, h := m.renderCockpit(); content != "" {
			z := m.overlayZ("inbox")
			m.addOverlayPanel(overlayPanelHit{Kind: "inbox", OriginY: y, Z: z, Geo: overlay.Geometry{Width: w, Height: h}})
			layers = append(layers, lipgloss.NewLayer(content).X(0).Y(y).Z(z).ID("inbox"))
		}
	}

	if m.explorer.open {
		if content, y, w, h := m.renderFilesView(); content != "" {
			z := m.overlayZ(overlayKindFiles)
			m.addOverlayPanel(overlayPanelHit{Kind: overlayKindFiles, OriginY: y, Z: z, Geo: overlay.Geometry{Width: w, Height: h}})
			m.putFilesHits(z)
			layers = append(layers, lipgloss.NewLayer(content).X(0).Y(y).Z(z).ID(overlayKindFiles))
		}
	}

	if m.gotoPicker.open {
		content, geo, rows := m.renderGotoPicker()
		layers = m.placeOverlayPanel(layers, "goto", content, geo, rows)
	}

	if m.buffers.open {
		content, geo, rows := m.renderBufferChooser()
		layers = m.placeOverlayPanel(layers, overlayKindBuffers, content, geo, rows)
	}

	if m.transfers.open {
		content, geo, rows := m.renderTransfers()
		layers = m.placeOverlayPanel(layers, overlayKindTransfers, content, geo, rows)
	}

	if m.navigator.open {
		content, geo, rows := m.renderNavigator()
		layers = m.placeOverlayPanel(layers, "navigator", content, geo, rows)
		m.stackedOverlays = true
		defer func() { m.stackedOverlays = false }()
	}

	if m.ShowLayoutPicker {
		content, geo, rows := m.renderLayoutPicker()
		layers = m.placeOverlayPanel(layers, "layout", content, geo, rows)
	}

	if m.ShowHostPicker {
		content, geo, rows := m.renderHostPicker()
		layers = m.placeOverlayPanel(layers, "hostpicker", content, geo, rows)
	}

	if m.locate.open {
		content, geo, rows := m.renderLocate()
		layers = m.placeOverlayPanel(layers, overlayKindLocate, content, geo, rows)
	}

	if m.slowCmds.open {
		content, geo, rows := m.renderSlowCommands()
		layers = m.placeOverlayPanel(layers, overlayKindSlowCmds, content, geo, rows)
	}

	if m.ports.open {
		content, geo, rows := m.renderPortsPicker()
		layers = m.placeOverlayPanel(layers, overlayKindPorts, content, geo, rows)
	}

	if m.ShowSettings {
		content, geo, rows := m.fadingPanel("settings", m.renderSettings)
		layers = m.placeSettings(layers, content, geo, rows)
		m.stackedOverlays = true
		defer func() { m.stackedOverlays = false }()
	}

	if m.ShowKeybindManager {
		content, geo, rows := m.renderKeybindManager()
		layers = m.placeOverlayPanel(layers, "keybinds", content, geo, rows)
	}

	if m.ShowThemePicker {
		layers = m.placeLivePicker(layers, m.themePickerPanel())
	}

	if m.themeEditor.open {
		layers = append(layers, m.renderThemeEditor())
	}

	if m.presetPicker.open {
		layers = m.placeLivePicker(layers, m.presetPickerPanel())
	}

	if m.ShowDockEditor {
		content, geo, rows := m.renderDockEditor()
		layers = m.placeOverlayPanel(layers, "dockeditor", content, geo, rows)
	}

	if m.ShowSectionEditor {
		content, geo, rows := m.renderSectionEditor()
		layers = m.placeOverlayPanel(layers, "sectioneditor", content, geo, rows)
	}

	if m.ShowGlyphPicker {
		layers = m.placeLivePicker(layers, m.glyphPickerPanel())
	}

	if m.ShowEffectPicker && m.effectPreview.frame != "" {
		layers = append(layers, lipgloss.NewLayer(m.effectPreview.frame).
			X(0).Y(0).Z(config.ZIndexOverlayBase-1).ID("effectpreview"))
	}

	if m.ShowEffectPicker {
		layers = m.placeLivePicker(layers, m.effectPickerPanel())
	}

	if m.ShowAccentPicker {
		content, geo, rows := m.renderAccentPicker()
		layers = m.placeOverlayPanel(layers, "accent", content, geo, rows)
	}

	if content, geo, x, y, ok := m.renderRenameDialog(); ok {
		m.renameCaret = image.Pt(x+geo.BodyX+m.renameCaretCol(geo.InnerWidth), y+geo.BodyY)
		z := config.ZIndexOverlayBase + len(m.OverlayZOrder)
		m.addOverlayPanel(overlayPanelHit{Kind: dialogKindRename, OriginX: x, OriginY: y, Z: z, Geo: geo})
		layers = append(layers, lipgloss.NewLayer(content).X(x).Y(y).Z(z).ID(dialogKindRename))
	}

	if m.ShowScrollbackBrowser {
		browserContent := m.renderScrollbackBrowser()
		if browserContent != "" {
			browserLayer := lipgloss.NewLayer(browserContent).
				X(0).Y(0).Z(config.ZIndexScrollbackBrowser).ID("scrollback-browser")
			layers = append(layers, browserLayer)
		}
	}

	if content := m.renderReview(); content != "" {
		layers = append(layers, lipgloss.NewLayer(content).
			X(0).Y(0).Z(config.ZIndexReview).ID("review"))
	}

	if m.ShotPreview.Open {
		content, geo, rows := m.renderScreenshotPreview()
		layers = m.placeOverlayPanel(layers, overlayKindShot, content, geo, rows)
	}

	layers = append(layers, m.renderCaptureMode()...)

	if m.daemonReconnect != nil && !m.inputHeld && m.Settings.DockbarPosition == "hidden" {
		pal := theme.UIPtr()
		box := overlay.Text(pal.Surface, pal.Fg, "  "+m.daemonWaitText()+"  ")
		layers = append(layers, m.centeredBoxLayer(box, config.ZIndexOverlayBase, "daemon-wait"))
	}

	if m.ShowQuitMenu {
		content, geo, rows := m.renderQuitMenu()
		layers = m.placeOverlayPanel(layers, "quit", content, geo, rows)
	}

	if m.DaemonRestartOpen() {
		content, geo, rows := m.renderDaemonRestart()
		layers = m.placeOverlayPanel(layers, overlayKindRestart, content, geo, rows)
	}

	if m.UpgradeOfferOpen() {
		content, geo, rows := m.renderUpgradeOffer()
		layers = m.placeOverlayPanel(layers, overlayKindUpgradeOffer, content, geo, rows)
	}

	if m.ShowSessionClose {
		content, geo, rows := m.renderSessionClose()
		layers = m.placeOverlayPanel(layers, "sessionclose", content, geo, rows)
	}

	if m.quickLook.open {
		content, x, y := m.renderQuickLook()
		layers = append(layers, lipgloss.NewLayer(content).X(x).Y(y).Z(m.quickLookZ()).ID(overlayKindQuickLook))
	}

	if m.FilePromptOpen() {
		content, geo, rows := m.renderFileDialog()
		layers = m.placeOverlayPanel(layers, "filedialog", content, geo, rows)
	}

	if m.CopyDialogOpen() {
		content, geo, rows := m.renderCopyDialog()
		layers = m.placeOverlayPanel(layers, overlayKindCopyDialog, content, geo, rows)
	}

	if m.WorktreePromptOpen() {
		content, geo, rows := m.renderWorktreePrompt()
		layers = m.placeOverlayPanel(layers, "worktreeprompt", content, geo, rows)
	}

	if m.PluginApprovalOpen() {
		content, geo, rows := m.renderPluginApproval()
		layers = m.placeOverlayPanel(layers, overlayKindPluginApproval, content, geo, rows)
	}

	if m.EnvApprovalOpen() {
		content, geo, rows := m.renderEnvApproval()
		layers = m.placeOverlayPanel(layers, overlayKindEnvApproval, content, geo, rows)
	}

	if m.IntegrationAskOpen() {
		content, geo, rows := m.renderIntegrationAsk()
		layers = m.placeOverlayPanel(layers, overlayKindIntegrationAsk, content, geo, rows)
	}

	if m.SimpleAskOpen() {
		content, geo, rows := m.renderSimpleAsk()
		layers = m.placeOverlayPanel(layers, overlayKindSimpleAsk, content, geo, rows)
	}

	if m.JumpAskOpen() {
		content, geo, rows := m.renderJumpAsk()
		layers = m.placeOverlayPanel(layers, overlayKindJumpAsk, content, geo, rows)
	}

	if m.MachineSheetOpen() {
		content, geo := m.renderMachineSheet()
		layers = m.placeOverlayPanel(layers, overlayKindMachineSheet, content, geo, nil)
	}

	if m.TaskCaptureOpen() {
		content, geo := m.renderTaskCapture()
		layers = m.placeOverlayPanel(layers, overlayKindTaskCapture, content, geo, nil)
	}

	if m.AccessOpen() {
		content, geo, rows := m.renderAccess()
		layers = m.placeOverlayPanel(layers, overlayKindAccess, content, geo, rows)
	}

	if m.UpgradeConfirmOpen() {
		content, geo, rows := m.renderUpgradeConfirm()
		layers = m.placeOverlayPanel(layers, overlayKindUpgradeConfirm, content, geo, rows)
	}

	if m.WorktreeUnlockOpen() {
		content, geo, rows := m.renderWorktreeUnlock()
		layers = m.placeOverlayPanel(layers, overlayKindWorktreeUnlock, content, geo, rows)
	}

	if m.AskpassOpen() {
		content, geo := m.renderAskpass()
		layers = m.placeOverlayPanel(layers, overlayKindAskpass, content, geo, nil)
	}

	if m.ShowHelp {
		content, geo, _ := m.fadingPanel("help", m.renderHelpPanel)
		layers = m.placeOverlayPanel(layers, "help", content, geo, nil)
	}

	if m.ShowTapeManager {
		tapeContent := m.RenderTapeManager()
		layers = append(layers, m.centeredBoxLayer(tapeContent, config.ZIndexHelp, "tape-manager"))
	}

	if m.ShowTapeReview {
		reviewContent := m.RenderTapeReview()
		layers = append(layers, m.centeredBoxLayer(reviewContent, config.ZIndexHelp+1, "tape-review"))
	}

	if m.ShowCacheStats {
		stats := GetGlobalStyleCache().GetStats()

		pal := m.overlayUI()
		bg := pal.Surface
		labelStyle := overlay.ColorStyle(bg, pal.FgDim).Render
		valueStyle := overlay.BoldStyle(bg, pal.Fg, true).Render

		var statsLines []string
		statsLines = append(statsLines, labelStyle("Hit Rate:      ")+valueStyle(fmt.Sprintf("%.2f%%", stats.HitRate)))
		statsLines = append(statsLines, labelStyle("Cache Hits:    ")+valueStyle(fmt.Sprintf("%d", stats.Hits)))
		statsLines = append(statsLines, labelStyle("Cache Misses:  ")+valueStyle(fmt.Sprintf("%d", stats.Misses)))
		statsLines = append(statsLines, labelStyle("Total Lookups: ")+valueStyle(fmt.Sprintf("%d", stats.Hits+stats.Misses)))
		statsLines = append(statsLines, labelStyle("Evictions:     ")+valueStyle(fmt.Sprintf("%d", stats.Evicts)))
		statsLines = append(statsLines, "")
		statsLines = append(statsLines, labelStyle("Cache Size:    ")+valueStyle(fmt.Sprintf("%d / %d entries", stats.Size, stats.Capacity)))
		statsLines = append(statsLines, labelStyle("Fill Rate:     ")+valueStyle(fmt.Sprintf("%.1f%%", float64(stats.Size)/float64(stats.Capacity)*100.0)))
		statsLines = append(statsLines, "")

		perfText, perfColor := "Poor", pal.Warn
		switch {
		case stats.HitRate >= 95.0:
			perfText, perfColor = "Excellent", pal.Success
		case stats.HitRate >= 85.0:
			perfText, perfColor = "Good", pal.Success
		case stats.HitRate >= 70.0:
			perfText, perfColor = "Fair", pal.Warning
		}
		statsLines = append(statsLines,
			labelStyle("Performance:   ")+overlay.BoldText(bg, perfColor, true, perfText))

		width := m.panelWidth(60)
		hints := []overlay.Hint{{Key: "r", Label: "reset"}, {Key: "esc", Label: "close"}}
		rows, hints := m.kitPanelRows(len(statsLines), 0, true, false, false, m.listHints(hints))
		content, _ := m.kitLinesPanel("cache-stats", "Cache stats", width, squeezeLines(statsLines, rows), hints, "")

		layers = append(layers, m.centeredBoxLayer(content, config.ZIndexLogs, "cache-stats"))
	}

	if m.ShowLogs {
		content, geo, rows := m.renderListOverlay(m.logViewerList())
		layers = m.placeOverlayPanel(layers, overlayKindLogs, content, geo, rows)
	}

	layers = m.renderMessageView(layers)
	layers = m.renderReleaseNotes(layers)
	if m.helpAnswer.open {
		content, geo, rows := m.renderHelpAnswer()
		layers = m.placeOverlayPanel(layers, overlayKindHelpAnswer, content, geo, rows)
	}
	layers = m.renderProjectNotice(layers)

	showScriptIndicator := m.tapeStatusShown()
	if m.ScriptMode && !m.ScriptFinishedTime.IsZero() {
		elapsed := time.Since(m.ScriptFinishedTime)
		if elapsed > m.scriptDoneLinger() {
			showScriptIndicator = false
		}
	}

	if m.ScriptMode && showScriptIndicator {
		var scriptStatus string

		var currentCmd, totalCmds, progress int
		var isFinished bool

		if player := m.ScriptPlayer; player != nil {
			progress = player.Progress()
			currentCmd = player.CurrentIndex()
			totalCmds = player.TotalCommands()
			isFinished = player.IsFinished()
		}

		if totalCmds > 0 {
			if isFinished && m.ScriptFailure != "" {
				where, _, _ := strings.Cut(m.ScriptFailure, ": ")
				scriptStatus = "FAILED • " + where
			} else if isFinished {
				scriptStatus = fmt.Sprintf("DONE • %d/%d commands", totalCmds, totalCmds)
			} else {
				barWidth := 15
				filledWidth := (progress * barWidth) / 100
				full, empty := "█", "░"
				if m.Settings.UseASCIIOnly {
					full, empty = "#", "-"
				}
				var bar strings.Builder
				for i := range barWidth {
					if i < filledWidth {
						bar.WriteString(full)
					} else {
						bar.WriteString(empty)
					}
				}

				displayCmd := min(currentCmd+1, totalCmds)

				if m.ScriptPaused {
					scriptStatus = fmt.Sprintf("PAUSED • %s %d%% • %d/%d", bar.String(), progress, displayCmd, totalCmds)
				} else {
					scriptStatus = fmt.Sprintf("RUNNING • %s %d%% • %d/%d", bar.String(), progress, displayCmd, totalCmds)
				}
			}
		} else {
			scriptStatus = "TAPE"
		}

		pal := theme.UIPtr()
		scriptStyle := foregroundStyle(theme.ContrastText(pal.Accent)).Background(pal.Accent).
			Padding(0, 1)

		scriptIndicator := scriptStyle.Render(scriptStatus)
		scriptLayer := lipgloss.NewLayer(scriptIndicator).
			X(m.GetRenderWidth() - lipgloss.Width(scriptIndicator) - 2).
			Y(1).
			Z(config.ZIndexNotifications).
			ID("script-mode")

		layers = append(layers, scriptLayer)
	}

	if m.PrefixActive && !m.ShowHelp && m.Settings.WhichKeyEnabled && time.Since(m.LastPrefixTime) > m.Settings.WhichKeyDelay() {
		renderedOverlay, overlayWidth, overlayHeight := m.renderWhichKey()
		var overlayX, overlayY int

		renderWidth := m.GetRenderWidth()
		renderHeight := m.GetRenderHeight()
		regionX, regionW := 0, renderWidth
		if room := m.ViewContentWidth(); overlayWidth+4 <= room {
			regionX, regionW = m.viewReserve().Left, room
		}
		reserve := m.viewReserve()
		screen := overlay.Rect{X0: 0, Y0: reserve.Top, X1: renderWidth, Y1: renderHeight - reserve.Bottom}
		left, right := regionX+2, regionX+regionW-2
		top, bottom := 1, renderHeight-2
		var corner overlay.Rect
		var place overlay.Placement
		switch m.Settings.WhichKeyPosition {
		case "top-left":
			corner, place = overlay.Rect{X0: left, Y0: top, X1: left, Y1: top}, overlay.Placement{Side: overlay.SideBelow}
		case "top-right":
			corner, place = overlay.Rect{X0: right, Y0: top, X1: right, Y1: top}, overlay.Placement{Side: overlay.SideBelow, Align: overlay.AlignEnd}
		case "bottom-left":
			corner, place = overlay.Rect{X0: left, Y0: bottom, X1: left, Y1: bottom}, overlay.Placement{Side: overlay.SideAbove}
		default:
			corner, place = overlay.Rect{X0: right, Y0: bottom, X1: right, Y1: bottom}, overlay.Placement{Side: overlay.SideAbove, Align: overlay.AlignEnd}
		}
		if m.Settings.WhichKeyPosition == "center" {
			overlayX, overlayY = overlay.Clamp((renderWidth-overlayWidth)/2, (renderHeight-overlayHeight)/2, overlayWidth, overlayHeight, screen)
		} else {
			overlayX, overlayY, _ = overlay.Place(corner, overlayWidth, overlayHeight, screen, place)
		}
		if regionW == renderWidth {
			overlayX = m.railCoverX(overlayX, overlayWidth, renderWidth)
		}

		z := config.ZIndexWhichKey
		if m.menuOrigin.Set {
			z = config.ZIndexReview + 2
		}
		whichKeyLayer := lipgloss.NewLayer(renderedOverlay).
			X(overlayX).
			Y(overlayY).
			Z(z).
			ID("whichkey")

		layers = append(layers, whichKeyLayer)
	}

	focusedWindow := m.GetFocusedWindow()
	if focusedWindow != nil && focusedWindow.CopyMode != nil &&
		focusedWindow.CopyMode.Active &&
		focusedWindow.CopyMode.State == terminal.CopyModeSearch {

		searchQuery := focusedWindow.CopyMode.SearchQuery()
		matchCount := len(focusedWindow.CopyMode.SearchMatches)
		currentMatch := focusedWindow.CopyMode.CurrentMatch

		pal := m.overlayUI()
		bg := pal.Surface
		prompt := "/"
		if focusedWindow.CopyMode.SearchBackward {
			prompt = "?"
		}
		before, at, after := focusedWindow.CopyMode.Search.Parts()
		room := min(lipgloss.Width(before+at+after)+1, max(focusedWindow.Width-24, 8))
		body := overlay.Text(bg, pal.Fg, prompt) +
			overlay.FieldLine(before, at, after, room, bg, pal.Fg)
		switch {
		case matchCount > 0:
			body += overlay.BoldText(bg, pal.AccentBright, true,
				fmt.Sprintf(" [%d/%s]", currentMatch+1, terminal.SearchMatchCount(matchCount, m.Settings.SearchMaxMatches)))
		case searchQuery != "":
			body += overlay.Text(bg, pal.FgMute, " [0]")
		}

		pad := overlay.PlainText(bg, " ")
		renderedSearch := pad + body + pad

		searchOff := focusedWindow.BorderOffset()
		searchX, searchY := m.paneChromeAt(
			focusedWindow.X+searchOff+1, focusedWindow.Y+focusedWindow.Height-searchOff-1,
			lipgloss.Width(renderedSearch), 1)

		searchLayer := lipgloss.NewLayer(renderedSearch).
			X(searchX).
			Y(searchY).
			Z(config.ZIndexHelp + 1).
			ID("copy-mode-search")

		layers = append(layers, searchLayer)
	}

	if l := m.multiCopySaveLayer(); l != nil {
		layers = append(layers, l)
	}

	if m.ShowKeys && len(m.RecentKeys) > 0 {
		m.CleanupExpiredKeys(3 * time.Second)
		if len(m.RecentKeys) > 0 {
			rightMargin := 2
			showkeysContent := m.renderShowkeysFitted(max(m.GetRenderWidth()-rightMargin, 1))
			contentWidth := lipgloss.Width(showkeysContent)
			contentHeight := lipgloss.Height(showkeysContent)

			dockOffset := 0
			if m.Settings.DockbarPosition == "bottom" {
				dockOffset = m.Settings.DockHeight()
			}

			x := max(m.GetRenderWidth()-contentWidth-rightMargin, 0)
			y := max(m.GetRenderHeight()-contentHeight-dockOffset, 0)

			zIndex := config.ZIndexNotifications + 1
			if m.ShowHelp {
				zIndex = config.ZIndexHelp + 1
			}

			showkeysLayer := lipgloss.NewLayer(showkeysContent).
				X(x).
				Y(y).
				Z(zIndex).
				ID("showkeys")

			layers = append(layers, showkeysLayer)
		}
	}

	layers = m.placePathPicker(layers)
	layers = m.placePastePreview(layers)
	layers = m.placeContextMenu(layers)
	m.forgetClosedOverlayAnchors()

	return layers
}

func packHints(hints []string, avail int) string {
	if len(hints) == 0 {
		return ""
	}
	const gap = "   "
	var rows []string
	cur := hints[0]
	for _, h := range hints[1:] {
		if w := lipgloss.Width(cur) + lipgloss.Width(gap) + lipgloss.Width(h); w <= avail {
			cur += gap + h
			continue
		}
		rows = append(rows, cur)
		cur = h
	}
	return strings.Join(append(rows, cur), "\n")
}

const badgeX = 1

type badgeKind uint8

const (
	badgeNone badgeKind = iota
	badgeRecording
	badgeLeader
	badgeNest
	badgeKeyMode
)

func (k badgeKind) tone() ui.Tone {
	switch k {
	case badgeRecording:
		return ui.Danger
	case badgeLeader:
		return ui.Warning
	case badgeNest:
		return ui.Info
	case badgeKeyMode:
		return ui.Accent
	}
	return ui.Neutral
}

func (m *OS) statusBadge() (string, badgeKind) {
	kind, unlock := m.statusBadgeKind()
	if kind == badgeNone {
		return "", badgeNone
	}
	currentTime := m.DockClockText()
	switch {
	case kind == badgeRecording:
		return config.TapeRecordingIndicator + " | " + currentTime, kind
	case kind == badgeLeader && unlock:
		return "PREFIX " + m.Settings.GetDockLockIcon(false) + " | " + currentTime, kind
	case kind == badgeLeader:
		return "PREFIX | " + currentTime, kind
	case kind == badgeKeyMode:
		return m.keyModeLabel() + " | " + currentTime, kind
	default:
		return m.nestLabel() + " | " + currentTime, kind
	}
}

func (m *OS) statusBadgeKind() (badgeKind, bool) {
	unlockBadge := m.lockPillShown() && m.prefixArmed() && !m.prefixPillShown()
	switch {
	case m.TapeRecorder != nil && m.TapeRecorder.IsRecording(), m.screenRecordingBadge():
		return badgeRecording, false
	case (m.PrefixActive || unlockBadge) && !m.prefixPillShown():
		return badgeLeader, unlockBadge
	case m.Nested() && !m.modePillShown():
		return badgeNest, false
	case m.Settings.DockbarPosition == "hidden" && m.KeyModeOn():
		return badgeKeyMode, false
	}
	return badgeNone, false
}

func (m *OS) badgeRowReserved() bool {
	if !m.panesBorderless() {
		return false
	}
	kind, _ := m.statusBadgeKind()
	return kind == badgeRecording || kind == badgeNest || kind == badgeKeyMode
}

type welcomeShortcuts struct {
	pane, session, help, settings string
}

type simpleHint struct {
	key, label, action string
}

func (k welcomeShortcuts) simpleHints() []simpleHint {
	return []simpleHint{
		{k.pane, "new terminal", "new_window"},
		{k.help, "help", "toggle_help"},
		{k.settings, "settings", "open_settings"},
	}
}

// WelcomeActionAt returns the action under a Simple welcome hint.
func (m *OS) WelcomeActionAt(x, y int) string {
	if !m.Settings.Simple || !m.welcome.key.simple || m.welcomeAsk || m.OverlayActive() || m.hasVisibleWindows() {
		return ""
	}
	reserve := m.viewReserve()
	x, y = x-reserve.Left, y-reserve.Top
	lines := strings.Split(m.welcome.box, "\n")
	if y < 0 || y >= len(lines) {
		return ""
	}
	line := ansi.Strip(lines[y])
	for _, hint := range m.welcome.key.keys.simpleHints() {
		if hint.key == "" {
			continue
		}
		text := ansi.Strip(overlay.KeyBadge(hint.key, m.welcomeUI())) + " " + hint.label
		if before, _, ok := strings.Cut(line, text); ok {
			start := ansi.StringWidth(before)
			if x >= start && x < start+ansi.StringWidth(text) {
				return hint.action
			}
		}
	}
	return ""
}

func (m *OS) welcomeShortcuts() welcomeShortcuts {
	reg := m.KeybindRegistry
	if reg == nil {
		reg = config.DefaultKeybindRegistry()
	}
	leader := reg.GetConfig().Keybindings.LeaderKey
	isLeader := func(k string) bool {
		return config.IsLeaderPress(config.CanonicalKey(k), leader)
	}
	key := func(action string) string {
		for _, k := range reg.GetKeys(action) {
			if reg.GetAction(k) == action && !isLeader(k) {
				return config.KeyLabel(k)
			}
		}
		for _, k := range config.PressesByAction(reg)[action] {
			if !isLeader(k) {
				return helpPressLabel(k)
			}
		}
		return ""
	}
	keys := welcomeShortcuts{
		pane: key("new_window"),
		help: key("toggle_help"), settings: key("open_settings"),
	}
	if m.CanCreateSession() {
		keys.session = key("new_session")
	}
	return keys
}

func (m *OS) welcomeBox(contentW, contentH int) string {
	asciiArt := builtInWelcomeArt
	artCols, artRows := builtInCols, builtInRows
	if logo := welcomeLogoArt(m.Settings.WelcomeLogo); logo != "" {
		asciiArt = logo
		artCols = lipgloss.Width(logo)
		artRows = lipgloss.Height(logo)
	}
	avail := contentW - boxCols
	availRows := max(contentH-boxRows, 1)

	ui := m.welcomeUI()
	titleText := asciiArt
	if avail < artCols || availRows < artRows+belowArtRows {
		titleText = "TUIOS"
	}
	title := boldText(ui.Accent, true, titleText)

	parts := []string{title}

	if avail >= subtitleCols && availRows >= 8 {
		subtitle := "Terminal UI Operating System"
		if m.WelcomeQuestionShown() && avail >= len(tmuxHint) && m.welcomeInTmux() {
			subtitle = tmuxHint
		}
		parts = append(parts, "", coloredText(ui.AccentBright, subtitle))
	}

	keys := m.welcomeShortcuts()
	newPane := "new window"
	if m.currentPreset() == "tmux" && !m.Settings.Simple {
		newPane = "Open the first pane"
	}
	hints := make([]string, 0, 4)
	hintList := []overlay.Hint{
		{Key: keys.pane, Label: newPane},
		{Key: keys.session, Label: "new session"},
		{Key: keys.help, Label: "help"},
		{Key: keys.settings, Label: "settings"},
		m.welcomePresetChip(),
	}
	if m.WelcomeQuestionShown() {
		hintList = nil
	} else if m.Settings.Simple {
		hintList = hintList[:0]
		for _, hint := range keys.simpleHints() {
			hintList = append(hintList, overlay.Hint{Key: hint.key, Label: hint.label})
		}
	}
	if key := m.firstTypeKey(); key != "" && len(hintList) > 0 && hintList[0].Key != "" {
		first := &hintList[0]
		next := "then " + key + " to type"
		if lipgloss.Width(overlay.KeyBadge(first.Key, ui)+" "+first.Label+", "+next) <= avail {
			first.Label += ", " + next
		} else {
			first.Label += "\n" + next
		}
	}
	for _, h := range hintList {
		if h.Key == "" {
			continue
		}
		hint := overlay.KeyBadge(h.Key, ui) + coloredText(ui.FgDim, " "+h.Label)
		if avail > 0 && lipgloss.Width(hint) > avail {
			hint = lipgloss.NewStyle().Width(avail).Align(lipgloss.Center).Render(hint)
		}
		hints = append(hints, hint)
	}
	if m.WelcomeQuestionShown() {
		if availRows < 3 || avail < 20 {
			choices := m.welcomeQuestionLines(contentW, contentH, ui)
			return lipgloss.Place(contentW, contentH, lipgloss.Center, lipgloss.Center,
				lipgloss.JoinVertical(lipgloss.Left, choices[:min(contentH, len(choices))]...))
		}
		parts = append(parts, "", lipgloss.JoinVertical(lipgloss.Left, m.welcomeQuestionLines(avail, availRows, ui)...))
	} else {
		rows := packHints(hints, avail)
		if m.currentPreset() == "tmux" && len(hints) == 4 && strings.Contains(rows, "\n") {
			rows = packHints(hints[:2], avail) + "\n" + packHints(hints[2:], avail)
		}
		parts = append(parts, "", lipgloss.NewStyle().
			Align(lipgloss.Center).
			Render(rows))
	}

	content := lipgloss.JoinVertical(lipgloss.Center, squeezeLines(parts, availRows)...)

	boxStyle := lipgloss.NewStyle().
		Border(getNormalBorder(&m.Settings)).
		BorderForeground(ui.Accent).
		Padding(1, 2).
		MaxWidth(contentW)

	box := boxStyle.Render(content)
	if lipgloss.Width(box) > contentW || lipgloss.Height(box) > contentH {
		box = title
		if len(hints) > 0 {
			box = lipgloss.NewStyle().MaxWidth(contentW).MaxHeight(contentH).Render(hints[0])
		}
	}

	return lipgloss.Place(
		contentW, contentH,
		lipgloss.Center, lipgloss.Center,
		box,
	)
}

func welcomeLogoArt(logo string) string {
	lines := strings.Split(strings.NewReplacer("\r\n", "\n", "\t", "    ").Replace(logo), "\n")
	for i, line := range lines {
		lines[i] = vt.StripControls(ansi.Strip(line))
	}
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

const (
	builtInCols  = 38
	builtInRows  = 6
	belowArtRows = 6
	subtitleCols = 28
	boxCols      = 6
	boxRows      = 4
)

var builtInWelcomeArt = `████████╗██╗   ██╗██╗ ██████╗ ███████╗
╚══██╔══╝██║   ██║██║██╔═══██╗██╔════╝
   ██║   ██║   ██║██║██║   ██║███████╗
   ██║   ██║   ██║██║██║   ██║╚════██║
   ██║   ╚██████╔╝██║╚██████╔╝███████║
   ╚═╝    ╚═════╝ ╚═╝ ╚═════╝ ╚══════╝`

type welcomeKey struct {
	keys   welcomeShortcuts
	w, h   int
	theme  uint64
	depth  chromekit.Depth
	ground uint32
	colors [4]uint32
	simple bool
	tmux   bool
	ascii  bool
	nerd   bool
	logo   string
	typing string
	chip   overlay.Hint
	border lipgloss.Border
}

type welcomeMemo struct {
	key welcomeKey
	box string
}
