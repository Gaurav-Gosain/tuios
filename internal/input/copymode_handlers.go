package input

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
)

// HandleCopyModeKey is the main dispatcher for copy mode input
func HandleCopyModeKey(msg tea.KeyPressMsg, o *app.OS, window *terminal.Window) (*app.OS, tea.Cmd) {
	if window.CopyMode == nil || !window.CopyMode.Active {
		return o, nil
	}

	if o.CopyReading() && stopsCopyRead(msg, o, window.CopyMode) {
		o.CancelPendingCopy()
		return o, nil
	}

	if m, cmd, ok := copyModeSearchActionKey(msg, o, window); ok {
		return m, cmd
	}

	if cmd, ok := copyModeFocusKey(msg, o, window); ok {
		return o, cmd
	}

	if o.MultiCopy.Has(window.ID) {
		return handleMultiCopyKey(msg, o, window)
	}

	if cm := window.CopyMode; cm.State != terminal.CopyModeSearch && !waitingForChar(cm) {
		switch action := copyModeAction(msg, o); action {
		case config.ActionCopyModeAllPanes:
			cm.PendingCount = 0
			o.NoteAction(action)
			o.AllPanesCopyMode()
			return o, nil
		case config.ActionCopyModeSinglePane:
			cm.PendingCount = 0
			o.NoteAction(action)
			return o, nil
		}
	}

	if pipe, ok := copyPipeKey(msg, o, window.CopyMode); ok {
		return copyPipeYank(o, window, pipe)
	}

	cm := window.CopyMode
	fx := &copyModeEffects{returnMode: copyReturnMode(o)}
	dispatchCopyModeKey(msg, copyModeAction(msg, o), window, fx, &o.Settings)
	if fx.unread && cm.SearchQuery() != "" && !cm.SearchCache.Capped {
		seq := cm.SearchSeq
		o.ShowNotification("Searching older lines.", "info", o.Settings.NotificationDuration)
		return o, func() tea.Msg {
			window.LoadSearchHistory()
			return app.CopySearchMsg(func(o *app.OS) tea.Cmd {
				if cm.SearchSeq != seq || !window.InCopyMode() || window.CopyMode != cm || o.GetFocusedWindow() != window || cm.SearchQuery() == "" {
					return nil
				}
				cm.State = terminal.CopyModeSearch
				fx := &copyModeEffects{}
				dispatchCopyModeKey(msg, "", window, fx, &o.Settings)
				_, cmd := fx.apply(o, window)
				return cmd
			})
		}
	}
	return fx.apply(o, window)
}

func stopsCopyRead(msg tea.KeyPressMsg, o *app.OS, cm *terminal.CopyMode) bool {
	if cm.State != terminal.CopyModeNormal && !cm.State.InVisual() || waitingForChar(cm) || o.MultiCopy != nil && o.MultiCopy.Save != nil {
		return false
	}
	return commandKey(msg) == "esc"
}

func copyModeFocusKey(msg tea.KeyPressMsg, o *app.OS, window *terminal.Window) (tea.Cmd, bool) {
	cm := window.CopyMode
	if o.KeybindRegistry == nil || cm.State == terminal.CopyModeSearch || waitingForChar(cm) {
		return nil, false
	}
	if o.MultiCopy.Has(window.ID) && o.MultiCopy.Save != nil {
		return nil, false
	}
	if config.CopyModeFixedKey(msg.String()) || config.CopyModeFixedKey(commandKey(msg)) {
		return nil, false
	}
	if _, ok := copyPipeKey(msg, o, cm); ok || copyModeAction(msg, o) != "" {
		return nil, false
	}
	var action string
	if o.Mode == app.TerminalMode {
		action = tableAction(o, msg, o.KeybindRegistry, config.TableTerminalMode)
		if !isTerminalFocusAction(action) {
			return nil, false
		}
	} else {
		action = lookupAction(o, msg, o.KeybindRegistry.GetAction)
		if !isTerminalFocusAction(action) && action != "focus_up" && action != "focus_down" {
			return nil, false
		}
	}
	_, cmd, ok := dispatchAction(action, msg, o)
	return cmd, ok
}

func copyModeAction(msg tea.KeyPressMsg, o *app.OS) string {
	reg := overlayKeys(o)
	action := tableAction(o, msg, reg, config.TableCopyMode)
	key := commandKey(msg)
	if _, command := copyCommands[action]; command && len(key) == 1 && key[0] >= 'A' && key[0] <= 'Z' {
		found := false
		for _, k := range reg.Keys(config.TableCopyMode, action) {
			if config.CanonicalKey(k) == key {
				found = true
				break
			}
		}
		if !found {
			action = ""
		}
	}
	if action == "" && copyCommandKey[key] {
		return copyModeUnbound
	}
	return action
}

const copyModeUnbound = "copy_mode_unbound"

var copyCommands = map[string]string{
	config.ActionCopyModeSelect:         "v",
	config.ActionCopyModeSelectLine:     "V",
	config.ActionCopyModeSelectBlock:    "ctrl+v",
	config.ActionCopyModeSwapEnds:       "o",
	config.ActionCopyModeYank:           "y",
	config.ActionCopyModeCancel:         "esc",
	config.ActionCopyModeTerminal:       "i",
	config.ActionCopyModeSearchForward:  "/",
	config.ActionCopyModeSearchBackward: "?",
	config.ActionCopyModeSearchNext:     "n",
	config.ActionCopyModeSearchPrevious: "N",
	config.ActionCopyModeClearSearch:    "ctrl+l",
	config.ActionCopyModeFindChar:       "f",
	config.ActionCopyModeFindCharBack:   "F",
	config.ActionCopyModeTillChar:       "t",
	config.ActionCopyModeTillCharBack:   "T",
}

var copyCommandKey = map[string]bool{
	"v": true, "V": true, "ctrl+v": true, "o": true, "y": true, "esc": true, "q": true, "i": true,
	"/": true, "?": true, "n": true, "N": true, "ctrl+l": true, "f": true, "F": true, "t": true, "T": true,
}

func copyKey(msg tea.KeyPressMsg, o *app.OS) string {
	action := copyModeAction(msg, o)
	if k, ok := copyCommands[action]; ok {
		return k
	}
	if action == copyModeUnbound {
		return ""
	}
	return commandKey(msg)
}

func dispatchCopyModeKey(msg tea.KeyPressMsg, action string, window *terminal.Window, fx *copyModeEffects, s *config.Settings) {
	window.RLockIO()
	defer window.RUnlockIO()
	window.HoldScrollAnchorAt(window.ScrollbackLen())
	window.CopyMode.SearchSeq++
	runCopyModeKey(msg, action, window.CopyMode, window, fx, s)
	window.RecordScrollAnchorLocked()
}

func runCopyModeKey(msg tea.KeyPressMsg, action string, cm *terminal.CopyMode, grid terminal.CopyGrid, fx *copyModeEffects, s *config.Settings) {
	if action == config.ActionCopyModeExit && cm.State != terminal.CopyModeSearch && !waitingForChar(cm) {
		cm.PendingCount = 0
		if cm.State.InVisual() {
			fx.yank(cm, grid, "Copied %d bytes. "+fx.exitLabel(), "info", s.NotificationDuration)
			cm.State = terminal.CopyModeNormal
		} else {
			fx.ShowNotification(fx.exitLabel(), "info", s.NotificationDuration)
		}
		fx.ExitCopyMode()
		fx.action = action
		return
	}
	if action == config.ActionCopyModeAppend && cm.State != terminal.CopyModeSearch && !waitingForChar(cm) {
		appendSelection(cm, grid, fx, s)
		fx.action = action
		return
	}
	if cm.State != terminal.CopyModeSearch && !waitingForChar(cm) {
		if action == copyModeUnbound {
			cm.PendingCount = 0
			return
		}
		if key, ok := copyCommands[action]; ok {
			fx.key, fx.action = key, action
		}
	}
	if action != "" && runCopyModeAction(action, cm, grid, fx) {
		return
	}

	if commandKey(msg) == "ctrl+c" {
		cm.Pending = terminal.CopyPendingNone
		fx.ExitCopyMode()
		fx.ShowNotification(fx.exitLabel(), "info", s.NotificationDuration)
		return
	}

	switch cm.State {
	case terminal.CopyModeSearch:
		handleSearchInput(msg, cm, grid, fx, s)
	case terminal.CopyModeVisualChar, terminal.CopyModeVisualLine, terminal.CopyModeVisualBlock:
		handleVisualInput(msg, cm, grid, fx, s)
	case terminal.CopyModeNormal:
		handleNormalInput(msg, cm, grid, fx, s)
	}
}

func runCopyModeAction(action string, cm *terminal.CopyMode, grid terminal.CopyGrid, fx *copyModeEffects) bool {
	if cm.State == terminal.CopyModeSearch || waitingForChar(cm) {
		return false
	}
	if action == config.ActionHints {
		fx.openHints = true
		fx.action = action
		return true
	}
	if action == config.ActionEditScrollback {
		fx.editScrollback = true
		fx.action = action
		return true
	}
	if action == config.ActionCopyModeSetMark || action == config.ActionCopyModeJumpMark {
		armMark(cm, action == config.ActionCopyModeJumpMark, fx)
		fx.action = action
		return true
	}
	if !runCopyMotion(action, cm, grid, fx) {
		return false
	}
	fx.action = action
	return true
}

func handleNormalInput(msg tea.KeyPressMsg, cm *terminal.CopyMode, grid terminal.CopyGrid, fx *copyModeEffects, s *config.Settings) {
	keyStr := msg.String()

	if waitingForChar(cm) {
		takeSearchChar(keyStr, cm, grid, fx, s)
		return
	}
	keyStr = fx.keyOf(msg)

	finishesGG := takePendingG(cm, s)
	dropStaleCount(cm, fx)

	if len(keyStr) == 1 && keyStr[0] >= '0' && keyStr[0] <= '9' {
		digit := int(keyStr[0] - '0')
		if digit == 0 && cm.PendingCount == 0 {
		} else {
			addCountDigit(cm, digit, fx)
			return
		}
	}

	count := cm.PendingCount
	if count == 0 {
		count = 1
	}

	defer func() {
		cm.PendingCount = 0
		if fx != nil {
			fx.ShowNotification("", "info", 0)
		}
	}()

	switch keyStr {
	case "q", "esc":
		fx.ExitCopyMode()
		fx.ShowNotification(fx.exitLabel(), "info", s.NotificationDuration)
		return
	case "i":
		fx.ExitCopyMode()
		fx.ShowNotification("Terminal mode", "info", s.NotificationDuration)
		fx.EnterTerminalMode()
		return

	case "0":
		runCopyMotion(fixedCopyMotions["0"], cm, grid, fx)
	case "ctrl+b", "^", "$", "w", "b":
		runCopyMotion(fixedCopyMotions[keyStr], cm, grid, fx)

	case "g":
		pressG(cm, grid, finishesGG)

	case "f", "F", "t", "T":
		armCharSearch(cm, keyStr, count, fx)
		return

	case "/", "?":
		backward := keyStr == "?"
		cm.BeginSearch(backward, grid.ScrollbackLen())
		fx.ShowNotification(searchPrompt(backward), "info", 0)
		return
	case "n", "N":
		repeatSearch(keyStr == "N", count, cm, grid, fx, s)
	case "ctrl+l":
		cm.Search.Set("")
		cm.SearchMatches = nil
		cm.CurrentMatch = 0
		cm.SearchCache.Valid = false
		fx.ShowNotification("Search cleared", "info", s.NotificationDuration)
		fx.InvalidateCache()
		return

	case "v":
		enterVisualChar(cm, grid)
		fx.InvalidateCache()
		fx.ShowNotification("VISUAL", "info", 0)
		return
	case "V":
		enterVisualLine(cm, grid)
		fx.InvalidateCache()
		fx.ShowNotification("VISUAL LINE", "info", 0)
		return
	case "ctrl+v":
		enterVisualBlock(cm, grid)
		fx.InvalidateCache()
		fx.ShowNotification(visualBlockMessage, "info", 0)
		return
	}

	fx.InvalidateCache()
}

func copySearchResult(n, limit int) string {
	switch {
	case n == 0:
		return "no matches"
	case n == 1 && n < limit:
		return "1 match"
	default:
		return terminal.SearchMatchCount(n, limit) + " matches"
	}
}

func handleSearchInput(msg tea.KeyPressMsg, cm *terminal.CopyMode, grid terminal.CopyGrid, fx *copyModeEffects, s *config.Settings) {
	key := msg.Key()
	searchPrefix := searchPrompt(cm.SearchBackward)
	switch key.Code {
	case tea.KeyEnter, tea.KeyKpEnter:
		if cm.SearchQuery() != "" && cm.SearchCache.HistoryGen != grid.Text().ScrollbackGeneration() {
			cm.SearchOrigin.Line += min(0, grid.ScrollbackLen()-cm.SearchCache.HistoryLen)
			executeSearch(cm, grid, s.SearchMaxMatches)
			if cm.SearchReturn.InVisual() {
				updateVisualEnd(cm, grid)
			}
		}
		cm.State = cm.SearchReturn
		matchInfo := ""
		if cm.SearchQuery() != "" {
			matchInfo = " (" + copySearchResult(len(cm.SearchMatches), s.SearchMaxMatches) + ")"
		}
		if u, ok := grid.(interface{ UnreadHistory() int }); ok {
			if n := u.UnreadHistory(); n > 0 {
				fx.unread = true
				matchInfo += fmt.Sprintf(". %d older lines are not searched", n)
			}
		}
		fx.ShowNotification(fmt.Sprintf("%s%s%s", searchPrefix, cm.SearchQuery(), matchInfo), "info", s.NotificationDuration)
	case tea.KeyEscape:
		cm.State = cm.SearchReturn
		cm.Search.Set("")
		cm.SearchMatches = nil
		restoreSearchOrigin(cm, grid)
		if cm.State.InVisual() {
			updateVisualEnd(cm, grid)
		}
		fx.ShowNotification("", "info", 0)
	default:
		changed, consumed := cm.Search.Edit(msg.String(), key.Text, textedit.LineOpts{AllowClear: true})
		if changed {
			executeSearch(cm, grid, s.SearchMaxMatches)
			if cm.SearchReturn.InVisual() {
				updateVisualEnd(cm, grid)
			}
		}
		if changed || consumed {
			fx.ShowNotification(searchPrefix+searchLineText(&cm.Search), "info", 0)
		}
	}
	fx.InvalidateCache()
}

func repeatSearch(reverse bool, count int, cm *terminal.CopyMode, grid terminal.CopyGrid, fx *copyModeEffects, s *config.Settings) bool {
	if len(cm.SearchMatches) == 0 {
		return false
	}
	backward := cm.SearchBackward
	if reverse {
		backward = !backward
	}
	wrapped := false
	for range count {
		if stepMatch(cm, grid, backward) {
			wrapped = true
		}
	}
	if cm.State.InVisual() {
		updateVisualEnd(cm, grid)
	}
	if wrapped {
		fx.ShowNotification(searchWrapMessage(backward), "info", s.NotificationDuration)
	}
	return wrapped
}

func searchLineText(l *textedit.Line) string {
	before, at, after := l.Parts()
	if at == "" {
		return before
	}
	return before + "▏" + at + after
}

const visualBlockMessage = "VISUAL BLOCK"

func handleVisualInput(msg tea.KeyPressMsg, cm *terminal.CopyMode, grid terminal.CopyGrid, fx *copyModeEffects, s *config.Settings) {
	keyStr := msg.String()

	if waitingForChar(cm) {
		takeSearchChar(keyStr, cm, grid, fx, s)
		return
	}
	keyStr = fx.keyOf(msg)

	finishesGG := takePendingG(cm, s)
	dropStaleCount(cm, fx)

	if len(keyStr) == 1 && keyStr[0] >= '0' && keyStr[0] <= '9' {
		digit := int(keyStr[0] - '0')
		if digit == 0 && cm.PendingCount == 0 {
		} else {
			addCountDigit(cm, digit, fx)
			return
		}
	}

	count := cm.PendingCount
	if count == 0 {
		count = 1
	}

	keepNote := false
	defer func() {
		cm.PendingCount = 0
		if fx != nil && !keepNote {
			fx.ShowNotification("", "info", 0)
		}
	}()

	switch keyStr {
	case "esc", "q":
		cm.State = terminal.CopyModeNormal
		fx.ShowNotification("", "info", 0)
	case "y", "c":
		fx.yank(cm, grid, "Yanked %d chars", "success", s.NotificationDuration)
		if cm.State == terminal.CopyModeVisualBlock {
			fx.FlashBlock(cm.VisualStart, cm.VisualEnd)
		} else {
			fx.Flash(cm.VisualStart, cm.VisualEnd)
		}
		cm.State = terminal.CopyModeNormal
		fx.InvalidateCache()
		return

	case "f", "F", "t", "T":
		armCharSearch(cm, keyStr, count, fx)
		return

	case "/", "?":
		backward := keyStr == "?"
		cm.BeginSearch(backward, grid.ScrollbackLen())
		fx.ShowNotification(searchPrompt(backward), "info", 0)
		keepNote = true
		return
	case "n", "N":
		keepNote = repeatSearch(keyStr == "N", count, cm, grid, fx, s)

	case "0":
		runCopyMotion(fixedCopyMotions["0"], cm, grid, fx)
	case "ctrl+b", "^", "$", "w", "b":
		runCopyMotion(fixedCopyMotions[keyStr], cm, grid, fx)

	case "g":
		pressG(cm, grid, finishesGG)

	case "o":
		swapVisualEnds(cm, grid)

	case "v":
		if cm.State == terminal.CopyModeVisualBlock {
			cm.State = terminal.CopyModeVisualChar
			fx.ShowNotification("VISUAL", "info", 0)
		} else {
			cm.State = terminal.CopyModeNormal
			fx.ShowNotification("", "info", 0)
		}
	case "ctrl+v":
		switch cm.State {
		case terminal.CopyModeVisualBlock:
			cm.State = terminal.CopyModeNormal
			fx.ShowNotification("", "info", 0)
		case terminal.CopyModeVisualChar:
			cm.State = terminal.CopyModeVisualBlock
			fx.ShowNotification(visualBlockMessage, "info", 0)
		default:
			enterVisualBlock(cm, grid)
			fx.ShowNotification(visualBlockMessage, "info", 0)
		}
	case "V":
		if cm.State == terminal.CopyModeVisualLine {
			cm.State = terminal.CopyModeNormal
			fx.ShowNotification("", "info", 0)
		} else {
			enterVisualLine(cm, grid)
			fx.ShowNotification("VISUAL LINE", "info", 0)
		}
	}

	fx.InvalidateCache()
}

// HandleCopyModeMouseDrag handles mouse drag start in copy mode (initiates visual selection)
func HandleCopyModeMouseDrag(cm *terminal.CopyMode, window *terminal.Window, startX, startY int) {
	beginMouseSelection(cm, window, startX, startY, 1, nil)
}

// HandleCopyModeMouseMotion handles mouse motion during drag in copy mode.
// Returns the auto-scroll direction: -1 (up), 0 (none), 1 (down).
func HandleCopyModeMouseMotion(cm *terminal.CopyMode, window *terminal.Window, mouseX, mouseY int) int {
	if !cm.State.InVisual() {
		return 0
	}

	scrollDir := func() int {
		window.RLockIO()
		defer window.RUnlockIO()
		window.HoldScrollAnchorAt(window.ScrollbackLen())
		if !cm.State.InVisual() {
			return 0
		}
		defer window.RecordScrollAnchorLocked()

		terminalX, terminalY, inContent := window.ScreenToTerminal(mouseX, mouseY)

		if !inContent {
			borderOff := window.BorderOffset()
			contentTop := window.Y + borderOff
			contentBottom := window.Y + borderOff + window.ContentHeight()

			dir := 0
			if mouseY < contentTop {
				dir = -1
				for range 3 {
					moveUp(cm, window)
				}
			} else if mouseY >= contentBottom {
				dir = 1
				for range 3 {
					moveDown(cm, window)
				}
			}
			updateVisualEnd(cm, window)
			return dir
		}

		cm.CursorX = terminalX
		cm.CursorY = terminalY

		for cm.CursorX > 0 {
			cell := getCellAtCursor(cm, window)
			if cell == nil || cell.Width > 0 {
				break
			}
			cm.CursorX--
		}

		updateVisualEnd(cm, window)
		return 0
	}()

	window.InvalidateCache()
	return scrollDir
}
