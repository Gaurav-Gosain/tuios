package input

import (
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

func pointerCaptureButton(b tea.MouseButton) bool {
	return b == tea.MouseLeft || b == tea.MouseMiddle || b == tea.MouseRight
}

func notePointerCapturePress(o *app.OS, w *terminal.Window, b tea.MouseButton) {
	if w.PointerCapture() && pointerCaptureButton(b) {
		o.PointerCaptureOwner = w.ID
	}
}

func pointerCaptureOwner(o *app.OS) *terminal.Window {
	if o.PointerCaptureOwner == "" {
		return nil
	}
	if w := o.SidebarSessionWindow(); w != nil && w.ID == o.PointerCaptureOwner && w.Terminal != nil && w.PointerCapture() {
		return w
	}
	for _, w := range o.Windows {
		if w.ID == o.PointerCaptureOwner && w.Terminal != nil && w.PointerCapture() {
			return w
		}
	}
	o.PointerCaptureOwner = ""
	return nil
}

func pointerCaptureMotion(o *app.OS, mouse tea.Mouse) bool {
	w := pointerCaptureOwner(o)
	if w == nil {
		return false
	}
	if mouse.Button == tea.MouseNone {
		o.PointerCaptureOwner = ""
		return false
	}
	if paneWantsMotion(o, w, mouse.Button) {
		sendCaptured(o, w, mouse.X, mouse.Y, uv.MouseMotionEvent{Button: uv.MouseButton(mouse.Button), Mod: uv.KeyMod(mouse.Mod)})
	}
	return true
}

func pointerCaptureRelease(o *app.OS, mouse tea.Mouse) bool {
	w := pointerCaptureOwner(o)
	if w == nil {
		return false
	}
	o.PointerCaptureOwner = ""
	sendCaptured(o, w, mouse.X, mouse.Y, uv.MouseReleaseEvent{Button: uv.MouseButton(mouse.Button), Mod: uv.KeyMod(mouse.Mod)})
	return true
}

func pointerCaptureHover(o *app.OS, w *terminal.Window, mouse tea.Mouse) {
	if mouse.Button != tea.MouseNone || !w.PointerCapture() || !paneWantsMotion(o, w, mouse.Button) {
		return
	}
	sendCaptured(o, w, mouse.X, mouse.Y, uv.MouseMotionEvent{Button: uv.MouseNone, Mod: uv.KeyMod(mouse.Mod)})
}

func sendCaptured(o *app.OS, w *terminal.Window, x, y int, ev uv.MouseEvent) {
	tx, ty, inside := w.ScreenToTerminal(x, y)
	switch e := ev.(type) {
	case uv.MouseMotionEvent:
		e.X, e.Y = tx, ty
		ev = e
	case uv.MouseReleaseEvent:
		e.X, e.Y = tx, ty
		ev = e
	}
	if inside {
		sendMouseToWindow(o, w, ev)
		return
	}
	_ = w.SendInput(capturedReport(o, w, ev, tx, ty))
}

func capturedReport(o *app.OS, w *terminal.Window, ev uv.MouseEvent, tx, ty int) []byte {
	m := ev.Mouse()
	_, motion := ev.(uv.MouseMotionEvent)
	_, release := ev.(uv.MouseReleaseEvent)
	b := ansi.EncodeMouseButton(m.Button, motion, m.Mod.Contains(uv.ModShift), m.Mod.Contains(uv.ModAlt), m.Mod.Contains(uv.ModCtrl))
	x, y := tx, ty
	if w.Terminal.HasPixelMouseMode() {
		at := o.PointerPixelIn(w.CellPixelWidth, w.CellPixelHeight, tx, ty)
		if at.OK {
			x, y = at.X, at.Y
		} else {
			cw, ch := w.CellPixelWidth, w.CellPixelHeight
			if cw <= 0 || ch <= 0 {
				cw, ch = 8, 16
			}
			x, y = tx*cw+cw/2, ty*ch+ch/2
		}
	}
	out := append([]byte("\x1b[<"), strconv.Itoa(int(b))...)
	out = append(out, ';')
	out = strconv.AppendInt(out, int64(x+1), 10)
	out = append(out, ';')
	out = strconv.AppendInt(out, int64(y+1), 10)
	if release {
		return append(out, 'm')
	}
	return append(out, 'M')
}
