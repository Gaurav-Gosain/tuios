package hostinput

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

var t0 = time.Unix(1000, 0)

const (
	two   = "\xc3\xa9"
	three = "\xe2\x82\xac"
	four  = "\xf0\x9f\x98\x80"
)

func testLimits() Limits {
	return Limits{Esc: 50 * time.Millisecond, Split: 200 * time.Millisecond, Stall: 2 * time.Second, Max: 1 << 20}
}

func run(s *Scanner, parts []string, gap time.Duration) string {
	var out []byte
	now := t0
	for i, p := range parts {
		if i > 0 {
			now = now.Add(gap)
			out = s.Expire(now, out)
		}
		out = s.Feed(now, []byte(p), out)
	}
	for range 3 {
		if at, ok := s.Deadline(); ok {
			out = s.Expire(at.Add(time.Millisecond), out)
		}
	}
	return string(out)
}

func split(stream string, k int) []string { return []string{stream[:k], stream[k:]} }

func TestEverySplitPointKeepsThePasteWhole(t *testing.T) {
	body := "a" + two + three + four + "\tb\x1b[99;5uc"
	stream := pasteStart + body + pasteEnd + "K"
	want := pasteStart + "a" + two + three + four + "\tb[99;5uc" + pasteEnd + "K"
	if got := run(NewScanner(testLimits()), []string{stream}, 0); got != want {
		t.Fatalf("unsplit: got %q, want %q", got, want)
	}
	for _, gap := range []time.Duration{10 * time.Millisecond, 60 * time.Millisecond, 150 * time.Millisecond} {
		for k := 1; k < len(stream); k++ {
			got := run(NewScanner(testLimits()), split(stream, k), gap)
			w := want
			if k == 1 && gap > testLimits().Esc {
				w = escKey + want
			}
			if got != w {
				t.Errorf("gap %v, split at %d (%q | %q): got %q, want %q", gap, k, stream[:k], stream[k:], got, w)
			}
		}
	}
}

func TestEveryUTF8SplitInsideAPaste(t *testing.T) {
	for _, ch := range []string{two, three, four} {
		stream := pasteStart + "x" + ch + "y" + pasteEnd
		start := len(pasteStart) + 1
		for k := start + 1; k < start+len(ch); k++ {
			got := run(NewScanner(testLimits()), split(stream, k), 300*time.Millisecond)
			if got != stream {
				t.Errorf("%q split at byte %d: got %q", ch, k-start, got)
			}
		}
	}
}

func TestEndMarkerSplitAfterALongWait(t *testing.T) {
	stream := pasteStart + "abc" + pasteEnd + "K"
	for k := len(pasteStart) + 3; k < len(stream); k++ {
		got := run(NewScanner(testLimits()), split(stream, k), time.Second)
		if got != stream {
			t.Errorf("split at %d: got %q", k, got)
		}
	}
}

func TestAStalledPasteEndsAndKeysFlowAgain(t *testing.T) {
	s := NewScanner(testLimits())
	out := s.Feed(t0, []byte(pasteStart+"abc"), nil)
	if len(out) != 0 {
		t.Fatalf("an open paste went out early: %q", out)
	}
	at, ok := s.Deadline()
	if !ok || at.Sub(t0) != 2*time.Second {
		t.Fatalf("deadline %v %v, want 2s", at.Sub(t0), ok)
	}
	out = s.Expire(at, out)
	out = s.Feed(at.Add(time.Second), []byte("K"), out)
	if want := pasteStart + "abc" + pasteEnd + "K"; string(out) != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestTheLateRestOfAStalledPasteIsAPaste(t *testing.T) {
	s := NewScanner(testLimits())
	out := s.Feed(t0, []byte(pasteStart+"echo one"), nil)
	at, _ := s.Deadline()
	out = s.Expire(at, out)
	out = s.Feed(at.Add(6*time.Second), []byte("\rtouch x\r"+pasteEnd), out)
	if want := pasteStart + "echo one" + pasteEnd + pasteStart + "\rtouch x\r" + pasteEnd; string(out) != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	if got := run(NewScanner(testLimits()), []string{"K" + pasteEnd}, 0); got != pasteStart+"K"+pasteEnd {
		t.Fatalf("got %q", got)
	}
	if got := run(NewScanner(testLimits()), []string{pasteEnd + "K"}, 0); got != "K" {
		t.Fatalf("a lone end marker: got %q", got)
	}
}

// TestALaterReadOfAStalledPasteIsNoTyping: the rest of a paste that stalled
// comes in several reads with no end marker yet. None of it may reach the
// decoder as keys, where a newline runs a command. Keys typed one at a time
// end the wait.
func TestALaterReadOfAStalledPasteIsNoTyping(t *testing.T) {
	l := testLimits()
	l.Late = 10 * time.Second
	stalled := func() (*Scanner, time.Time) {
		s := NewScanner(l)
		s.Feed(t0, []byte(pasteStart+"one"), nil)
		at, _ := s.Deadline()
		s.Expire(at, nil)
		return s, at
	}
	s, at := stalled()
	out := s.Feed(at.Add(time.Second), []byte("two\r"), nil)
	out = s.Feed(at.Add(2*time.Second), []byte("\x1b[31mthree\r"), out)
	out = s.Feed(at.Add(2500*time.Millisecond), []byte("four"+pasteEnd+"K"), out)
	if want := pasteStart + "two\r[31mthree\rfour" + pasteEnd + "K"; string(out) != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	s, at = stalled()
	if _, held := s.Deadline(); !held {
		t.Fatal("a window can close while the rest of a paste may still come")
	}
	out = s.Feed(at.Add(time.Second), []byte("\x1b[A\x1b[<0;3;4M"), nil)
	out = s.Feed(at.Add(2*time.Second), []byte("l"), out)
	out = s.Feed(at.Add(2*time.Second), []byte("s\r"), out)
	if want := "\x1b[A\x1b[<0;3;4Mls\r"; string(out) != want {
		t.Fatalf("typed keys: got %q, want %q", out, want)
	}
	s, at = stalled()
	s.Expire(at.Add(l.Late), nil)
	if got := string(s.Feed(at.Add(l.Late), []byte("ls\r"), nil)); got != "ls\r" {
		t.Fatalf("after the wait: got %q", got)
	}
	if _, held := s.Deadline(); held {
		t.Fatal("the wait for the rest of the paste never ends")
	}
}

func TestASlowPasteStaysOnePaste(t *testing.T) {
	got := run(NewScanner(testLimits()), []string{pasteStart + "one", " two", " three" + pasteEnd}, time.Second)
	if want := pasteStart + "one two three" + pasteEnd; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestALongPasteGoesOutInWholeParts(t *testing.T) {
	l := testLimits()
	l.Max = 7
	body := strings.Repeat(four, 5)
	parts := []string{pasteStart}
	for range 5 {
		parts = append(parts, four[:1], four[1:])
	}
	got := run(NewScanner(l), append(parts, pasteEnd), 0)
	pastes := strings.Split(strings.TrimSuffix(strings.TrimPrefix(got, pasteStart), pasteEnd), pasteEnd+pasteStart)
	if strings.Join(pastes, "") != body || len(pastes) < 2 {
		t.Fatalf("got %d parts %q", len(pastes), got)
	}
}

func TestHighBytesAndRepliesInAPaste(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"a\x98b", "ab"},
		{"a\x9db", "ab"},
		{"a\xffb", "ab"},
		{"a\x1b[12;5Rb", "a[12;5Rb"},
		{"a\x1b]11;rgb:0/0/0\x07b", "a]11;rgb:0/0/0b"},
	} {
		got := run(NewScanner(testLimits()), []string{pasteStart + tc.in + pasteEnd + "K"}, 0)
		if want := pasteStart + tc.want + pasteEnd + "K"; got != want {
			t.Errorf("%q: got %q, want %q", tc.in, got, want)
		}
	}
}

func TestAPasteOfOnlyControlsSendsNothing(t *testing.T) {
	if got := run(NewScanner(testLimits()), []string{pasteStart + "\x03\x04" + pasteEnd + "K"}, 0); got != "K" {
		t.Fatalf("got %q", got)
	}
	if got := run(NewScanner(testLimits()), []string{pasteStart + pasteEnd}, 0); got != pasteStart+pasteEnd {
		t.Fatalf("an empty paste: got %q", got)
	}
}

func TestKeysAreNotHeld(t *testing.T) {
	s := NewScanner(testLimits())
	for _, k := range []string{"a", "\x1b[A", "\x1bb", "\x1b\x1b", "\x1b[1;5C", "\x1b[<0;3;4M", "\x1b[27u", "["} {
		if got := string(s.Feed(t0, []byte(k), nil)); got != k {
			t.Errorf("%q: got %q", k, got)
		}
		if _, ok := s.Deadline(); ok {
			t.Errorf("%q left something held", k)
		}
	}
}

func TestALoneEscWaitsNoLongerThanBubbleTea(t *testing.T) {
	s := NewScanner(testLimits())
	if out := s.Feed(t0, []byte("\x1b"), nil); len(out) != 0 {
		t.Fatalf("got %q", out)
	}
	at, _ := s.Deadline()
	if at.Sub(t0) != 50*time.Millisecond {
		t.Fatalf("lone ESC waits %v", at.Sub(t0))
	}
	if out := s.Expire(at, nil); string(out) != escKey {
		t.Fatalf("got %q", out)
	}
	if out := s.Feed(at.Add(time.Millisecond), []byte("[A"), nil); string(out) != "[A" {
		t.Fatalf("a key after the ESC: got %q", out)
	}
}

func TestAMarkerPrefixIsLetGo(t *testing.T) {
	for _, p := range []string{"\x1b[", "\x1b[2", "\x1b[20", "\x1b[200"} {
		if got := run(NewScanner(testLimits()), []string{p}, 0); got != p {
			t.Errorf("%q: got %q", p, got)
		}
	}
}

func TestReaderOverAPipe(t *testing.T) {
	src, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	r, err := New(src, testLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	readWant := func(want string) {
		t.Helper()
		got := make([]byte, 0, len(want))
		buf := make([]byte, 64)
		deadline := time.Now().Add(5 * time.Second)
		for len(got) < len(want) && time.Now().Before(deadline) {
			_ = r.File().SetReadDeadline(deadline)
			n, err := r.File().Read(buf)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			got = append(got, buf[:n]...)
		}
		if string(got) != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	_, _ = w.Write([]byte(pasteStart[:3]))
	time.Sleep(80 * time.Millisecond)
	_, _ = w.Write([]byte(pasteStart[3:] + "hi\x1b[99;5u" + pasteEnd + "K"))
	readWant(pasteStart + "hi[99;5u" + pasteEnd + "K")

	r.Pause()
	time.Sleep(20 * time.Millisecond)
	_, _ = w.Write([]byte("child"))
	buf := make([]byte, 16)
	_ = src.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := src.Read(buf)
	if err != nil || string(buf[:n]) != "child" {
		t.Fatalf("a paused Reader took the child's input: %q %v", buf[:n], err)
	}
	r.Resume()
	_, _ = w.Write([]byte("back"))
	readWant("\x1b[?70000000;0$yback")
}

// TestCloseLetsTheCallerCloseTheTerminal closes the terminal right after
// Close, as the web server does. Close must wait for the read goroutine, or
// it still reads the terminal's descriptor while the caller closes it.
func TestCloseLetsTheCallerCloseTheTerminal(t *testing.T) {
	for range 20 {
		src, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		r, err := New(src, testLimits())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("k"))
		buf := make([]byte, 8)
		_ = r.File().SetReadDeadline(time.Now().Add(5 * time.Second))
		if n, err := r.File().Read(buf); err != nil || string(buf[:n]) != "k" {
			t.Fatalf("read %q %v", buf[:n], err)
		}
		r.Close()
		_ = src.Close()
		_ = w.Close()
	}
}

func TestReaderEndsWithItsSource(t *testing.T) {
	r, err := NewPipe(bytes.NewReader([]byte("ab"+pasteStart+"cd")), testLimits())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := io.ReadAll(r.File())
	if err != nil {
		t.Fatal(err)
	}
	if want := "ab" + pasteStart + "cd" + pasteEnd; string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
