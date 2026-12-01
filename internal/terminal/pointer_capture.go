package terminal

import "bytes"

const pointerCaptureOSC = 7731

const pointerCaptureName = "tuios-pointer-capture"

func parsePointerCapture(data []byte) (on, ok bool) {
	parts := bytes.Split(data, []byte{';'})
	if len(parts) == 3 && string(parts[0]) == "7731" {
		parts = parts[1:]
	}
	if len(parts) != 2 || string(parts[0]) != pointerCaptureName {
		return false, false
	}
	switch string(parts[1]) {
	case "on":
		return true, true
	case "off":
		return false, true
	}
	return false, false
}

// PointerCapture reports whether the program in the pane asked for pointer
// capture and has not turned it off. Leaving the alternate screen turns it
// off too, so a program that exits without saying so does not leave its
// shell with it. Safe from any goroutine.
func (w *Window) PointerCapture() bool {
	return w != nil && w.pointerCapture.Load()
}
