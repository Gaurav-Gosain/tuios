package input

import (
	"fmt"

	"github.com/Gaurav-Gosain/tuios/internal/app"
)

func forwardPasteToFocused(o *app.OS, text string) bool {
	return o.PasteIntoFocused(text)
}

func handleClipboardPaste(o *app.OS) {
	w := o.ClipboardWindow()
	if w == nil {
		return
	}

	if o.ClipboardContent == "" {
		o.ShowNotification("Clipboard is empty", "warning", o.Settings.NotificationDuration)
		return
	}

	if w.CopyModeVisible() {
		o.ShowNotification("Cannot paste in copy mode. Exit copy mode first.", "warning", o.Settings.NotificationDuration)
		return
	}

	if !o.PasteIntoWindow(w, o.ClipboardContent) {
		o.ShowNotification("Paste failed", "error", o.Settings.NotificationDuration)
		return
	}

	o.ShowNotification(fmt.Sprintf("Pasted %d chars", len(o.ClipboardContent)), "success", o.Settings.NotificationDuration)
}
