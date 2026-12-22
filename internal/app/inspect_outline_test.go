package app

import (
	"bytes"
	"testing"
	"time"

	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

// TestInspectOutlineTagIsPlainText: the tag over an outlined part goes to the
// terminal past the pane emulator, so a sequence in it must not come through.
func TestInspectOutlineTagIsPlainText(t *testing.T) {
	const sequence = "\x1b]52;c;aGk=\x07"
	m := newTestOS(newTestWindow(t, "outline-0001", 60, 10))
	c := newFrameCanvas(nil, nil, 60, 10)
	m.inspect.outline = &inspectOutline{rect: a11y.Rect{X: 2, Y: 3, W: 40, H: 3}, label: "button" + sequence}
	m.drawInspectOutline(c, time.Now())
	out := kcell.NewEncoder(kcell.DefaultCaps).Encode(nil, &c.Buffer, kcell.Cursor{})
	if !bytes.Contains(out, []byte("button")) {
		t.Fatalf("the tag was not drawn: %q", out)
	}
	if bytes.Contains(out, []byte("\x1b]52")) || bytes.IndexByte(out, 0x07) >= 0 {
		t.Fatalf("the tag sent a raw sequence: %q", out)
	}
}
