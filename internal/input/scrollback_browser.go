package input

import (
	"unicode/utf8"

	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/scrollback"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

const maxVimCount = 100000

// HandleScrollbackBrowserKey handles keyboard input when the scrollback browser is open.
func HandleScrollbackBrowserKey(msg tea.KeyPressMsg, o *app.OS) (*app.OS, tea.Cmd) {
	browser := o.ScrollbackBrowser
	if browser == nil {
		o.ShowScrollbackBrowser = false
		return o, nil
	}

	keyStr := msg.String()

	if browser.SearchActive {
		switch keyStr {
		case "esc":
			browser.SearchActive = false
			return o, nil
		case "enter":
			browser.SearchActive = false
			return o, nil
		default:
			browser.SearchKey(keyStr, msg.Text)
			return o, nil
		}
	}

	if browser.OutputMode {
		return handleBrowserOutputModeKey(msg, o)
	}

	if browser.ShowHelp {
		if keyStr == "?" || keyStr == "esc" || keyStr == "q" {
			browser.ShowHelp = false
		}
		return o, nil
	}
	if keyStr == "?" {
		browser.ShowHelp = true
		return o, nil
	}

	if browserListKey(o, keyStr, browser) {
		return o, nil
	}

	switch keyStr {
	case "q", "esc":
		o.ShowScrollbackBrowser = false
		o.ScrollbackBrowser = nil
		return o, nil

	case "ctrl+d":
		browser.PageDown(listPage)
	case "ctrl+u":
		browser.PageUp(listPage)

	case "l", "right":
		o.ScrollbackCopyStart()

	case "J", "ctrl+e":
		browser.ScrollPreviewDown()
	case "K", "ctrl+y":
		browser.ScrollPreviewUp()

	case "space":
		browser.ToggleSelect()
		browser.Next()

	case "/":
		browser.SearchActive = true
		browser.Search.Set("")

	case "tab":
		browser.CycleMode()
	case "1":
		browser.SetMode(scrollback.ModeCommands)
	case "2":
		browser.SetMode(scrollback.ModeJSON)
	case "3":
		browser.SetMode(scrollback.ModePaths)

	case "y":
		text := browser.SelectedText()
		if text != "" {
			o.ShowNotification(
				fmt.Sprintf("Copied %d chars", len(text)),
				"success", o.Settings.NotificationDuration,
			)
			return o, tea.SetClipboard(vt.StripSixelMarkers(text))
		}
		o.ShowNotification("Nothing to copy", "warning", o.Settings.NotificationDuration)

	case "c":
		text := browser.SelectedCommandText()
		if text != "" {
			o.ShowNotification(
				fmt.Sprintf("Copied: %s", truncateForNotif(text, 30)),
				"success", o.Settings.NotificationDuration,
			)
			return o, tea.SetClipboard(vt.StripSixelMarkers(text))
		}

	case "enter":
		text := browser.SelectedCommandText()
		if text == "" {
			return o, nil
		}
		focusedWindow := o.GetFocusedWindow()
		if focusedWindow == nil {
			return o, nil
		}

		o.ShowScrollbackBrowser = false
		o.ScrollbackBrowser = nil

		_ = focusedWindow.Paste(text)
		o.ShowNotification(
			fmt.Sprintf("Pasted: %s", truncateForNotif(text, 30)),
			"info", o.Settings.NotificationDuration,
		)
	}

	return o, nil
}

// OpenScrollbackBrowser opens the scrollback browser for the focused terminal window.
func OpenScrollbackBrowser(o *app.OS) {
	focusedWindow := o.GetFocusedWindow()
	if focusedWindow == nil || focusedWindow.Terminal == nil {
		o.ShowNotification("No terminal to browse", "warning", 2*time.Second)
		return
	}

	term := focusedWindow.Terminal

	markers := term.SemanticMarkers()
	if markers != nil {
		o.Log("info", "Scrollback browser: %d OSC 133 markers found", markers.Len())
	} else {
		o.Log("info", "Scrollback browser: no semantic marker list")
	}

	scrollback.DebugLogFunc = func(format string, args ...any) {
		o.Log("debug", "[scrollback] "+format, args...)
	}
	blocks := scrollback.ParseBlocks(focusedWindow.PaneText())
	scrollback.DebugLogFunc = nil
	if len(blocks) == 0 {
		o.ShowNotification("No commands found in scrollback", "info", 2*time.Second)
		return
	}

	o.Log("info", "Scrollback browser: %d command blocks parsed (method=%s)", len(blocks), blocks[0].Method)

	browser := scrollback.NewBrowser(blocks)
	browser.ParseMethod = blocks[0].Method
	if markers != nil {
		browser.MarkerCount = markers.Len()
	}
	o.ScrollbackBrowser = browser
	o.ShowScrollbackBrowser = true
}

func handleBrowserOutputModeKey(msg tea.KeyPressMsg, o *app.OS) (*app.OS, tea.Cmd) {
	cm, grid := o.ScrollbackCopy()
	if cm == nil {
		o.ScrollbackCopyEnd()
		return o, nil
	}
	if pipe, ok := copyPipeKey(msg, o, cm); ok {
		return browserCopyPipe(o, cm, grid, pipe)
	}
	fx := &copyModeEffects{}
	if cm.State == terminal.CopyModeNormal && cm.Pending == terminal.CopyPendingNone && commandKey(msg) == "y" {
		cm.PendingCount = 0
		d := o.Settings.NotificationDuration
		if text := o.ScrollbackCopyLine(); text != "" {
			fx.SetClipboard(text)
			fx.ShowNotification(fmt.Sprintf("Yanked %d chars", len(text)), "success", d)
		} else {
			fx.ShowNotification("Nothing to copy", "warning", d)
		}
		return fx.applyOver(o, o.ScrollbackCopyEnd)
	}
	runCopyModeKey(msg, copyModeAction(msg, o), cm, grid, fx, &o.Settings)
	return fx.applyOver(o, o.ScrollbackCopyEnd)
}

func browserCopyPipe(o *app.OS, cm *terminal.CopyMode, grid terminal.CopyGrid, pipe config.CopyPipeBinding) (*app.OS, tea.Cmd) {
	cm.PendingCount = 0
	d := o.Settings.NotificationDuration
	if !cm.State.InVisual() {
		o.ShowNotification(fmt.Sprintf("No text is selected. Press v or V to select, then press %s.", pipe.Key), "warning", d)
		return o, nil
	}
	text := vt.StripSixelMarkers(extractVisualText(cm, grid))
	cm.State = terminal.CopyModeNormal
	if text == "" {
		return o, nil
	}
	if pipe.Cancel {
		o.ScrollbackCopyEnd()
	}
	o.ShowNotification(fmt.Sprintf("Running %s.", pipe.Label()), "info", d)
	return o, o.PipeYank(text, pipe.Command, pipe.Label())
}

func handleScrollbackBrowserMouseWheel(msg tea.MouseWheelMsg, o *app.OS) (*app.OS, tea.Cmd) {
	browser := o.ScrollbackBrowser
	if browser == nil {
		return o, nil
	}
	step := scrollStep(&o.Settings)
	if cm, _ := o.ScrollbackCopy(); cm != nil {
		switch msg.Button {
		case tea.MouseWheelUp:
			o.ScrollbackCopyWheel(-step)
		case tea.MouseWheelDown:
			o.ScrollbackCopyWheel(step)
		}
		return o, nil
	}
	for range step {
		switch msg.Button {
		case tea.MouseWheelUp:
			browser.Prev()
		case tea.MouseWheelDown:
			browser.Next()
		}
	}
	return o, nil
}

func handleScrollbackBrowserMouseClick(msg tea.MouseClickMsg, o *app.OS) (*app.OS, tea.Cmd) {
	browser := o.ScrollbackBrowser
	if browser == nil || msg.Button != tea.MouseLeft {
		return o, nil
	}
	x, y := msg.X, msg.Y
	g := o.ScrollbackMouse()
	g.Armed, g.Dir = false, 0

	if !browser.OutputMode {
		const leftPaneX, leftPaneY = 3, 4
		rightPaneX := browser.LayoutLeftW + 6
		switch {
		case x >= leftPaneX && x < leftPaneX+browser.LayoutLeftW && y >= leftPaneY && y < leftPaneY+browser.LayoutPaneH:
			if idx := browser.ScrollOffset + y - leftPaneY; idx >= 0 && idx < browserListLen(browser) {
				browser.SelectedIdx = idx
				browser.PreviewScroll = 0
			}
			return o, nil
		case x >= rightPaneX && x < rightPaneX+browser.LayoutRightW && y >= leftPaneY+1:
			if !o.ScrollbackCopyStart() {
				return o, nil
			}
			g = o.ScrollbackMouse()
		default:
			return o, nil
		}
	}

	if !o.ScrollbackCopyOnText(x, y) {
		return o, nil
	}
	cm, grid := o.ScrollbackCopy()
	o.CancelPendingCopy()
	clicks := g.Register(x, y, o.DoubleClickWindow())
	g.X, g.Y, g.Dragged, g.Armed = x, y, false, true
	cx, cy, rows, _ := o.ScrollbackCopyCell(x, y)
	if msg.Mod&tea.ModShift != 0 {
		gridDrag(cm, grid, cx, cy, rows)
		g.Dragged = true
		return o, nil
	}
	gridPress(cm, grid, cx, cy, rows, clicks, &o.Settings)
	return o, nil
}

func handleScrollbackBrowserMouseMotion(msg tea.MouseMotionMsg, o *app.OS) (*app.OS, tea.Cmd) {
	g := o.ScrollbackMouse()
	cm, grid := o.ScrollbackCopy()
	if cm == nil || !g.Armed || msg.Button != tea.MouseLeft {
		return o, nil
	}
	x, y := msg.X, msg.Y
	if !g.Dragged && x == g.X && y == g.Y {
		return o, nil
	}
	g.Dragged = true
	cx, cy, rows, _ := o.ScrollbackCopyCell(x, y)
	dir := gridDrag(cm, grid, cx, cy, rows)
	start := dir != 0 && g.Dir == 0
	g.Dir = dir
	if start {
		return o, autoScrollTickCmd()
	}
	return o, nil
}

func handleScrollbackBrowserMouseRelease(o *app.OS) (*app.OS, tea.Cmd) {
	g := o.ScrollbackMouse()
	if !g.Armed {
		return o, nil
	}
	g.Armed, g.Dir = false, 0
	cm, grid := o.ScrollbackCopy()
	if cm == nil || !cm.State.InVisual() || !g.Dragged && g.Clicks < 2 {
		return o, nil
	}
	clicks := g.Clicks
	if g.Dragged {
		clicks = 1
	}
	return o, o.ScrollbackCopyFinish(vt.StripSixelMarkers(extractVisualText(cm, grid)), clicks)
}

func truncateForNotif(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxLen {
		return s
	}
	runes := []rune(s)
	if maxLen <= 3 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-3]) + "..."
}

func browserListKey(o *app.OS, key string, browser *scrollback.Browser) bool {
	switch o.ListKeys.Keys(key, true) {
	case listnav.None:
		return false
	case listnav.Up:
		browser.Prev()
	case listnav.Down:
		browser.Next()
	case listnav.PageUp:
		browser.PageUp(listPage)
	case listnav.PageDown:
		browser.PageDown(listPage)
	case listnav.Home:
		browser.SelectedIdx = 0
		browser.PreviewScroll = 0
	case listnav.End:
		if n := browserListLen(browser); n > 0 {
			browser.SelectedIdx = n - 1
		}
		browser.PreviewScroll = 0
	}
	return true
}

func browserListLen(browser *scrollback.Browser) int {
	switch browser.Mode {
	case scrollback.ModeJSON:
		return len(browser.FilteredJSON)
	case scrollback.ModePaths:
		return len(browser.FilteredPaths)
	}
	return len(browser.FilteredIdx)
}
