package hostinput

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

// TestPauseReportsTheEndOfTheInput types keys, pauses, and decodes what the
// Reader passed on. The report of the pause comes after every key, once, and
// only the report of the last pause counts.
func TestPauseReportsTheEndOfTheInput(t *testing.T) {
	src, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	defer w.Close()
	in, err := New(src, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	next := func(keys string) int {
		t.Helper()
		if _, err := w.WriteString(keys); err != nil {
			t.Fatal(err)
		}
		if err := in.File().SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal(err)
		}
		first := make([]byte, 1)
		if _, err := io.ReadFull(in.File(), first); err != nil {
			t.Fatal(err)
		}
		in.Pause()
		got := string(first)
		buf := make([]byte, 64)
		for !strings.Contains(got, "$y") {
			n, err := in.File().Read(buf)
			if err != nil {
				t.Fatalf("no report after %q: %v", got, err)
			}
			got += string(buf[:n])
		}
		rest, ok := strings.CutPrefix(got, keys)
		if !ok {
			t.Fatalf("got %q, want the report after %q", got, keys)
		}
		var dec uv.EventDecoder
		n, ev := dec.Decode([]byte(rest))
		report, ok := ev.(uv.ModeReportEvent)
		if !ok || n != len(rest) {
			t.Fatalf("%q decodes to %T, %d bytes", rest, ev, n)
		}
		return report.Mode.Mode()
	}
	one := next("abc")
	if !in.Drained(one) {
		t.Fatal("the pause does not know its report")
	}
	in.Resume()
	if in.Drained(one) {
		t.Fatal("the terminal is read again, and the input still counts as delivered")
	}
	two := next("def")
	if in.Drained(one) || !in.Drained(two) {
		t.Fatal(fmt.Sprint("the report of an earlier pause counts for the last: ", one, two))
	}
}

func TestPauseDoesNotExpireAnOpenPaste(t *testing.T) {
	src, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	defer w.Close()
	limits := DefaultLimits
	limits.Stall = 300 * time.Millisecond
	in, err := New(src, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if _, err := w.WriteString("a" + pasteStart + "first"); err != nil {
		t.Fatal(err)
	}
	read := func(want string) {
		t.Helper()
		if err := in.File().SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, len(want))
		if _, err := io.ReadFull(in.File(), buf); err != nil || string(buf) != want {
			t.Fatalf("got %q, want %q: %v", buf, want, err)
		}
	}
	read("a")
	in.Pause()
	select {
	case <-in.srcDone:
	case <-time.After(3 * time.Second):
		t.Fatal("reader did not pause")
	}
	read("\x1b[?70000000;0$y")
	if rest := string(in.Rest()); rest != pasteStart+"first" {
		t.Fatalf("the next build gets %q", rest)
	}
	if _, err := w.WriteString("second" + pasteEnd + "x"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * limits.Stall)
	if err := in.File().SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if n, err := in.File().Read(make([]byte, 1)); n != 0 {
		t.Fatalf("the paused reader ended the paste before reading its second half: %d bytes, %v", n, err)
	}
	in.Resume()
	read(pasteStart + "firstsecond" + pasteEnd + "x")
}

// TestASplitSequenceGoesToTheNextReader cuts each input at every byte. One
// Reader has the first part when it pauses, the next one starts with its rest.
func TestASplitSequenceGoesToTheNextReader(t *testing.T) {
	for _, in := range []string{
		"\x1b[A", "\x1bOA", "\x1b[1;5A", "é", "🚀", "\x1bé", "\x1b[<0;10;5M", "\x1b[?2026;2$y", "\x1b[?62;22c",
		"\x1b]11;rgb:1111/2222/3333\x1b\\", "\x1b]11;rgb:1111/2222/3333\a", "\x1bP>|tmux 3.6\x1b\\", "\x1b_Gi=1;OK\x1b\\",
		pasteStart + "PASTED é BODY" + pasteEnd,
	} {
		for cut := 1; cut < len(in); cut++ {
			old, next := NewScanner(testLimits()), NewScanner(testLimits())
			got := old.Feed(t0, []byte("a"+in[:cut]), nil)
			if string(got) != "a" {
				t.Errorf("%q cut at %d: the first part goes on as %q", in, cut, got[1:])
			}
			got = next.Feed(t0, old.Rest(), got)
			got = next.Feed(t0, []byte(in[cut:]+"b"), got)
			if string(got) != "a"+in+"b" {
				t.Errorf("%q cut at %d: got %q", in, cut, got)
			}
		}
	}
}

func TestQuitDeliversTextBeforePauseMarker(t *testing.T) {
	src, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	defer w.Close()
	in, err := New(src, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if _, err := w.WriteString("k" + pasteStart + "typed"); err != nil {
		t.Fatal(err)
	}
	if err := in.File().SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	read := func(want string) {
		t.Helper()
		b := make([]byte, len(want))
		if _, err := io.ReadFull(in.File(), b); err != nil || string(b) != want {
			t.Fatalf("got %q, want %q: %v", b, want, err)
		}
	}
	read("k")
	in.PauseForQuit()
	read(pasteStart + "typed" + pasteEnd + "\x1b[?70000000;0$y")
}
