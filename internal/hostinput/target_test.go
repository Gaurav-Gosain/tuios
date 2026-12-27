//go:build linux || darwin || freebsd || openbsd

package hostinput

import (
	"io"
	"os"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestDrawSeparatesQueuedInput(t *testing.T) {
	for _, tc := range []struct{ name, first, rest, want string }{
		{"keys", "ab", "cd", "ab"},
		{"rune", "a\xce", "\xbbcd", "aλ"},
		{"paste", "a" + pasteStart + "b" + pasteEnd[:2], pasteEnd[2:] + "cd", "a" + pasteStart + "b" + pasteEnd},
		{"escape", "a\x1b[", "Acd", "a\x1b[A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer src.Close()
			defer w.Close()
			r, err := NewPaused(src, []byte("x"), DefaultLimits)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			r.Drawn(Target{Pane: "a"})
			if _, err = w.WriteString(tc.first); err != nil {
				t.Fatal(err)
			}
			r.Drawn(Target{Pane: "b"})
			if _, err = w.WriteString(tc.rest); err != nil {
				t.Fatal(err)
			}
			r.Drawn(Target{Pane: "c"})
			if _, err = w.WriteString("e"); err != nil {
				t.Fatal(err)
			}
			r.Resume()
			if err = r.File().SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			read := func(want string) {
				t.Helper()
				b := make([]byte, len(want))
				if _, err := io.ReadFull(r.File(), b); err != nil || string(b) != want {
					t.Fatalf("got %q, want %q: %v", b, want, err)
				}
			}
			mark := func(want string) {
				t.Helper()
				b := make([]byte, len("\x1b[?71000001;0$y"))
				if _, err := io.ReadFull(r.File(), b); err != nil {
					t.Fatal(err)
				}
				var dec uv.EventDecoder
				_, ev := dec.Decode(b)
				rep, ok := ev.(uv.ModeReportEvent)
				if !ok {
					t.Fatalf("expected a report, got %q", b)
				}
				if next := r.TakeTarget(rep.Mode.Mode()); next == nil || next.Pane != want {
					t.Fatalf("target %v, want %q", next, want)
				}
			}
			read("x" + tc.want)
			mark("b")
			read("cd")
			mark("c")
			read("e")
		})
	}
}

type drawDuringRead struct {
	*os.File
	reader *Reader
	t      *testing.T
	done   chan struct{}
}

func (f drawDuringRead) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	if f.reader.targets.mu.TryLock() {
		f.reader.targets.mu.Unlock()
		f.t.Error("a draw can split a read from its target")
	}
	go func() {
		f.reader.Drawn(Target{Pane: "b"})
		close(f.done)
	}()
	return n, err
}

func TestDrawDuringRead(t *testing.T) {
	src, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	defer w.Close()
	r := &Reader{file: src}
	r.Drawn(Target{Pane: "a"})
	done := make(chan struct{})
	f := readyFile{File: drawDuringRead{src, r, t, done}, targets: &r.targets}
	if _, err = w.WriteString("x"); err != nil {
		t.Fatal(err)
	}
	var data [1]byte
	if n, err := f.Read(data[:]); err != nil || n != 1 {
		t.Fatalf("read %d: %v", n, err)
	}
	<-done
	if f.target.Pane != "a" || r.Visible().Pane != "b" || r.targets.read != 1 {
		t.Fatalf("read for %v, visible %v, count %d", f.target, r.Visible(), r.targets.read)
	}
}

// TestDrawWhileAReadWaits: the input that was ready is gone when the read
// starts. The read waits without holding back a draw.
func TestDrawWhileAReadWaits(t *testing.T) {
	src, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	defer w.Close()
	r := &Reader{file: src}
	r.Drawn(Target{Pane: "a"})
	f := readyFile{File: src, targets: &r.targets}
	read := make(chan int)
	go func() {
		var data [1]byte
		n, _ := f.Read(data[:])
		read <- n
	}()
	time.Sleep(50 * time.Millisecond)
	drawn := make(chan struct{})
	go func() {
		r.Drawn(Target{Pane: "b"})
		close(drawn)
	}()
	select {
	case <-drawn:
	case <-time.After(5 * time.Second):
		t.Fatal("the read holds the draw back")
	}
	if _, err := w.WriteString("x"); err != nil {
		t.Fatal(err)
	}
	if n := <-read; n != 1 || f.target.Pane != "b" || r.targets.read != 1 {
		t.Fatalf("read %d for %v, count %d", n, f.target, r.targets.read)
	}
}

type lateFile struct {
	*os.File
	before func()
}

func (f *lateFile) Read(p []byte) (int, error) {
	if f.before != nil {
		f.before()
		f.before = nil
	}
	return f.File.Read(p)
}

// TestInputArrivesAndADrawFollowsWhileAReadWaits: the waiting read takes the
// bytes that the draw counted. The next read must still get its input.
func TestInputArrivesAndADrawFollowsWhileAReadWaits(t *testing.T) {
	src, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	defer w.Close()
	r := &Reader{file: src}
	r.Drawn(Target{Pane: "a"})
	f := readyFile{targets: &r.targets, File: &lateFile{src, func() {
		if _, err := w.WriteString("x"); err != nil {
			t.Error(err)
		}
		r.Drawn(Target{Pane: "b"})
	}}}
	var data [8]byte
	if n, err := f.Read(data[:]); n != 1 || err != nil || f.target.Pane != "a" {
		t.Fatalf("first read: %d for %v, %v", n, f.target, err)
	}
	if _, err := w.WriteString("yz"); err != nil {
		t.Fatal(err)
	}
	if n, err := f.Read(data[:]); n != 2 || err != nil || f.target.Pane != "b" {
		t.Fatalf("second read: %d for %v, %v", n, f.target, err)
	}
}
