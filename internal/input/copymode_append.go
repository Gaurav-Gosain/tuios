package input

import (
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func appendSelection(cm *terminal.CopyMode, grid terminal.CopyGrid, fx *copyModeEffects, s *config.Settings) {
	cm.PendingCount = 0
	if !cm.State.InVisual() {
		fx.ShowNotification("No text is selected. Press v or V to select text first.", "warning", s.NotificationDuration)
		return
	}
	fx.appendText, fx.read = takeSelection(cm, grid)
	fx.appends = true
	fx.appendLine = cm.State == terminal.CopyModeVisualLine
	cm.State = terminal.CopyModeNormal
	fx.InvalidateCache()
}
