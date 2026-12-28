package input

import (
	"fmt"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func armMark(cm *terminal.CopyMode, jump bool, fx *copyModeEffects) {
	cm.Pending, cm.PendingSince = terminal.CopyPendingSetMark, time.Now()
	key := "m"
	if jump {
		cm.Pending, key = terminal.CopyPendingJumpMark, "'"
	}
	cm.PendingCount = 0
	fx.ShowNotification(key, "info", 0)
}

func takeMarkChar(keyStr string, cm *terminal.CopyMode, grid terminal.CopyGrid, fx *copyModeEffects, s *config.Settings) {
	jump := cm.Pending == terminal.CopyPendingJumpMark
	cm.Pending = terminal.CopyPendingNone
	fx.ShowNotification("", "info", 0)
	if len(keyStr) != 1 || !isMarkLetter(rune(keyStr[0])) {
		return
	}
	if w, ok := grid.(*terminal.Window); ok {
		cm.RebaseMarks(w.TopRowNumber() - w.ScrollbackLen())
	}
	r := rune(keyStr[0])
	if !jump {
		if cm.Marks == nil {
			cm.Marks = map[rune]terminal.Position{}
		}
		cm.Marks[r] = terminal.Position{X: cm.CursorX, Y: getAbsoluteY(cm, grid)}
		fx.ShowNotification(fmt.Sprintf("Set mark %c.", r), "info", s.NotificationDuration)
		return
	}
	mark, ok := cm.Marks[r]
	if !ok {
		fx.ShowNotification(fmt.Sprintf("Mark %c is not set.", r), "warning", s.NotificationDuration)
		return
	}
	diff := mark.Y - getAbsoluteY(cm, grid)
	for range diff {
		moveDown(cm, grid)
	}
	for range -diff {
		moveUp(cm, grid)
	}
	cm.CursorX = min(mark.X, max(grid.LastContentCol(), 0))
	if cm.State.InVisual() {
		updateVisualEnd(cm, grid)
	}
	fx.InvalidateCache()
}

func isMarkLetter(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}
