package hostinput

import (
	"fmt"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestLegacyAltPrintable(t *testing.T) {
	var dec uv.EventDecoder
	for ch := byte(' '); ch <= '~'; ch++ {
		legacy := string([]byte{27, ch})
		if sequence([]byte(legacy)) == 0 || ch == '\\' {
			if got := run(NewScanner(DefaultLimits), []string{legacy}, 0); got != legacy {
				t.Errorf("sequence prefix %q became %q", legacy, got)
			}
			continue
		}
		n, a := dec.Decode([]byte(legacy))
		key, ok := a.(uv.KeyPressEvent)
		if !ok || n != 2 {
			t.Fatalf("unexpected legacy key %q: %#v", legacy, a)
		}
		for _, parts := range [][]string{{legacy}, {"\x1b", string(ch)}} {
			sc := NewScanner(DefaultLimits)
			var out []byte
			for i, part := range parts {
				out = sc.Feed(t0.Add(time.Duration(i)*time.Millisecond), []byte(part), out)
			}
			if _, ok := sc.Deadline(); ok {
				t.Errorf("Alt+%c left input held", ch)
			}
			got := string(out)
			want := fmt.Sprintf("\x1b[%d;3u", ch)
			if ch >= 'A' && ch <= 'Z' {
				want = fmt.Sprintf("\x1b[%d:%d;4u", ch+'a'-'A', ch)
			}
			if got != want {
				t.Errorf("Alt+%c sent %q, want %q", ch, got, want)
			}
			m, b := dec.Decode([]byte(got))
			if b != key || m != len(got) {
				t.Errorf("Alt+%c decoded as %#v, want %#v", ch, b, key)
			}
		}
	}
}

func TestAltLettersInPasteAndControlStrings(t *testing.T) {
	for _, parts := range [][]string{{pasteStart, "\x1bb", pasteEnd}, {"\x1b]0;", "title", "\x1b\\"}, {"\x1b", "[", "A"}, {"\x1b", "OP"}, {"\x1bb\x1bc"}} {
		got := run(NewScanner(DefaultLimits), parts, time.Millisecond)
		want := ""
		for _, part := range parts {
			want += part
		}
		if parts[0] == pasteStart {
			want = pasteStart + "b" + pasteEnd
		}
		if got != want {
			t.Errorf("sent %q for %q, want %q", got, parts, want)
		}
	}
}
