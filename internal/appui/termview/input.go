package termview

import (
	"bytes"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/keyenc"
)

// Mods are modifiers the key bar latches for the next key.
type Mods = vt.KeyMod

// The modifiers a key bar latches.
const (
	ModCtrl  Mods = vt.ModCtrl
	ModAlt   Mods = vt.ModAlt
	ModShift Mods = vt.ModShift
)

// Latch toggles m for the next key. The key bar shows a latched modifier
// with the accent outline.
func (t *Term) Latch(m Mods) {
	t.mu.Lock()
	t.latched ^= m
	t.locked &^= m
	t.mu.Unlock()
	t.notify()
}

// Lock holds m for every key until it is unlocked, or lets it go.
func (t *Term) Lock(m Mods, on bool) {
	t.mu.Lock()
	if on {
		t.locked |= m
		t.latched |= m
	} else {
		t.locked &^= m
		t.latched &^= m
	}
	t.mu.Unlock()
	t.notify()
}

// Locked is the modifiers that every key gets.
func (t *Term) Locked() Mods {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.locked
}

// Latched is the modifiers the next key gets.
func (t *Term) Latched() Mods {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.latched
}

// Key encodes a key press for the pane, in the keyboard protocol the pane
// asked for, with any latched modifiers, and clears the latch. A key with
// no bytes gives nil.
func (t *Term) Key(k vt.KeyPressEvent) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	k.Mod |= t.latched
	if t.latched != 0 && k.Mod&ModCtrl != 0 && k.Code >= 'A' && k.Code <= 'Z' {
		k.Code += 'a' - 'A'
	}
	if t.latched != 0 && k.Text != "" {
		k.Text = ""
		if k.Mod&ModShift != 0 && k.Mod&(ModCtrl|ModAlt) == 0 {
			k.Text = strings.ToUpper(string(k.Code))
		}
	}
	t.latched = t.locked
	return t.keyLocked(k)
}

func (t *Term) keyLocked(k vt.KeyPressEvent) []byte {
	if enc := vt.EncodePaneKey(k, t.emu.KittyKeyboardFlags(), t.emu.ModifyOtherKeys()); enc != "" {
		return []byte(enc)
	}
	b := keyenc.Legacy(uv.Key(k), t.emu.ApplicationCursorKeys())
	if len(b) == 0 {
		return nil
	}
	return b
}

// Text encodes typed text for the pane. With a modifier latched, the first
// character goes as that key and the rest as text. With a modifier locked,
// every character goes as a key.
func (t *Term) Text(s string) []byte {
	if s == "" {
		return nil
	}
	if t.Latched() == 0 {
		return []byte(s)
	}
	r := []rune(s)
	if t.Locked() != 0 {
		var out []byte
		for _, ch := range r {
			out = append(out, t.Key(vt.KeyPressEvent{Code: ch, Text: string(ch)})...)
		}
		return out
	}
	out := t.Key(vt.KeyPressEvent{Code: r[0], Text: string(r[0])})
	return append(out, string(r[1:])...)
}

// Paste encodes pasted text: inside bracketed paste marks when the pane
// asked for them, with the marks themselves taken out of the text so the
// paste cannot end early.
func (t *Term) Paste(s string) []byte {
	t.mu.Lock()
	bracketed := t.emu.BracketedPasteEnabled()
	t.mu.Unlock()
	if !bracketed {
		return []byte(strings.ReplaceAll(s, "\r\n", "\r"))
	}
	s = strings.ReplaceAll(s, "\x1b[201~", "")
	return []byte("\x1b[200~" + s + "\x1b[201~")
}

// Mouse encodes a mouse event at a cell of the view for a pane that asked
// for mouse reports, and gives nil when it asked for none. The view is
// scrolled to the live screen first: a report names screen cells.
func (t *Term) Mouse(m vt.Mouse) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.emu.HasMouseMode() {
		return nil
	}
	if move, ok := m.(vt.MouseMotion); ok {
		modes := t.emu.GetModes()
		if !modes[1003] && (!modes[1002] || move.Button == vt.MouseNone) {
			return nil
		}
	} else {
		t.offset = 0
	}
	if s := t.emu.EncodeMouseEvent(m); s != "" {
		return []byte(s)
	}
	return nil
}

// WantsMouse reports whether the pane asked for mouse reports, so a drag
// goes to it instead of making a selection.
func (t *Term) WantsMouse() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.emu.HasMouseMode()
}

// WheelMode identifies the destination of a scroll gesture.
type WheelMode struct {
	Mouse, Alternate bool
}

// WheelMode reports how the terminal routes a wheel event.
func (t *Term) WheelMode() WheelMode {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.wheelModeLocked()
}

func (t *Term) wheelModeLocked() WheelMode {
	return WheelMode{Mouse: t.emu.HasMouseMode(), Alternate: t.emu.IsAltScreen()}
}

// Wheel handles n rows of wheel or swipe at cell x, y: up is positive. A
// pane that asked for the mouse gets wheel reports, a pane on the alternate
// screen gets arrow keys, and any other pane scrolls the view. It returns
// the bytes to send, nil when the view scrolled.
func (t *Term) Wheel(n, x, y int) []byte {
	b, _ := t.wheel(n, x, y, nil)
	return b
}

// Swipe handles wheel rows only while the original mode remains active
// and there is no selection. A false result ends the gesture.
func (t *Term) Swipe(n, x, y int, mode WheelMode) ([]byte, bool) {
	return t.wheel(n, x, y, &mode)
}

func (t *Term) wheel(n, x, y int, start *WheelMode) ([]byte, bool) {
	t.mu.Lock()
	mode := t.wheelModeLocked()
	if start != nil && (*start != mode || t.selOn) {
		t.mu.Unlock()
		return nil, false
	}
	if n == 0 {
		t.mu.Unlock()
		return nil, true
	}
	if !mode.Mouse && !mode.Alternate {
		t.scrollLocked(n)
		t.mu.Unlock()
		t.notify()
		return nil, true
	}
	defer t.mu.Unlock()
	btn, code := vt.MouseWheelUp, vt.KeyUp
	if n < 0 {
		btn, code, n = vt.MouseWheelDown, vt.KeyDown, -n
	}
	if mode.Mouse {
		t.offset = 0
		report := t.emu.EncodeMouseEvent(vt.MouseWheel{X: x, Y: y, Button: btn})
		return bytes.Repeat([]byte(report), n), true
	}
	return bytes.Repeat(t.keyLocked(vt.KeyPressEvent{Code: rune(code)}), n), true
}

func lineCells(line uv.Line) []string {
	out := make([]string, len(line))
	for i := range line {
		c := &line[i]
		switch {
		case c.Width == 0 && c.Content == "":
		case c.Content == "", imageCell(c.Content):
			out[i] = " "
		default:
			out[i] = c.Content
		}
	}
	return out
}
