package input

import (
	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func handleToggleHoverHelp(_ tea.KeyPressMsg, o *app.OS) (*app.OS, tea.Cmd) {
	o.ToggleHoverHelp()
	return o, nil
}

func hoverHelpKey(msg tea.KeyPressMsg, o *app.OS) bool {
	if !o.HoverHelpOn() || o.Locked() || !viewerTakesKey(msg, o) ||
		o.PanelOwnsKeyboard() || o.HintsOpen() || o.PaneLabelsOpen() ||
		o.CaptureActive() || o.ReviewOpen() {
		return false
	}
	action := tableAction(o, msg, overlayKeys(o), config.TableHelp)
	switch action {
	case config.ActionHelpNext:
		o.HelpNext(1)
	case config.ActionHelpPrev:
		o.HelpNext(-1)
	case config.ActionHelpDeeper:
		o.HelpDeeper()
	case config.ActionHelpShallower:
		o.HelpShallower()
	case config.ActionHelpScrollUp:
		o.HelpScroll(-1)
	case config.ActionHelpScrollDown:
		o.HelpScroll(1)
	case config.ActionHelpKeys:
		o.HelpToggleKeys()
	default:
		return false
	}
	o.NoteAction(action)
	return true
}
