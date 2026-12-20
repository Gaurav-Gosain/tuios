package keyenc

import (
	"bytes"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

// TestLegacyKeyEncoding pins the xterm-style bytes the legacy encoder sends a
// pane: the modifier parameter, cursor keys, CSI tilde keys and function keys.
func TestLegacyKeyEncoding(t *testing.T) {
	modParam := func(mod uv.KeyMod) []byte { return []byte{byte('0' + getModParam(mod))} }
	tests := []struct {
		name string
		got  []byte
		want []byte
	}{
		{"mod none", modParam(0), []byte("1")},
		{"mod shift", modParam(uv.ModShift), []byte("2")},
		{"mod alt", modParam(uv.ModAlt), []byte("3")},
		{"mod shift+alt", modParam(uv.ModShift | uv.ModAlt), []byte("4")},
		{"mod ctrl", modParam(uv.ModCtrl), []byte("5")},
		{"mod shift+ctrl", modParam(uv.ModShift | uv.ModCtrl), []byte("6")},
		{"mod alt+ctrl", modParam(uv.ModAlt | uv.ModCtrl), []byte("7")},
		{"mod shift+alt+ctrl", modParam(uv.ModShift | uv.ModAlt | uv.ModCtrl), []byte("8")},
		{"mod with extra bits", modParam(uv.ModShift | uv.KeyMod(128)), []byte("2")},

		{"up", getCursorSequence(uv.KeyUp), []byte("\x1b[A")},
		{"down", getCursorSequence(uv.KeyDown), []byte("\x1b[B")},
		{"right", getCursorSequence(uv.KeyRight), []byte("\x1b[C")},
		{"left", getCursorSequence(uv.KeyLeft), []byte("\x1b[D")},
		{"home", getCursorSequence(uv.KeyHome), []byte("\x1b[H")},
		{"end", getCursorSequence(uv.KeyEnd), []byte("\x1b[F")},
		{"cursor unknown", getCursorSequence('x'), nil},

		{"csi single digit", buildCSISequence(5, 1), []byte("\x1b[5~")},
		{"csi double digit", buildCSISequence(15, 1), []byte("\x1b[15~")},
		{"csi single digit with mod", buildCSISequence(5, 2), []byte("\x1b[5;2~")},
		{"csi double digit with mod", buildCSISequence(15, 3), []byte("\x1b[15;3~")},
		{"csi F9", buildCSISequence(20, 1), []byte("\x1b[20~")},
		{"csi shift+F9", buildCSISequence(20, 2), []byte("\x1b[20;2~")},

		{"F1", getFunctionKeySequence(uv.KeyF1, 1), []byte("\x1bOP")},
		{"F2", getFunctionKeySequence(uv.KeyF2, 1), []byte("\x1bOQ")},
		{"F3", getFunctionKeySequence(uv.KeyF3, 1), []byte("\x1bOR")},
		{"F4", getFunctionKeySequence(uv.KeyF4, 1), []byte("\x1bOS")},
		{"F5", getFunctionKeySequence(uv.KeyF5, 1), []byte("\x1b[15~")},
		{"F12", getFunctionKeySequence(uv.KeyF12, 1), []byte("\x1b[24~")},
		{"shift+F1", getFunctionKeySequence(uv.KeyF1, 2), []byte("\x1b[1;2P")},
		{"shift+F5", getFunctionKeySequence(uv.KeyF5, 2), []byte("\x1b[15;2~")},
		{"function unknown", getFunctionKeySequence('x', 1), nil},

		{"ctrl+h", Legacy(uv.Key{Code: 'h', Mod: uv.ModCtrl}, false), []byte{0x08}},
		{"ctrl+alt+h", Legacy(uv.Key{Code: 'h', Mod: uv.ModCtrl | uv.ModAlt}, false), []byte{0x1b, 0x08}},
		{"ctrl+a", Legacy(uv.Key{Code: 'a', Mod: uv.ModCtrl}, false), []byte{0x01}},
		{"ctrl+alt+a", Legacy(uv.Key{Code: 'a', Mod: uv.ModCtrl | uv.ModAlt}, false), []byte{0x1b, 0x01}},
		{"ctrl+alt+z", Legacy(uv.Key{Code: 'z', Mod: uv.ModCtrl | uv.ModAlt}, false), []byte{0x1b, 0x1a}},
		{"ctrl+alt+space", Legacy(uv.Key{Code: uv.KeySpace, Mod: uv.ModCtrl | uv.ModAlt}, false), []byte{0x1b, 0x00}},
		{"ctrl+alt+backspace", Legacy(uv.Key{Code: uv.KeyBackspace, Mod: uv.ModCtrl | uv.ModAlt}, false), []byte{0x1b, 0x08}},
		{"ctrl+c", Legacy(uv.Key{Code: 'c', Mod: uv.ModCtrl}, false), []byte{0x03}},
		{"alt+h", Legacy(uv.Key{Code: 'h', Mod: uv.ModAlt}, false), []byte{0x1b, 'h'}},
	}
	for _, tt := range tests {
		if !bytes.Equal(tt.got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}
