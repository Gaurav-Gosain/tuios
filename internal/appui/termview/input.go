package termview

import (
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
	t.mu.Unlock()
	t.notify()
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
	t.latched = 0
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
// character goes as that key and the rest as text.
func (t *Term) Text(s string) []byte {
	if s == "" {
		return nil
	}
	if t.Latched() == 0 {
		return []byte(s)
	}
	r := []rune(s)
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
	t.offset = 0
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

// Wheel handles n rows of wheel or swipe at cell x, y: up is positive. A
// pane that asked for the mouse gets wheel reports, a pane on the alternate
// screen gets arrow keys, and any other pane scrolls the view. It returns
// the bytes to send, nil when the view scrolled.
func (t *Term) Wheel(n, x, y int) []byte {
	if n == 0 {
		return nil
	}
	t.mu.Lock()
	mouse, alt := t.emu.HasMouseMode(), t.emu.IsAltScreen()
	t.mu.Unlock()
	switch {
	case mouse:
		btn := vt.MouseWheelUp
		if n < 0 {
			btn, n = vt.MouseWheelDown, -n
		}
		var out []byte
		for range n {
			out = append(out, t.Mouse(vt.MouseWheel{X: x, Y: y, Button: btn})...)
		}
		return out
	case alt:
		code := vt.KeyUp
		if n < 0 {
			code, n = vt.KeyDown, -n
		}
		var out []byte
		for range n {
			out = append(out, t.Key(vt.KeyPressEvent{Code: code})...)
		}
		return out
	}
	t.ScrollBy(n)
	return nil
}

func lineCells(line uv.Line) []string {
	out := make([]string, len(line))
	for i := range line {
		c := &line[i]
		switch {
		case c.Width == 0 && c.Content == "":
		case c.Content == "":
			out[i] = " "
		default:
			out[i] = c.Content
		}
	}
	return out
}
