package input

import (
	"fmt"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

func copyReturnMode(o *app.OS) string {
	if o.Mode == app.TerminalMode {
		return "Terminal mode"
	}
	return "Window mode"
}

func (fx *copyModeEffects) exitLabel() string {
	if fx.returnMode != "" {
		return fx.returnMode
	}
	return "Left copy mode"
}

type copyModeEffects struct {
	unread               bool
	returnMode           string
	notifications        []copyModeNotification
	invalidate           bool
	exitCopyMode         bool
	enterTerminal        bool
	clipboard            string
	setClipboard         bool
	flash                bool
	flashBlock           bool
	flashStart, flashEnd terminal.Position
	action               string
	editScrollback       bool
	openHints            bool
	key                  string
	appendText           string
	appendLine           bool
	appends              bool
	read                 *selectionRead
	readNote             string
}

func (fx *copyModeEffects) keyOf(msg tea.KeyPressMsg) string {
	if fx != nil && fx.key != "" {
		return fx.key
	}
	return commandKey(msg)
}

type copyModeNotification struct {
	message  string
	notyType string
	duration time.Duration
}

//go:noinline
func (fx *copyModeEffects) ShowNotification(message, notifType string, duration time.Duration) {
	fx.notifications = append(fx.notifications, copyModeNotification{
		message:  message,
		notyType: notifType,
		duration: duration,
	})
}

func (fx *copyModeEffects) InvalidateCache() { fx.invalidate = true }

func (fx *copyModeEffects) ExitCopyMode() { fx.exitCopyMode = true }

func (fx *copyModeEffects) EnterTerminalMode() { fx.enterTerminal = true }

func (fx *copyModeEffects) SetClipboard(text string) {
	fx.clipboard = vt.StripSixelMarkers(text)
	fx.setClipboard = true
}

func (fx *copyModeEffects) yank(cm *terminal.CopyMode, grid terminal.CopyGrid, note, notifType string, duration time.Duration) {
	text, read := takeSelection(cm, grid)
	if read != nil {
		fx.read, fx.readNote = read, note
		return
	}
	fx.SetClipboard(text)
	fx.ShowNotification(fmt.Sprintf(note, utf8.RuneCountInString(fx.clipboard)), notifType, duration)
}

func (fx *copyModeEffects) finishRead(o *app.OS, text string) tea.Cmd {
	if fx.appends {
		return o.AppendToNewestBuffer(text, fx.appendLine)
	}
	fx.SetClipboard(text)
	o.ShowNotification(fmt.Sprintf(fx.readNote, utf8.RuneCountInString(fx.clipboard)), "success", o.Settings.NotificationDuration)
	return fx.clipboardCmd(o)
}

func (fx *copyModeEffects) Flash(start, end terminal.Position) {
	fx.flash = true
	fx.flashStart, fx.flashEnd = start, end
}

func (fx *copyModeEffects) FlashBlock(start, end terminal.Position) {
	fx.Flash(start, end)
	fx.flashBlock = true
}

func (fx *copyModeEffects) apply(o *app.OS, window *terminal.Window) (*app.OS, tea.Cmd) {
	if fx.setClipboard && o != nil {
		o.CancelPendingCopy()
	}
	if fx.exitCopyMode {
		window.ExitCopyMode()
	}
	if fx.invalidate {
		window.InvalidateCache()
	}
	if o != nil {
		o.NoteAction(fx.action)
		for _, n := range fx.notifications {
			o.ShowNotification(n.message, n.notyType, n.duration)
		}
	}

	var cmd tea.Cmd
	if fx.enterTerminal && o != nil {
		cmd = o.EnterTerminalMode()
	}
	if fx.flash && o != nil {
		if fx.flashBlock {
			o.NoteCopyFlashBlock(window, fx.flashStart, fx.flashEnd)
		} else {
			o.NoteCopyFlashRegion(window, fx.flashStart, fx.flashEnd)
		}
	}
	if fx.setClipboard {
		cmd = fx.clipboardCmd(o)
	}
	if fx.read != nil && o != nil {
		cmd = readSelection(o, window, fx.read, func(text string) tea.Cmd { return fx.finishRead(o, text) })
	}
	if fx.editScrollback && o != nil {
		cmd = tea.Batch(cmd, o.EditScrollbackInEditor())
	}
	if fx.openHints && o != nil {
		o.OpenHints()
	}
	if fx.appendText != "" && o != nil {
		cmd = tea.Batch(cmd, o.AppendToNewestBuffer(fx.appendText, fx.appendLine))
	}
	return o, cmd
}

func (fx *copyModeEffects) clipboardCmd(o *app.OS) tea.Cmd {
	if o != nil && fx.clipboard != "" {
		o.TourCopied()
	}
	if o != nil && o.Settings.CopyCommand != "" {
		return o.Yank(fx.clipboard)
	}
	cmd := tea.SetClipboard(fx.clipboard)
	if o != nil {
		cmd = tea.Batch(cmd, o.SaveToPasteBuffers(fx.clipboard))
	}
	return cmd
}

func (fx *copyModeEffects) applyOver(o *app.OS, end func()) (*app.OS, tea.Cmd) {
	if fx.exitCopyMode || fx.enterTerminal {
		end()
	}
	o.NoteAction(fx.action)
	for _, n := range fx.notifications {
		o.ShowNotification(n.message, n.notyType, n.duration)
	}
	var cmd tea.Cmd
	if fx.setClipboard {
		cmd = fx.clipboardCmd(o)
	}
	if fx.appendText != "" {
		cmd = tea.Batch(cmd, o.AppendToNewestBuffer(fx.appendText, fx.appendLine))
	}
	return o, cmd
}
