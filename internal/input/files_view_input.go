package input

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func handleFilesViewInput(msg tea.KeyPressMsg, o *app.OS) (*app.OS, tea.Cmd) {
	if o.KeybindRegistry == nil {
		o.CloseFilesView()
		return o, nil
	}
	if o.QuickLookPromptOpen() {
		quickLookPromptKey(msg, o)
		return o, nil
	}
	if cm, grid := o.QuickLookCopy(); cm != nil {
		if !cm.Implicit {
			return handleQuickLookCopyKey(msg, o, cm, grid)
		}
		o.QuickLookCopyEnd()
		if msg.String() == "esc" {
			return o, nil
		}
	}
	if o.FilesViewPrompt() {
		return o, filesPromptKey(msg, o)
	}
	if quickLookPlayKey(msg, o) {
		return o, nil
	}
	act := tableAction(o, msg, o.KeybindRegistry, config.TableFiles)
	if act == config.ActionFilesQuickLook {
		o.NoteAction(act)
		return o, o.FilesToggleLook()
	}
	if o.QuickLookInside() {
		in := tableAction(o, msg, o.KeybindRegistry, config.TableQuickLookInside)
		if in != "" {
			o.NoteAction(in)
		}
		return o, quickLookInsideAction(o, in)
	}
	if o.QuickLookOpen() {
		if cmd, ok := filesLookKey(msg, o); ok {
			return o, cmd
		}
	}
	if msg.String() == "esc" {
		o.FilesEscape()
		return o, nil
	}
	if act == "" {
		if id := o.TourHere(); id != "" && msg.String() == app.TourKey {
			return o, o.StartTour(id)
		}
		return o, nil
	}
	o.NoteAction(act)
	return o, filesAction(act, o)
}

func filesLookKey(msg tea.KeyPressMsg, o *app.OS) (tea.Cmd, bool) {
	act := tableAction(o, msg, o.KeybindRegistry, config.TableQuickLook)
	handled := false
	switch act {
	case "seek_down", "half_down":
		handled = o.QuickLookHalfPage(true)
	case "seek_up", "half_up":
		handled = o.QuickLookHalfPage(false)
	case "go_inside":
		handled = o.QuickLookGoInside()
	case "full_size":
		o.QuickLookFullSize()
		handled = true
	case "filmstrip":
		o.QuickLookFilmstrip()
		handled = true
	case "next_view":
		o.NoteAction(act)
		return o.QuickLookNextView(), true
	case "zoom_in", "zoom_out", "zoom_fit":
		o.QuickLookZoom(act)
		handled = true
	}
	if handled {
		o.NoteAction(act)
	}
	return nil, handled
}

func filesPromptKey(msg tea.KeyPressMsg, o *app.OS) tea.Cmd {
	switch msg.String() {
	case "enter":
		return o.FilesPromptSubmit()
	case "esc":
		o.FilesPromptCancel()
	case "backspace", "ctrl+h":
		o.FilesPromptBackspace()
	case "space":
		o.FilesPromptType(" ")
	default:
		if msg.Text != "" {
			o.FilesPromptType(msg.Text)
		}
	}
	return nil
}

func filesAction(act string, o *app.OS) tea.Cmd { return o.FilesAction(act) }
