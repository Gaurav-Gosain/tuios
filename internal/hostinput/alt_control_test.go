package hostinput

import (
	"fmt"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestAltTabEnterBackspace(t *testing.T) {
	var dec uv.EventDecoder
	for _, ch := range []byte{'\t', '\r', 0x7f} {
		raw := string([]byte{27, ch})
		want := fmt.Sprintf("\x1b[%d;3u", ch)
		n, original := dec.Decode([]byte(raw))
		key, ok := original.(uv.KeyPressEvent)
		m, converted := dec.Decode([]byte(want))
		if !ok || n != 2 || m != len(want) || converted != key {
			t.Fatalf("%q decodes as %#v, want %#v", want, converted, original)
		}
		for _, parts := range [][]string{{raw}, split(raw, 1)} {
			if got := run(NewScanner(DefaultLimits), parts, time.Millisecond); got != want {
				t.Errorf("sent %q for %q, want %q", got, parts, want)
			}
		}
		parts := []string{pasteStart, raw, pasteEnd}
		if got, want := run(NewScanner(DefaultLimits), parts, time.Millisecond), run(NewScanner(DefaultLimits), []string{pasteStart + raw + pasteEnd}, 0); got != want {
			t.Errorf("split paste sent %q, want %q", got, want)
		}
	}
}
