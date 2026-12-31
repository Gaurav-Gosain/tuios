package input

import (
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
)

const multiClickSlop = 1

func registerClick(win *terminal.Window, termX, termY int, interval time.Duration) int {
	return win.Clicks.Press(termX, termY, time.Now(), interval)
}

func beginMouseSelection(cm *terminal.CopyMode, window *terminal.Window, screenX, screenY, clicks int, s *config.Settings) {
	x, y, ok := window.ScreenToTerminal(screenX, screenY)
	if !ok {
		return
	}
	window.RLockIO()
	defer window.RUnlockIO()
	window.HoldScrollAnchorAt(window.ScrollbackLen())
	cm.State = terminal.CopyModeNormal
	gridPoint(cm, window, x, y, window.ContentHeight())
	switch clicks {
	case 2:
		gridSelectWord(cm, window, s)
	case 3:
		enterVisualLine(cm, window)
	default:
		enterVisualChar(cm, window)
	}
	window.RecordScrollAnchorLocked()
	window.InvalidateCache()
}

func isSelectionWordChar(cell uv.Cell, s *config.Settings) bool {
	if cell.Content == "" || cell.Content == " " {
		return false
	}
	r := []rune(cell.Content)[0]
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return true
	}
	if unicode.IsSpace(r) {
		return false
	}
	return strings.ContainsRune(s.WordCharacters, r)
}

func finishMouseSelection(o *app.OS, window *terminal.Window) tea.Cmd {
	cm := window.CopyMode
	if cm == nil || !cm.Active {
		return nil
	}

	inVisual := cm.State.InVisual()
	moved := cm.VisualStart != cm.VisualEnd
	deliberate := moved || window.Clicks.N >= 2

	if !inVisual || !deliberate {
		cm.State = terminal.CopyModeNormal
		endImplicitSelection(window)
		return nil
	}

	if !o.Settings.CopyOnSelect {
		return nil
	}

	if o.SelectionDragged || window.Clicks.N < 2 {
		return copyWindowSelection(o, window)
	}
	wait := func(text string) tea.Cmd {
		return o.DeferCopyToClipboard(text, remainingClickWindow(window, o.DoubleClickWindow()))
	}
	text, read := windowSelection(window)
	if read != nil {
		return readSelection(o, window, read, wait)
	}
	return wait(text)
}

func remainingClickWindow(window *terminal.Window, interval time.Duration) time.Duration {
	return interval - time.Since(window.Clicks.At)
}

func endImplicitSelection(window *terminal.Window) {
	cm := window.CopyMode
	if cm == nil || !cm.Active || !cm.Implicit {
		return
	}
	if cm.ScrollOffset == 0 && cm.State == terminal.CopyModeNormal {
		window.ExitCopyMode()
	}
}
