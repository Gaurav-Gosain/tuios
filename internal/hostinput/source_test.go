//go:build linux || darwin

package hostinput

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/xpty"
)

func ttyPair(t *testing.T) (keys io.Writer, tty *os.File) {
	t.Helper()
	p, err := xpty.NewUnixPty(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	t.Cleanup(Raw(p.Slave()))
	return p.Master(), p.Slave()
}

func readUntil(t *testing.T, in *Reader, end string) string {
	t.Helper()
	var got strings.Builder
	for !strings.Contains(got.String(), end) {
		r := take(t, readOnce(in.Input()))
		if r.err != nil {
			t.Fatalf("the read ended with %v after %q", r.err, got.String())
		}
		got.WriteString(r.text)
	}
	return got.String()
}

// TestATerminalIsLentAndReadAgain pauses a Reader on a real terminal. Another
// program gets the key typed then, and the Reader gets the next one.
func TestATerminalIsLentAndReadAgain(t *testing.T) {
	keys, tty := ttyPair(t)
	in, err := New(tty, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(in.Close)
	if kind := fmt.Sprintf("%T", in.src); strings.Contains(kind, "cancelreader") {
		t.Fatalf("the terminal is read through %s, which holds a processor", kind)
	}
	for _, lent := range []string{"x", "y"} {
		_, _ = io.WriteString(keys, "abc")
		if got := readUntil(t, in, "c"); got != "abc" {
			t.Fatalf("read %q, want abc", got)
		}
		in.Pause()
		readUntil(t, in, "$y")
		_, _ = io.WriteString(keys, lent)
		got := make(chan string, 1)
		go func() {
			var b [8]byte
			n, _ := tty.Read(b[:])
			got <- string(b[:n])
		}()
		select {
		case s := <-got:
			if s != lent {
				t.Fatalf("the other program read %q, want %q", s, lent)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the other program did not get the key")
		}
		in.Resume()
	}
	_, _ = io.WriteString(keys, "z")
	if got := readUntil(t, in, "z"); got != "z" {
		t.Fatalf("read %q after the terminal came back, want z", got)
	}
}

// TestAClosedTerminalEndsTheInput hangs up the terminal.
func TestAClosedTerminalEndsTheInput(t *testing.T) {
	p, err := xpty.NewUnixPty(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	Raw(p.Slave())
	in, err := New(p.Slave(), DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(in.Close)
	_ = p.Master().Close()
	if r := take(t, readOnce(in.Input())); r.err == nil {
		t.Fatalf("read %q from a closed terminal", r.text)
	}
	_ = p.Slave().Close()
}
