package hostinput

import (
	"fmt"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestAltDigitReachesDecoderWithoutAmbiguousEscape(t *testing.T) {
	var dec uv.EventDecoder
	for digit := '0'; digit <= '9'; digit++ {
		legacy := "\x1b" + string(digit)
		want := fmt.Sprintf("\x1b[%d;3u", digit)
		for _, parts := range [][]string{{legacy}, {"\x1b", string(digit)}} {
			got := run(NewScanner(DefaultLimits), parts, time.Millisecond)
			if got != want {
				t.Fatalf("sent %q for %q, want %q", got, parts, want)
			}
		}
		n, original := dec.Decode([]byte(legacy))
		m, converted := dec.Decode([]byte(want))
		key, ok := original.(uv.KeyPressEvent)
		if !ok || n != len(legacy) || m != len(want) || converted != key {
			t.Fatalf("Alt+%c decoded as %#v, want %#v", digit, converted, original)
		}
	}
}

func TestAltDigitInPasteIsText(t *testing.T) {
	parts := []string{pasteStart, "\x1b1", pasteEnd}
	if got := run(NewScanner(DefaultLimits), parts, time.Millisecond); got != pasteStart+"1"+pasteEnd {
		t.Fatalf("unexpected paste %q", got)
	}
}
